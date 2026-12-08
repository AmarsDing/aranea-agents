package biz

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"aranea-agents/pkg/loggateway"
)

type stubLLObsRW struct {
	ObservationReadWriter
	mu        sync.Mutex
	items     []Observation
	listCalls int
}

func (s *stubLLObsRW) ListByAgent(_ context.Context, agentID string, _ time.Time) ([]Observation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listCalls++
	var out []Observation
	for _, o := range s.items {
		if o.AgentID == agentID {
			out = append(out, o)
		}
	}
	return out, nil
}
func (s *stubLLObsRW) Create(_ context.Context, o Observation) (Observation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = append(s.items, o)
	return o, nil
}
func (s *stubLLObsRW) BatchCreate(_ context.Context, obs []Observation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = append(s.items, obs...)
	return nil
}

type stubLLPatternRW struct {
	mu        sync.Mutex
	items     []Pattern
	listCalls int
	listErr   error
}

func (s *stubLLPatternRW) ListByAgent(_ context.Context, agentID string, status string) ([]Pattern, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listCalls++
	if s.listErr != nil {
		return nil, s.listErr
	}
	var out []Pattern
	for _, p := range s.items {
		if p.AgentID == agentID && (status == "" || string(p.Status) == status) {
			out = append(out, p)
		}
	}
	return out, nil
}
func (s *stubLLPatternRW) GetByID(_ context.Context, id string) (Pattern, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.items {
		if p.ID == id {
			return p, nil
		}
	}
	return Pattern{}, ErrNotFound
}
func (s *stubLLPatternRW) Create(_ context.Context, p Pattern) (Pattern, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = append(s.items, p)
	return p, nil
}
func (s *stubLLPatternRW) UpdateStatus(_ context.Context, id string, status PatternStatus) (Pattern, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			s.items[i].Status = status
			return s.items[i], nil
		}
	}
	return Pattern{}, ErrNotFound
}

type stubLLAgentRepo struct {
	AgentRepository
	agents map[string]Agent
}

func (r stubLLAgentRepo) GetAgentByID(_ context.Context, id string) (Agent, error) {
	a, ok := r.agents[id]
	if !ok {
		return Agent{}, ErrNotFound
	}
	return a, nil
}

type stubLLCaller struct {
	mu      sync.Mutex
	calls   int
	lastReq LLMCallRequest
	reply   string
	err     error
}

func (c *stubLLCaller) Call(ctx context.Context, req LLMCallRequest) (string, int, error) {
	c.mu.Lock()
	c.calls++
	c.lastReq = req
	reply, err := c.reply, c.err
	c.mu.Unlock()
	if err != nil {
		return "", 0, err
	}
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	return reply, 64, nil
}

type stubLLCatalogRepo struct {
	LlmProviderModelRepo
	models []ProviderModel
}

func (r stubLLCatalogRepo) ListProviderModels(context.Context) ([]ProviderModel, error) {
	return append([]ProviderModel(nil), r.models...), nil
}
func (r stubLLCatalogRepo) ValidateProviderPair(_ context.Context, provider, model string) (bool, error) {
	for _, m := range r.models {
		if m.Enabled && m.Provider == provider && m.Model == model {
			return true, nil
		}
	}
	return false, nil
}

