package biz

import (
	"context"
	"sync"
	"testing"

	"aranea-agents/pkg/loggateway"
)

type stubSpiritAlignCatalogRepo struct {
	mu     sync.Mutex
	models map[string]ProviderModel
}

func newStubSpiritAlignCatalogRepo() *stubSpiritAlignCatalogRepo {
	return &stubSpiritAlignCatalogRepo{models: make(map[string]ProviderModel)}
}

func (r *stubSpiritAlignCatalogRepo) ListProviderModels(context.Context) ([]ProviderModel, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ProviderModel, 0, len(r.models))
	for _, m := range r.models {
		out = append(out, m)
	}
	return out, nil
}
func (r *stubSpiritAlignCatalogRepo) SearchProviderModels(context.Context, ProviderModelListQuery) (ProviderModelListResult, error) {
	return ProviderModelListResult{}, nil
}
func (r *stubSpiritAlignCatalogRepo) GetProviderModel(_ context.Context, id string) (ProviderModel, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.models[id]
	if !ok {
		return ProviderModel{}, ErrProviderModelNotFound
	}
	return m, nil
}
func (r *stubSpiritAlignCatalogRepo) GetProviderModelByProviderAndModel(_ context.Context, p, m string) (ProviderModel, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, row := range r.models {
		if row.Provider == p && row.Model == m {
			return row, nil
		}
	}
	return ProviderModel{}, ErrProviderModelNotFound
}
func (r *stubSpiritAlignCatalogRepo) CreateProviderModel(_ context.Context, m ProviderModel) (ProviderModel, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.models[m.ID] = m
	return m, nil
}
func (r *stubSpiritAlignCatalogRepo) UpdateProviderModel(_ context.Context, m ProviderModel) (ProviderModel, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.models[m.ID] = m
	return m, nil
}
func (r *stubSpiritAlignCatalogRepo) DeleteProviderModel(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.models, id)
	return nil
}
func (r *stubSpiritAlignCatalogRepo) UpdateProviderModelStatus(context.Context, string, string) error {
	return nil
}
func (r *stubSpiritAlignCatalogRepo) ValidateProviderPair(_ context.Context, provider, model string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range r.models {
		if m.Enabled && m.DeletedAt == "" && m.Provider == provider && m.Model == model {
			return true, nil
		}
	}
	return false, nil
}
func (r *stubSpiritAlignCatalogRepo) UpsertModelPricingRule(context.Context, ModelPricingRule) error {
	return nil
}

type stubSpiritAgentRefAligner struct {
	mu      sync.Mutex
	spirit  Agent
	updates int
}

func (s *stubSpiritAgentRefAligner) CountAgentsByProviderAndModel(context.Context, string, string) (int, error) {
	return 0, nil
}
func (s *stubSpiritAgentRefAligner) GetAgentByAgentKey(_ context.Context, key string) (Agent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if key != SpiritAgentKey || s.spirit.ID == "" {
		return Agent{}, ErrNotFound
	}
	return s.spirit, nil
}
func (s *stubSpiritAgentRefAligner) UpdateAgent(_ context.Context, a Agent) (Agent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spirit = a
	s.updates++
	return a, nil
}

