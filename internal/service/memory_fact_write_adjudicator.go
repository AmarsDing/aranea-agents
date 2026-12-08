package service

import (
	"context"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/compress"
	"aranea-agents/internal/decide"
	"aranea-agents/internal/provider"
	"aranea-agents/pkg/loggateway"

	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
)

// liveAdjudicationParallelism bounds concurrent live JEV evaluations per batch.
const liveAdjudicationParallelism = 4

// MemoryFactWriteAdjudicator implements biz.FactWriteAdjudicator: the LLM
// operation-semantics verdict (ADD/UPDATE/DELETE/NOOP) for contested fact
// candidates in the unified write pipeline (P1-3).
//
// Model resolution mirrors MemoryLLMExtractor: agent MemoryWorker →
// L0Compress → agent/session default via ModelCatalog.
type MemoryFactWriteAdjudicator struct {
	agents       *biz.AgentUsecase
	sessions     *biz.SessionUsecase
	modelCatalog *biz.LlmProviderModelUsecase
	rt           *provider.RoundTrip
	llmDisabled  bool
	liveGate     *decide.LiveAdjudicationGate
	lg           loggateway.Logger
}

// SetLiveGate attaches an optional calibrated JEV System-One live adjudication
// gate (Wave A2). When enabled and calibrated, high-confidence non-delete
// verdicts bypass the 1-5s LLM call in ~15-35ms while preserving fail-open fallback.
func (a *MemoryFactWriteAdjudicator) SetLiveGate(g *decide.LiveAdjudicationGate) {
	if a != nil {
		a.liveGate = g
	}
}

// MemoryFactWriteAdjudicatorConfig holds all dependencies.
type MemoryFactWriteAdjudicatorConfig struct {
	Agents       *biz.AgentUsecase
	Sessions     *biz.SessionUsecase
	ModelCatalog *biz.LlmProviderModelUsecase
	RoundTrip    *provider.RoundTrip
	LLMDisabled  bool
	Logger       loggateway.Logger
}

// NewMemoryFactWriteAdjudicator creates the adjudicator. Returns nil when
// LLM access is impossible (pipeline then falls back to heuristic ADD).
func NewMemoryFactWriteAdjudicator(cfg MemoryFactWriteAdjudicatorConfig) *MemoryFactWriteAdjudicator {
	if cfg.ModelCatalog == nil || cfg.RoundTrip == nil || cfg.LLMDisabled {
		return nil
	}
	lg := cfg.Logger
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &MemoryFactWriteAdjudicator{
		agents:       cfg.Agents,
		sessions:     cfg.Sessions,
		modelCatalog: cfg.ModelCatalog,
		rt:           cfg.RoundTrip,
		llmDisabled:  cfg.LLMDisabled,
		liveGate:     decide.NewLiveAdjudicationGateFromEnv(decide.DeciderFromEnv(lg)),
		lg:           lg.With(loggateway.Domain("fact_write_adjudicator")),
	}
}

var _ biz.FactWriteAdjudicator = (*MemoryFactWriteAdjudicator)(nil)