func TestDetectPatterns_DeduplicatesUnhandledDetectedPatternsOfSameKind(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	obsRW := &stubLLObsRW{
		items: []Observation{
			{ID: "o1", AgentID: "ag-1", Kind: ObservationKindMemoryMiss, Content: "miss 1", ObservedAt: now},
			{ID: "o2", AgentID: "ag-1", Kind: ObservationKindMemoryMiss, Content: "miss 2", ObservedAt: now},
			{ID: "o3", AgentID: "ag-1", Kind: ObservationKindMemoryMiss, Content: "miss 3", ObservedAt: now},
		},
	}
	patRW := &stubLLPatternRW{}
	propRW := newMockProposalRW()
	uc := NewLearningLoopUsecase(obsRW, patRW, propRW, nil, loggateway.NewNoop())

	// First pass creates 1 PatternStatusDetected pattern ("频繁记忆未命中: 3 次").
	first, err := uc.DetectPatterns(ctx, "ag-1")
	if err != nil {
		t.Fatalf("first DetectPatterns error: %v", err)
	}
	if len(first) != 1 {
		t.Fatalf("expected 1 detected pattern, got %d", len(first))
	}

	// Add 4th observation so describeBucket changes to "频繁记忆未命中: 4 次";
	// while previous pattern is still PatternStatusDetected, DetectPatterns must NOT pile up a duplicate!
	_, _ = obsRW.Create(ctx, Observation{ID: "o4", AgentID: "ag-1", Kind: ObservationKindMemoryMiss, Content: "miss 4", ObservedAt: now})
	second, err := uc.DetectPatterns(ctx, "ag-1")
	if err != nil {
		t.Fatalf("second DetectPatterns error: %v", err)
	}
	if len(second) != 0 {
		t.Fatalf("expected 0 duplicate patterns while Status==detected, got %d (%+v)", len(second), second)
	}

	// Once human confirms the pattern, new frequency bucket can be detected if count changed,
	// whereas identical baseDesc remains deduplicated.
	_, _ = uc.UpdatePatternStatus(ctx, first[0].ID, PatternStatusConfirmed)
	third, err := uc.DetectPatterns(ctx, "ag-1")
	if err != nil {
		t.Fatalf("third DetectPatterns error: %v", err)
	}
	if len(third) != 1 {
		t.Fatalf("expected 1 new pattern after prior was confirmed and frequency grew, got %d", len(third))
	}
}