func TestLlmProviderModel_AutoAlignsOrphanSpiritAndPreservesValidSelection(t *testing.T) {
	ctx := context.Background()
	repo := newStubSpiritAlignCatalogRepo()
	agentRefs := &stubSpiritAgentRefAligner{
		spirit: Agent{
			ID:       "ag-spirit",
			AgentKey: SpiritAgentKey,
			Provider: "openrouter", // orphan seed model not registered in catalog
			Model:    "gpt-4.1",
		},
	}
	uc := NewLlmProviderModelUsecase(
		repo, repo, repo, repo,
		nil,
		NewCredentialCrypto(nil, loggateway.NewNoop()),
		agentRefs,
		nil,
		loggateway.NewNoop(),
	)

	var hookSawProvider, hookSawModel string
	uc.OnCatalogChange(func() {
		agentRefs.mu.Lock()
		hookSawProvider = agentRefs.spirit.Provider
		hookSawModel = agentRefs.spirit.Model
		agentRefs.mu.Unlock()
	})

	// 1. Registering an embedding model or disabled model MUST NOT align __spirit__.
	_, err := uc.Create(ctx, ProviderModel{
		Key:        "emb-1",
		Name:       "Embedding",
		Provider:   "openai",
		Model:      "text-embedding-3-small",
		Enabled:    true,
		ConfigJSON: `{"provider_type":"embedding"}`,
	})
	if err != nil {
		t.Fatalf("Create embedding model failed: %v", err)
	}
	if agentRefs.updates != 0 || agentRefs.spirit.Provider != "openrouter" {
		t.Fatalf("embedding model must not align __spirit__, updates=%d spirit=%+v", agentRefs.updates, agentRefs.spirit)
	}

	disabledRow, err := uc.Create(ctx, ProviderModel{
		Key:      "deepseek-v3",
		Name:     "DeepSeek V3",
		Provider: "deepseek",
		Model:    "deepseek-chat",
		Enabled:  false,
	})
	if err != nil {
		t.Fatalf("Create disabled model failed: %v", err)
	}
	if agentRefs.updates != 0 {
		t.Fatalf("disabled model must not align __spirit__, updates=%d", agentRefs.updates)
	}

	// 2. Enabling that chat model via Update heals __spirit__'s orphan model BEFORE catalog hook runs.
	_, err = uc.Update(ctx, disabledRow.ID, ProviderModel{Enabled: true})
	if err != nil {
		t.Fatalf("Update enable model failed: %v", err)
	}
	if agentRefs.updates != 1 || agentRefs.spirit.Provider != "deepseek" || agentRefs.spirit.Model != "deepseek-chat" {
		t.Fatalf("expected __spirit__ aligned to deepseek/deepseek-chat, updates=%d spirit=%+v", agentRefs.updates, agentRefs.spirit)
	}
	if hookSawProvider != "deepseek" || hookSawModel != "deepseek-chat" {
		t.Fatalf("expected alignment before notifyCatalogChange hook, hook saw %s/%s", hookSawProvider, hookSawModel)
	}

	// 3. Registering a second valid chat model MUST NOT overwrite __spirit__'s now-valid model!
	_, err = uc.Create(ctx, ProviderModel{
		Key:      "claude-sonnet",
		Name:     "Claude Sonnet",
		Provider: "anthropic",
		Model:    "claude-sonnet-4-5",
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("Create second chat model failed: %v", err)
	}
	if agentRefs.updates != 1 || agentRefs.spirit.Provider != "deepseek" || agentRefs.spirit.Model != "deepseek-chat" {
		t.Fatalf("must preserve valid user/active __spirit__ model, updates=%d spirit=%+v", agentRefs.updates, agentRefs.spirit)
	}

	// 4. Empty __spirit__ model also auto-aligns on Create.
	agentRefs.mu.Lock()
	agentRefs.spirit.Provider = ""
	agentRefs.spirit.Model = ""
	agentRefs.mu.Unlock()

	_, err = uc.Create(ctx, ProviderModel{
		Key:      "qwen-max",
		Name:     "Qwen Max",
		Provider: "dashscope",
		Model:    "qwen-max",
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("Create third chat model failed: %v", err)
	}
	if agentRefs.updates != 2 || agentRefs.spirit.Provider != "dashscope" || agentRefs.spirit.Model != "qwen-max" {
		t.Fatalf("expected empty __spirit__ aligned to dashscope/qwen-max, updates=%d spirit=%+v", agentRefs.updates, agentRefs.spirit)
	}
}

func TestLlmProviderModel_SpiritSkipsNonChatModelsAndRealignsOnDisable(t *testing.T) {
	ctx := context.Background()
	repo := newStubSpiritAlignCatalogRepo()
	agentRefs := &stubSpiritAgentRefAligner{
		spirit: Agent{
			ID:       "ag-spirit",
			AgentKey: SpiritAgentKey,
			Provider: "openrouter", // orphan seed model
			Model:    "gpt-4.1",
		},
	}
	uc := NewLlmProviderModelUsecase(
		repo, repo, repo, repo,
		nil,
		NewCredentialCrypto(nil, loggateway.NewNoop()),
		agentRefs,
		nil,
		loggateway.NewNoop(),
	)

	// 1. Registering non-chat models (rerank, STT, TTS, image, non-text capability) MUST NOT align __spirit__.
	nonChatCases := []ProviderModel{
		{Key: "rerank-1", Name: "BGE Reranker", Provider: "siliconflow", Model: "bge-reranker-v2-m3", Enabled: true},
		{Key: "stt-1", Name: "Whisper", Provider: "openai", Model: "whisper-1", Enabled: true, ConfigJSON: `{"provider_type":"stt"}`},
		{Key: "tts-1", Name: "TTS", Provider: "openai", Model: "tts-1", Enabled: true, ConfigJSON: `{"provider_type":"tts"}`},
		{Key: "img-1", Name: "DALL-E 3", Provider: "openai", Model: "dall-e-3", Enabled: true, ConfigJSON: `{"provider_type":"image"}`},
		{Key: "notext-1", Name: "Custom Non-Text", Provider: "custom", Model: "my-vision-only", Enabled: true, CapabilitiesExplicit: true, Capabilities: ModelCapabilities{Text: false, Vision: true}},
		{Key: "video-1", Name: "Sora", Provider: "openai", Model: "sora-2", Enabled: true},
		{Key: "mod-1", Name: "Moderation", Provider: "openai", Model: "omni-moderation-latest", Enabled: true, ConfigJSON: `{"provider_type":"moderation"}`},
	}
	for _, m := range nonChatCases {
		if _, err := uc.Create(ctx, m); err != nil {
			t.Fatalf("Create(%s) failed: %v", m.Key, err)
		}
	}
	if agentRefs.updates != 0 || agentRefs.spirit.Provider != "openrouter" || agentRefs.spirit.Model != "gpt-4.1" {
		t.Fatalf("non-chat models must NEVER align __spirit__, updates=%d spirit=%+v", agentRefs.updates, agentRefs.spirit)
	}

	// 2. Register two valid chat models; first aligns __spirit__.
	chat1, err := uc.Create(ctx, ProviderModel{
		Key:      "chat-1",
		Name:     "DeepSeek Chat",
		Provider: "deepseek",
		Model:    "deepseek-chat",
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("Create chat-1 failed: %v", err)
	}
	if agentRefs.updates != 1 || agentRefs.spirit.Provider != "deepseek" || agentRefs.spirit.Model != "deepseek-chat" {
		t.Fatalf("expected __spirit__ aligned to deepseek/deepseek-chat, updates=%d spirit=%+v", agentRefs.updates, agentRefs.spirit)
	}

	_, err = uc.Create(ctx, ProviderModel{
		Key:      "chat-2",
		Name:     "Claude Sonnet",
		Provider: "anthropic",
		Model:    "claude-sonnet-4-5",
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("Create chat-2 failed: %v", err)
	}
	if agentRefs.updates != 1 {
		t.Fatalf("second chat model must not overwrite active __spirit__, updates=%d", agentRefs.updates)
	}

	// 3. Disabling the model currently bound to __spirit__ automatically switches __spirit__
	// to the remaining enabled chat model BEFORE notifyCatalogChange fires.
	var hookSawProvider, hookSawModel string
	uc.OnCatalogChange(func() {
		agentRefs.mu.Lock()
		hookSawProvider = agentRefs.spirit.Provider
		hookSawModel = agentRefs.spirit.Model
		agentRefs.mu.Unlock()
	})

	_, err = uc.Update(ctx, chat1.ID, ProviderModel{Enabled: false})
	if err != nil {
		t.Fatalf("Update disable active spirit model failed: %v", err)
	}
	if agentRefs.updates != 2 || agentRefs.spirit.Provider != "anthropic" || agentRefs.spirit.Model != "claude-sonnet-4-5" {
		t.Fatalf("expected __spirit__ re-aligned to anthropic/claude-sonnet-4-5, updates=%d spirit=%+v", agentRefs.updates, agentRefs.spirit)
	}
	if hookSawProvider != "anthropic" || hookSawModel != "claude-sonnet-4-5" {
		t.Fatalf("expected re-alignment before notifyCatalogChange hook, hook saw %s/%s", hookSawProvider, hookSawModel)
	}
}
