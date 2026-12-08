package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/compress"
	"aranea-agents/internal/provider"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/strutil"

	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

// MemoryLLMExtractor implements biz.MemoryTextExtractor using provider-routed LLM calls.
type MemoryLLMExtractor struct {
	agents       *biz.AgentUsecase
	sessions     *biz.SessionUsecase
	modelCatalog *biz.LlmProviderModelUsecase
	rt           *provider.RoundTrip
	llmDisabled  bool
	// usageRef lazily resolves the usage usecase for aux_memory_extract
	// recording (P2-D, 2026-08-20). Late binding breaks the DI cycle:
	// the extractor sits upstream of UsageUsecase in the graph.
	usageRef *biz.UsageUsecaseRef
	lg       loggateway.Logger
}

// MemoryLLMExtractorConfig holds all dependencies for MemoryLLMExtractor.
type MemoryLLMExtractorConfig struct {
	Agents       *biz.AgentUsecase
	Sessions     *biz.SessionUsecase
	ModelCatalog *biz.LlmProviderModelUsecase
	RoundTrip    *provider.RoundTrip
	LLMDisabled  bool
	UsageRef     *biz.UsageUsecaseRef
	Logger       loggateway.Logger
}

func NewMemoryLLMExtractor(cfg MemoryLLMExtractorConfig) *MemoryLLMExtractor {
	return &MemoryLLMExtractor{
		agents:       cfg.Agents,
		sessions:     cfg.Sessions,
		modelCatalog: cfg.ModelCatalog,
		rt:           cfg.RoundTrip,
		llmDisabled:  cfg.LLMDisabled,
		usageRef:     cfg.UsageRef,
		lg:           cfg.Logger,
	}
}

var _ biz.MemoryTextExtractor = (*MemoryLLMExtractor)(nil)

func (e *MemoryLLMExtractor) ExtractFacts(ctx context.Context, in biz.ConsolidateInput) ([]biz.MemoryProposal, error) {
	if e == nil || e.modelCatalog == nil || e.rt == nil || e.llmDisabled {
		return nil, biz.ErrLLMExtractorUnavailable
	}
	transcript := buildConsolidateTranscript(in.Messages)
	if strings.TrimSpace(transcript) == "" {
		return nil, nil
	}

	toolDecls := mapSchemaToToolDecls([]map[string]any{compress.ExtractMemoryFactsFunctionSchemaV3})

	header := "Conversation excerpt:\n\n"
	if d := biz.ConversationDate(in.Messages); !d.IsZero() {
		lt := d.In(biz.MemoryLocation())
		header = fmt.Sprintf("Conversation date: %s (%s). Resolve relative dates against it.\n\nConversation excerpt:\n\n",
			lt.Format("2006-01-02"), lt.Weekday())
	}
	req := &trpcmodel.Request{
		Messages: []trpcmodel.Message{
			trpcmodel.NewSystemMessage(compress.MemoryExtractSystemPromptV3),
			trpcmodel.NewUserMessage(header + transcript),
		},
		Tools: toolDecls,
	}

	text, toolCalls, err := e.callModel(ctx, in, req)
	if err != nil {
		return nil, err
	}

	var proposals []biz.MemoryProposal
	var extractionQuality float64
	var jsonParseErr error

	for _, tc := range toolCalls {
		if tc.Name == compress.ExtractMemoryFactsFunctionName {
			facts, _, parseErr := compress.ParseMemoryExtractFunctionCallArgs(tc.Arguments)
			if parseErr == nil && len(facts) > 0 {
				extractionQuality = biz.ExtractionQualityFunctionCall
				proposals = convertFactsToProposals(facts, in.Messages, extractionQuality)
				if triples := compress.ParseMemoryExtractTriples(tc.Arguments); len(triples) > 0 {
					proposals[0].Triples = convertExtractedTriples(triples)
				}
			}
			break
		}
	}

	if len(proposals) == 0 && strings.TrimSpace(text) != "" {
		facts, parseErr := compress.ParseMemoryExtractJSON(text)
		if parseErr == nil && len(facts) > 0 {
			extractionQuality = biz.ExtractionQualityJSONMode
			proposals = convertFactsToProposals(facts, in.Messages, extractionQuality)
			if triples := compress.ParseMemoryExtractTriples(text); len(triples) > 0 {
				proposals[0].Triples = convertExtractedTriples(triples)
			}
		} else if parseErr != nil {
			jsonParseErr = parseErr
		}
	}

	if len(proposals) == 0 && jsonParseErr != nil {
		return nil, biz.ErrLLMExtractionFailed
	}
	return proposals, nil
}