func TestGenerateProposals_LLMEnhancementAndSilentFallbacks(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	obsRW := &stubLLObsRW{
		items: []Observation{
			{ID: "obs-1", AgentID: "ag-1", Kind: ObservationKindToolCall, Content: "read_file missing path arg", Metadata: `{"tool_name":"read_file"}`, ObservedAt: now},
			{ID: "obs-2", AgentID: "ag-1", Kind: ObservationKindToolCall, Content: "read_file relative path rejected", Metadata: `{"tool_name":"read_file"}`, ObservedAt: now},
			{ID: "obs-3", AgentID: "ag-1", Kind: ObservationKindToolCall, Content: "read_file succeeded with abs path", Metadata: `{"tool_name":"read_file"}`, ObservedAt: now},
		},
	}
	patRW := &stubLLPatternRW{}
	propRW := newMockProposalRW()
	agentRepo := stubLLAgentRepo{
		agents: map[string]Agent{
			"ag-1": {ID: "ag-1", Provider: "anthropic", Model: "claude-sonnet-4-5"},
			"ag-2": {ID: "ag-2", Provider: "", Model: ""},
		},
	}
	uc := NewLearningLoopUsecase(obsRW, patRW, propRW, agentRepo, loggateway.NewNoop())

	pat := Pattern{
		ID:          "pat-1",
		AgentID:     "ag-1",
		Kind:        string(ObservationKindToolCall),
		Description: "高频工具调用模式: read_file(3)",
		Frequency:   3,
		Confidence:  0.8,
		Evidence:    `["obs-1","obs-2","obs-3"]`,
		Status:      PatternStatusDetected,
	}

	// 1. JSON draft synthesis using target Agent's own Provider/Model + observation samples.
	callerJSON := &stubLLCaller{
		reply: `{"title":"规范 read_file 绝对路径调用检查","content":"## 改进规则\n1. 调用 read_file 前必须确认路径为绝对路径。"}`,
	}
	uc.SetLLM(callerJSON, nil, nil)
	props, err := uc.GenerateProposals(ctx, "ag-1", []Pattern{pat})
	if err != nil || len(props) != 1 {
		t.Fatalf("GenerateProposals JSON failed: len=%d err=%v", len(props), err)
	}
	if props[0].Title != "规范 read_file 绝对路径调用检查" || !strings.Contains(props[0].Content, "绝对路径") {
		t.Fatalf("expected LLM JSON proposal, got %+v", props[0])
	}
	if callerJSON.lastReq.Provider != "anthropic" || callerJSON.lastReq.Model != "claude-sonnet-4-5" {
		t.Fatalf("expected agent's own provider/model, got %+v", callerJSON.lastReq)
	}
	if !strings.Contains(callerJSON.lastReq.User, "read_file missing path arg") {
		t.Fatalf("expected observation samples in LLM prompt, got %q", callerJSON.lastReq.User)
	}

	// 2. Markdown draft + Catalog fallback (skipping embedding model when agent has no model).
	catRepo := stubLLCatalogRepo{
		models: []ProviderModel{
			{ID: "m-emb", Provider: "openai", Model: "text-embedding-3-small", Enabled: true},
			{ID: "m-chat", Provider: "openrouter", Model: "gpt-4.1-mini", Enabled: true},
		},
	}
	catUC := NewLlmProviderModelUsecase(catRepo, catRepo, catRepo, catRepo, nil, NewCredentialCrypto(nil, loggateway.NewNoop()), nil, nil, loggateway.NewNoop())
	callerMD := &stubLLCaller{
		reply: "# 补充工具前置校验技能\n\n- 校验必填字段非空\n- 路径统一转为工作区绝对路径",
	}
	uc.SetLLM(callerMD, nil, catUC)
	propsMD, err := uc.GenerateProposals(ctx, "ag-2", []Pattern{pat})
	if err != nil || len(propsMD) != 1 {
		t.Fatalf("GenerateProposals Markdown failed: len=%d err=%v", len(propsMD), err)
	}
	if callerMD.lastReq.Provider != "openrouter" || callerMD.lastReq.Model != "gpt-4.1-mini" {
		t.Fatalf("expected catalog chat model fallback skipping embedding model, got %+v", callerMD.lastReq)
	}
	if propsMD[0].Title != "补充工具前置校验技能" || !strings.Contains(propsMD[0].Content, "校验必填字段非空") {
		t.Fatalf("expected parsed Markdown proposal, got %+v", propsMD[0])
	}

	// 3. Fallback cases: LLM error / timeout, malformed JSON, and no available model all silently produce deterministic title/content.
	wantDetTitle := proposalTitle(pat)
	wantDetContent := proposalContent(pat)

	for _, tc := range []struct {
		name   string
		caller *stubLLCaller
		cat    *LlmProviderModelUsecase
		agent  string
	}{
		{name: "llm_error", caller: &stubLLCaller{err: errors.New("context deadline exceeded")}, cat: catUC, agent: "ag-1"},
		{name: "malformed_json", caller: &stubLLCaller{reply: `{"title":"broken"`}, cat: catUC, agent: "ag-1"},
		{name: "unstructured_text", caller: &stubLLCaller{reply: "ok sure"}, cat: catUC, agent: "ag-1"},
		{name: "no_model_available", caller: &stubLLCaller{reply: `{"title":"unused","content":"unused"}`}, cat: nil, agent: "ag-2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uc.SetLLM(tc.caller, nil, tc.cat)
			got, gerr := uc.GenerateProposals(ctx, tc.agent, []Pattern{pat})
			if gerr != nil || len(got) != 1 {
				t.Fatalf("GenerateProposals(%s) unexpected err=%v len=%d", tc.name, gerr, len(got))
			}
			if got[0].Title != wantDetTitle || got[0].Content != wantDetContent {
				t.Fatalf("expected deterministic fallback on %s, got title=%q content=%q", tc.name, got[0].Title, got[0].Content)
			}
		})
	}
}