// AdjudicateFactWrites verdicts each contested candidate. When a calibrated
// local JEV System-One LiveAdjudicationGate is enabled, high-confidence items
// resolve in ~15-35ms; remaining / low-confidence / single-evidence DELETE
// items fail-open to the batch LLM call.
func (a *MemoryFactWriteAdjudicator) AdjudicateFactWrites(ctx context.Context, agentID, userID string, items []biz.FactAdjudicationItem) ([]biz.FactAdjudicationVerdict, error) {
	if a == nil || len(items) == 0 {
		return nil, nil
	}

	var preResolved []biz.FactAdjudicationVerdict
	var llmItems []biz.FactAdjudicationItem
	var llmOrigIdx []int
	if a.liveGate != nil && a.liveGate.Enabled {
		// Each item has its own state, so items cannot share one forward pass;
		// they are evaluated concurrently (bounded) instead of one after
		// another, keeping the batch's added latency near one model call.
		decs := make([]decide.LiveAdjudicationDecision, len(items))
		sem := make(chan struct{}, liveAdjudicationParallelism)
		var wg sync.WaitGroup
		for idx, it := range items {
			candSlot := decide.AdjudicationCandidateSlot{
				Statement:      it.Candidate.Statement,
				FactKind:       it.Candidate.FactKind,
				Modality:       string(it.Candidate.Modality),
				HasUpdateCue:   biz.HasPreferenceUpdateCue(it.Candidate.Statement),
				IsHypothetical: biz.StripEvalHypotheticalClauses(it.Candidate.Statement) != it.Candidate.Statement,
				SlotKey:        biz.PreferenceSlotKey(it.Candidate.Statement),
			}
			nbSlots := make([]decide.AdjudicationNeighborSlot, 0, len(it.Neighbors))
			for ni, n := range it.Neighbors {
				nbSlots = append(nbSlots, decide.AdjudicationNeighborSlot{
					Ordinal:   ni,
					Statement: n.Statement,
					FactKind:  n.FactKind,
				})
			}
			// The second, independent evidence a DELETE needs (P11-②): the new
			// statement itself explicitly retracts, and there is exactly one
			// neighbor it could be retracting.
			corroborated := len(it.Neighbors) == 1 && biz.HasRetractionCue(it.Candidate.Statement)
			wg.Add(1)
			go func(i int, cs decide.AdjudicationCandidateSlot, ns []decide.AdjudicationNeighborSlot, corr bool) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				decs[i] = a.liveGate.Evaluate(ctx, cs, ns, corr)
			}(idx, candSlot, nbSlots, corroborated)
		}
		wg.Wait()
		for idx, it := range items {
			dec := decs[idx]
			// Only accept JEV update/delete directly when there is a single unambiguous
			// neighbor; multi-neighbor update/delete defers to LLM so target selection
			// never blindly overwrites Neighbors[0].
			canUseTarget := dec.Operation != string(biz.FactWriteOpUpdate) && dec.Operation != string(biz.FactWriteOpDelete)
			if !canUseTarget && len(it.Neighbors) == 1 {
				canUseTarget = true
			}
			if dec.UseJEV && canUseTarget {
				targetID := ""
				if (dec.Operation == string(biz.FactWriteOpUpdate) || dec.Operation == string(biz.FactWriteOpDelete)) && len(it.Neighbors) == 1 {
					targetID = it.Neighbors[0].FactID
				}
				preResolved = append(preResolved, biz.FactAdjudicationVerdict{
					Ordinal:      idx,
					Statement:    it.Candidate.Statement,
					Operation:    biz.FactWriteOperation(dec.Operation),
					TargetFactID: targetID,
				})
				continue
			}
			llmItems = append(llmItems, it)
			llmOrigIdx = append(llmOrigIdx, idx)
		}
		if len(llmItems) == 0 {
			return preResolved, nil
		}
	} else {
		llmItems = items
		llmOrigIdx = make([]int, len(items))
		for i := range items {
			llmOrigIdx[i] = i
		}
	}

	prov, mod := a.resolveProviderModel(ctx, agentID)
	if prov == "" || mod == "" {
		if len(preResolved) > 0 {
			return preResolved, nil
		}
		return nil, biz.ErrLLMExtractorUnavailable
	}
	m, err := provider.TRPCModelForProviderModel(ctx, a.modelCatalog, a.rt, prov, mod, a.lg)
	if err != nil {
		if len(preResolved) > 0 {
			return preResolved, nil
		}
		return nil, err
	}

	promptItems := make([]compress.FactAdjudicationPromptItem, 0, len(llmItems))
	for _, it := range llmItems {
		neighbors := make([]compress.FactAdjudicationPromptNeighbor, 0, len(it.Neighbors))
		for _, n := range it.Neighbors {
			neighbors = append(neighbors, compress.FactAdjudicationPromptNeighbor{
				ID:        n.FactID,
				Statement: n.Statement,
				Kind:      n.FactKind,
			})
		}
		promptItems = append(promptItems, compress.FactAdjudicationPromptItem{
			Statement: it.Candidate.Statement,
			Kind:      it.Candidate.FactKind,
			Neighbors: neighbors,
		})
	}

	callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req := trpcmodel.NewRequest([]trpcmodel.Message{
		{Role: trpcmodel.RoleSystem, Content: compress.FactAdjudicationSystemPrompt},
		{Role: trpcmodel.RoleUser, Content: compress.BuildFactAdjudicationPrompt(promptItems)},
	})
	respCh, err := m.GenerateContent(callCtx, req)
	if err != nil {
		if len(preResolved) > 0 {
			return preResolved, nil
		}
		return nil, err
	}
	var deltaText, msgText strings.Builder
	for resp := range respCh {
		if resp.Error != nil {
			if len(preResolved) > 0 {
				return preResolved, nil
			}
			return nil, resp.Error
		}
		for _, c := range resp.Choices {
			if c.Delta.Content != "" {
				deltaText.WriteString(c.Delta.Content)
			}
			if c.Message.Content != "" {
				msgText.WriteString(c.Message.Content)
			}
		}
	}
	text := deltaText.String()
	if strings.TrimSpace(text) == "" {
		text = msgText.String()
	}

	rawVerdicts, err := compress.ParseFactAdjudicationResponse(text)
	if err != nil {
		if len(preResolved) > 0 {
			return preResolved, nil
		}
		return nil, err
	}
	out := make([]biz.FactAdjudicationVerdict, 0, len(preResolved)+len(rawVerdicts))
	out = append(out, preResolved...)
	for _, v := range rawVerdicts {
		origOrd := -1
		if v.Ordinal >= 0 && v.Ordinal < len(llmOrigIdx) {
			origOrd = llmOrigIdx[v.Ordinal]
		}
		out = append(out, biz.FactAdjudicationVerdict{
			Ordinal:      origOrd,
			Statement:    v.Statement,
			Operation:    biz.FactWriteOperation(v.Operation),
			TargetFactID: v.TargetID,
		})
	}
	return out, nil
}

// resolveProviderModel resolves the adjudication model from agent settings
// (MemoryWorker → L0Compress → agent default). Session defaults apply when a
// session is reachable via the agent's recent context; userID is currently
// informational only.
func (a *MemoryFactWriteAdjudicator) resolveProviderModel(ctx context.Context, agentID string) (prov, mod string) {
	var ag biz.Agent
	if a.agents != nil && strings.TrimSpace(agentID) != "" {
		var err error
		ag, err = a.agents.Get(ctx, agentID)
		if err != nil {
			a.lg.Warn("adjudicator: agent lookup failed, no model", loggateway.Err(err))
			return "", ""
		}
	}
	p, m := memoryWorkerProviderModel(biz.Session{}, ag)
	return p, m
}