type toolCallResult struct {
	Name      string
	Arguments string
}

// callModel resolves the memory-worker model for the input and executes the
// request, returning the accumulated assistant text and any tool calls. It is
// the shared LLM plumbing for memory extraction (facts) and P3 M2 Agent Case
// extraction. A 90s timeout is applied when the caller's ctx has no deadline.
func (e *MemoryLLMExtractor) callModel(ctx context.Context, in biz.ConsolidateInput, req *trpcmodel.Request) (string, []toolCallResult, error) {
	prov, mod, err := e.resolveProviderModel(ctx, in)
	if err != nil {
		return "", nil, err
	}
	if prov == "" || mod == "" {
		return "", nil, biz.ErrLLMExtractorUnavailable
	}

	m, err := provider.TRPCModelForProviderModel(ctx, e.modelCatalog, e.rt, prov, mod, e.lg)
	if err != nil {
		return "", nil, err
	}

	callCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		callCtx, cancel = context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
	}

	respCh, err := m.GenerateContent(callCtx, req)
	if err != nil {
		return "", nil, err
	}

	start := time.Now()
	var deltaText, msgText strings.Builder
	var toolCalls []toolCallResult
	var usage *trpcmodel.Usage
	for resp := range respCh {
		if resp.Error != nil {
			return "", nil, biz.ErrLLMExtractionFailed
		}
		// 单轮流式：usage 通常在末块给出（累计值），取最后一个非空。
		if resp.Usage != nil {
			usage = resp.Usage
		}
		for _, c := range resp.Choices {
			if c.Delta.Content != "" {
				deltaText.WriteString(c.Delta.Content)
			}
			if c.Message.Content != "" {
				msgText.WriteString(c.Message.Content)
			}
			for _, tc := range c.Message.ToolCalls {
				toolCalls = append(toolCalls, toolCallResult{
					Name:      tc.Function.Name,
					Arguments: string(tc.Function.Arguments),
				})
			}
		}
	}
	text := deltaText.String()
	if strings.TrimSpace(text) == "" {
		text = msgText.String()
	}
	e.recordExtractUsage(ctx, in, prov, mod, usage, time.Since(start))
	return strings.TrimSpace(text), toolCalls, nil
}

// recordExtractUsage persists the memory-extraction aux usage (P2-D,
// 2026-08-20). Zero-token responses (provider returned no usage) are skipped.
func (e *MemoryLLMExtractor) recordExtractUsage(ctx context.Context, in biz.ConsolidateInput, prov, mod string, usage *trpcmodel.Usage, latency time.Duration) {
	if usage == nil || e.usageRef == nil {
		return
	}
	u := e.usageRef.Get()
	if u == nil {
		return
	}
	if usage.PromptTokens <= 0 && usage.CompletionTokens <= 0 {
		return
	}
	normIn, normOut, normCached, normWrite, normReasoning := provider.NormalizeUsageTokens(usage)
	if err := u.RecordAuxLLMUsage(ctx, biz.AuxLLMUsageInput{
		Kind:          biz.UsageKindAuxMemoryExtract,
		SessionID:     in.SessionID,
		AgentID:       in.AgentID,
		UserID:        in.UserID,
		Provider:      prov,
		Model:         mod,
		Status:        "success",
		PromptTok:     normIn,
		CompletionTok: normOut,
		CachedTok:     normCached,
		CacheWriteTok: normWrite,
		ReasoningTok:  normReasoning,
		UsageSource:   biz.UsageSourceResponse,
		Latency:       latency,
	}); err != nil {
		e.lg.Warn("memory extract: usage record failed",
			loggateway.StepID("memory.extract_usage"),
			loggateway.SessionID(in.SessionID),
			loggateway.Err(err))
	}
}

// staticToolDecl wraps a trpctool.Declaration to implement the Tool interface.
type staticToolDecl struct {
	decl *trpctool.Declaration
}

func (s *staticToolDecl) Declaration() *trpctool.Declaration { return s.decl }