func TestLearningLoop_RedactionTruncationAndHoistedQueries(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	// 1. Secret redaction in observation samples.
	rawSample := "Authorization: Bearer abc.def.ghi token=tok_secret_999 api_key=my_api_key_123 " +
		"password=supersecret secret=topsecret sk-1234567890abcdef ghp_1234567890abcdefghij123456 " +
		`AKIAIOSFODNN7EXAMPLE {"password":"json_pw_777","api_key":"json_key_888","token":"json_tok_999"} ` +
		"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U"
	redacted := redactProposalSample(rawSample)
	for _, leaked := range []string{
		"abc.def.ghi", "tok_secret_999", "my_api_key_123", "supersecret", "topsecret",
		"json_pw_777", "json_key_888", "json_tok_999",
		"sk-1234567890abcdef", "ghp_1234567890abcdefghij123456", "AKIAIOSFODNN7EXAMPLE",
		"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9",
	} {
		if strings.Contains(redacted, leaked) {
			t.Fatalf("expected secret %q to be redacted, got %q", leaked, redacted)
		}
	}

	// 2. LLM output truncation (title <= 200 runes, content <= 8000 runes) and JSON array rejection.
	longTitle := strings.Repeat("标", 250)
	longContent := strings.Repeat("内", 9000)
	gotTitle, gotContent, ok := parseLLMProposalDraft(`{"title":"`+longTitle+`","content":"`+longContent+`"}`, "fallback")
	if !ok {
		t.Fatal("expected valid JSON draft to parse")
	}
	if utf8.RuneCountInString(gotTitle) != 200 {
		t.Fatalf("expected title truncated to 200 runes, got %d", utf8.RuneCountInString(gotTitle))
	}
	if utf8.RuneCountInString(gotContent) != 8000 {
		t.Fatalf("expected content truncated to 8000 runes, got %d", utf8.RuneCountInString(gotContent))
	}
	if _, _, okArr := parseLLMProposalDraft(`[{"title":"a","content":"b"}]`, "fallback"); okArr {
		t.Fatal("expected JSON array to be rejected")
	}

	// 3. DetectPatterns calls patterns.ListByAgent only ONCE across multiple buckets, and propagates listErr.
	obsRW := &stubLLObsRW{
		items: []Observation{
			{ID: "o1", AgentID: "ag-1", Kind: ObservationKindMemoryMiss, Content: "miss 1", ObservedAt: now},
			{ID: "o2", AgentID: "ag-1", Kind: ObservationKindMemoryMiss, Content: "miss 2", ObservedAt: now},
			{ID: "o3", AgentID: "ag-1", Kind: ObservationKindMemoryMiss, Content: "miss 3", ObservedAt: now},
			{ID: "o4", AgentID: "ag-1", Kind: ObservationKindFeedback, Content: "bad 1", ObservedAt: now},
			{ID: "o5", AgentID: "ag-1", Kind: ObservationKindFeedback, Content: "bad 2", ObservedAt: now},
			{ID: "o6", AgentID: "ag-1", Kind: ObservationKindFeedback, Content: "bad 3", ObservedAt: now},
		},
	}
	patRW := &stubLLPatternRW{}
	propRW := newMockProposalRW()
	uc := NewLearningLoopUsecase(obsRW, patRW, propRW, nil, loggateway.NewNoop())

	detected, err := uc.DetectPatterns(ctx, "ag-1")
	if err != nil || len(detected) != 2 {
		t.Fatalf("DetectPatterns got len=%d err=%v, want 2/nil", len(detected), err)
	}
	if patRW.listCalls != 1 {
		t.Fatalf("expected patterns.ListByAgent called once across 2 buckets, got %d", patRW.listCalls)
	}

	patRW.listErr = errors.New("db read error")
	if _, err := uc.DetectPatterns(ctx, "ag-1"); err == nil {
		t.Fatal("expected DetectPatterns to return error when patterns.ListByAgent fails")
	}
	patRW.listErr = nil

	// 4. GenerateProposals hoists obs.ListByAgent outside pattern loop (1 call for 2 patterns).
	obsRW.listCalls = 0
	catRepo := stubLLCatalogRepo{
		models: []ProviderModel{
			{ID: "m-chat", Provider: "openrouter", Model: "gpt-4.1-mini", Enabled: true},
		},
	}
	catUC := NewLlmProviderModelUsecase(catRepo, catRepo, catRepo, catRepo, nil, NewCredentialCrypto(nil, loggateway.NewNoop()), nil, nil, loggateway.NewNoop())
	caller := &stubLLCaller{reply: `{"title":"优化","content":"内容"}`}
	uc.SetLLM(caller, nil, catUC)
	props, err := uc.GenerateProposals(ctx, "ag-1", detected)
	if err != nil || len(props) != 2 {
		t.Fatalf("GenerateProposals got len=%d err=%v", len(props), err)
	}
	if obsRW.listCalls != 1 {
		t.Fatalf("expected obs.ListByAgent called once across 2 patterns, got %d", obsRW.listCalls)
	}
}