// mapSchemaToToolDecls converts map[string]any tool schemas to trpcmodel-compatible tool declarations.
func mapSchemaToToolDecls(tools []map[string]any) map[string]trpctool.Tool {
	toolDecls := make(map[string]trpctool.Tool, len(tools))
	for _, t := range tools {
		name, _ := t["name"].(string)
		desc, _ := t["description"].(string)
		params, _ := t["parameters"].(map[string]any)
		decl := &trpctool.Declaration{
			Name:        name,
			Description: desc,
		}
		if params != nil {
			schemaBytes, _ := json.Marshal(params)
			var schema trpctool.Schema
			if json.Unmarshal(schemaBytes, &schema) == nil {
				decl.InputSchema = &schema
			}
		}
		toolDecls[name] = &staticToolDecl{decl: decl}
	}
	return toolDecls
}

func convertExtractedTriples(triples []compress.ExtractedMemoryTriple) []biz.MemoryTriple {
	out := make([]biz.MemoryTriple, 0, len(triples))
	for _, t := range triples {
		out = append(out, biz.MemoryTriple{
			Subject:     t.Subject,
			Relation:    t.Relation,
			Object:      t.Object,
			ValidFrom:   t.ValidFrom,
			Confidence:  t.Confidence,
			FactIndices: append([]int(nil), t.FactIndices...),
		})
	}
	return out
}

func convertFactsToProposals(facts []compress.MemoryExtractFact, messages []biz.ConsolidateMessage, quality float64) []biz.MemoryProposal {
	out := make([]biz.MemoryProposal, 0, len(facts))
	seen := make(map[string]struct{}, len(facts))
	for _, f := range facts {
		key := strings.ToLower(f.Statement)
		if _, ok := seen[key]; ok {
			continue
		}
		// A statement whose subject is a bare pronoun cannot be resolved once
		// it is read without the conversation; drop it rather than store noise.
		if biz.HasDanglingSubject(f.Statement) {
			continue
		}
		seen[key] = struct{}{}
		p := biz.MemoryProposal{
			Layer:             biz.MemoryLayerL3,
			Statement:         f.Statement,
			Topics:            f.Topics,
			SourceMessageID:   biz.ResolveProposalMessageID(f.Statement, messages),
			ExtractionQuality: quality,
			IsPIISensitive:    f.IsPIISensitive,
			SubjectType:       f.SubjectType,
			Scope:             f.Scope,
			Confidence:        f.Confidence,
			SlotKey:           f.Slot,
		}
		out = append(out, p)
	}
	return out
}

func (e *MemoryLLMExtractor) resolveProviderModel(ctx context.Context, in biz.ConsolidateInput) (prov, mod string, err error) {
	var ag biz.Agent
	if e.agents != nil {
		agentID := strings.TrimSpace(in.AgentID)
		if agentID == "" {
			agentID = strings.TrimSpace(in.AppName)
		}
		if agentID != "" {
			ag, err = e.agents.Get(ctx, agentID)
			if err != nil {
				return "", "", err
			}
		}
	}
	var sess biz.Session
	if e.sessions != nil && strings.TrimSpace(in.SessionID) != "" {
		sess, err = e.sessions.Get(ctx, in.SessionID)
		if err != nil {
			return "", "", err
		}
	}
	prov, mod = memoryWorkerProviderModel(sess, ag)
	return
}

func memoryWorkerProviderModel(sess biz.Session, ag biz.Agent) (prov, mod string) {
	if ag.Settings != nil {
		p := strings.TrimSpace(ag.Settings.MemoryWorkerProvider)
		m := strings.TrimSpace(ag.Settings.MemoryWorkerModel)
		if p != "" && m != "" {
			return p, m
		}
		p = strings.TrimSpace(ag.Settings.L0CompressProvider)
		m = strings.TrimSpace(ag.Settings.L0CompressModel)
		if p != "" && m != "" {
			return p, m
		}
	}
	return strutil.FirstNonEmpty(sess.DefaultProvider, ag.Provider), strutil.FirstNonEmpty(sess.DefaultModel, ag.Model)
}

func buildConsolidateTranscript(messages []biz.ConsolidateMessage) string {
	lines := make([]struct{ Role, Content string }, 0, len(messages))
	for _, m := range messages {
		lines = append(lines, struct{ Role, Content string }{Role: m.Role, Content: m.Content})
	}
	return compress.BuildMemoryExtractTranscript(lines)
}
