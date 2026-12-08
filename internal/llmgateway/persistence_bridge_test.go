package llmgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/fleet"
	"aranea-agents/internal/biz/usage"
	"aranea-agents/pkg/loggateway"
)

type memPersistenceStore struct {
	mu        sync.Mutex
	state     map[string]string
	members   map[string]UpstreamMember
	groups    map[string]RoutingGroup
	keys      map[string]PersistedVirtualKey
	revokeErr error
}

func newMemPersistenceStore() *memPersistenceStore {
	return &memPersistenceStore{
		state:   make(map[string]string),
		members: make(map[string]UpstreamMember),
		groups:  make(map[string]RoutingGroup),
		keys:    make(map[string]PersistedVirtualKey),
	}
}

func (s *memPersistenceStore) GetState(_ context.Context, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.state[key]
	return v, ok, nil
}

func (s *memPersistenceStore) SetState(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[key] = value
	return nil
}

func (s *memPersistenceStore) SetStateIfAbsent(_ context.Context, key, value string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.state[key]; ok && existing != "" {
		return existing, nil
	}
	s.state[key] = value
	return value, nil
}

func (s *memPersistenceStore) ListMembers(_ context.Context) ([]UpstreamMember, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]UpstreamMember, 0, len(s.members))
	for _, m := range s.members {
		out = append(out, m)
	}
	return out, nil
}

func (s *memPersistenceStore) UpsertMember(_ context.Context, m UpstreamMember) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.members[scopedKey(m.WorkspaceID, m.ID)] = m
	return nil
}

func (s *memPersistenceStore) DeleteMember(_ context.Context, workspaceID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.members, scopedKey(workspaceID, id))
	return nil
}

func (s *memPersistenceStore) ListGroups(_ context.Context) ([]RoutingGroup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]RoutingGroup, 0, len(s.groups))
	for _, g := range s.groups {
		out = append(out, g)
	}
	return out, nil
}

func (s *memPersistenceStore) UpsertGroup(_ context.Context, g RoutingGroup) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.groups[scopedKey(g.WorkspaceID, g.ID)] = g
	return nil
}

func (s *memPersistenceStore) DeleteGroup(_ context.Context, workspaceID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.groups, scopedKey(workspaceID, id))
	return nil
}

func (s *memPersistenceStore) ListVirtualKeys(_ context.Context) ([]PersistedVirtualKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PersistedVirtualKey, 0, len(s.keys))
	for _, k := range s.keys {
		out = append(out, k)
	}
	return out, nil
}

func (s *memPersistenceStore) UpsertVirtualKey(_ context.Context, k PersistedVirtualKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[k.ID] = k
	return nil
}

func (s *memPersistenceStore) AddVirtualKeySpend(_ context.Context, keyID string, deltaMicroUSD int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if k, ok := s.keys[keyID]; ok {
		k.SpentMicroUSD += deltaMicroUSD
		s.keys[keyID] = k
	}
	return nil
}

func (s *memPersistenceStore) RevokeVirtualKey(_ context.Context, keyID string, revokedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.revokeErr != nil {
		return s.revokeErr
	}
	if k, ok := s.keys[keyID]; ok {
		k.Revoked = true
		k.RevokedAt = revokedAt
		s.keys[keyID] = k
	}
	return nil
}

func TestPersistenceRoundTripHydrationAndNoPlaintextKeyStored(t *testing.T) {
	ctx := context.Background()
	store := newMemPersistenceStore()

	gw1 := New(NewRouter(), nil, nil, NewKeyStore([]byte("0123456789abcdef0123456789abcdef")), loggateway.NewNoop())
	if err := gw1.HydrateFromStore(ctx, store); err != nil {
		t.Fatalf("hydrate gw1: %v", err)
	}
	if err := gw1.Router().RegisterMember(UpstreamMember{
		ID: "deepseek-fast", ProviderName: "deepseek", Protocol: ProtoOpenAIChat,
		BaseURL: "https://api.deepseek.com", APIKey: "sk-live-secret", Model: "deepseek-chat",
		AuthKind: AuthAPIKey, RPM: 120,
		Pricing: MemberPricing{InputMicroUSD: 200_000, OutputMicroUSD: 400_000},
	}); err != nil {
		t.Fatalf("register member: %v", err)
	}
	if err := gw1.Router().UpsertGroup(RoutingGroup{
		ID: "group/default", Strategy: StrategyOrder, Members: []string{"deepseek-fast"},
		CacheSticky: true, StickyTTL: 10 * time.Minute,
	}); err != nil {
		t.Fatalf("upsert group: %v", err)
	}

	vk, err := gw1.Keys().Issue("ws-prod", "task-1", "claude", []string{"group/*"}, 10_000, time.Hour)
	if err != nil {
		t.Fatalf("issue key: %v", err)
	}
	if vk.Token == "" || vk.KeyPrefix == "" {
		t.Fatalf("expected token and prefix, got %+v", vk)
	}

	// Verify store NEVER holds raw plaintext token.
	persistedKeys, _ := store.ListVirtualKeys(ctx)
	if len(persistedKeys) != 1 {
		t.Fatalf("expected 1 persisted key, got %d", len(persistedKeys))
	}
	if persistedKeys[0].TokenHash == vk.Token || strings.Contains(persistedKeys[0].KeyPrefix, vk.Token[20:]) {
		t.Fatalf("plaintext token leaked into persistence record: %+v", persistedKeys[0])
	}

	gw1.Keys().RecordSpend(vk.ID, 4_500)

	// Cold restart: hydrate a fresh gateway from the same store.
	gw2 := New(NewRouter(), nil, nil, NewKeyStore(nil), loggateway.NewNoop())
	if err := gw2.HydrateFromStore(ctx, store); err != nil {
		t.Fatalf("hydrate gw2: %v", err)
	}
	if m, ok := gw2.Router().Member("deepseek-fast"); !ok || m.Model != "deepseek-chat" || m.APIKey != "sk-live-secret" {
		t.Fatalf("hydrated member mismatch: ok=%v member=%+v", ok, m)
	}
	res, err := gw2.Router().Resolve(ctx, &CanonicalRequest{Model: "group/default"})
	if err != nil || len(res.Candidates) != 1 || res.Candidates[0].ID != "deepseek-fast" {
		t.Fatalf("hydrated group route mismatch: res=%+v err=%v", res, err)
	}
	authVK, err := gw2.Keys().Authenticate(vk.Token)
	if err != nil {
		t.Fatalf("hydrated key failed auth: %v", err)
	}
	if authVK.SpentMicroUSD != 4_500 || authVK.KeyPrefix != vk.KeyPrefix {
		t.Fatalf("hydrated spend/prefix mismatch: %+v", authVK)
	}

	// Revoke persists across restarts.
	if err := gw2.Keys().Revoke(vk.ID); err != nil {
		t.Fatalf("revoke key: %v", err)
	}
	gw3 := New(NewRouter(), nil, nil, NewKeyStore(nil), loggateway.NewNoop())
	if err := gw3.HydrateFromStore(ctx, store); err != nil {
		t.Fatalf("hydrate gw3: %v", err)
	}
	if _, err := gw3.Keys().Authenticate(vk.Token); err == nil {
		t.Fatal("expected revoked key to stay invalid after rehydration")
	}
}

type fakeCatalogReader struct {
	models []biz.ProviderModel
}

func (f fakeCatalogReader) ListProviderModels(_ context.Context) ([]biz.ProviderModel, error) {
	return f.models, nil
}
func (f fakeCatalogReader) SearchProviderModels(_ context.Context, _ biz.ProviderModelListQuery) (biz.ProviderModelListResult, error) {
	return biz.ProviderModelListResult{}, nil
}
func (f fakeCatalogReader) GetProviderModel(_ context.Context, _ string) (biz.ProviderModel, error) {
	return biz.ProviderModel{}, nil
}
func (f fakeCatalogReader) GetProviderModelByProviderAndModel(_ context.Context, _, _ string) (biz.ProviderModel, error) {
	return biz.ProviderModel{}, nil
}

func TestModelCatalogBridgeSyncsEnabledAndEncryptedModels(t *testing.T) {
	ctx := context.Background()
	aesKey := []byte("0123456789abcdef0123456789abcdef")
	crypto := biz.NewCredentialCrypto(func(context.Context) ([]byte, error) { return aesKey, nil }, loggateway.NewNoop())
	encKey, err := crypto.EncryptSecret(ctx, "sk-decrypted-catalog-key")
	if err != nil {
		t.Fatalf("encrypt secret: %v", err)
	}

	reader := fakeCatalogReader{
		models: []biz.ProviderModel{
			{
				ID: "m1", Key: "anthropic/claude-sonnet", Provider: "anthropic", Model: "claude-3-7-sonnet",
				Enabled: true, Status: "active",
				ConfigJSON: `{"provider_type":"anthropic","api_base_url":"https://api.anthropic.com","api_key_enc":"` + encKey + `","cost":{"input_usd_per_1m":3.0,"output_usd_per_1m":15.0}}`,
			},
			{
				ID: "m2", Key: "local/qwen", Provider: "ollama", Model: "qwen2.5-coder",
				Enabled: true, Status: "active", ChannelClass: biz.ProviderChannelClassLocal,
				ConfigJSON: `{"api_base_url":"http://127.0.0.1:11434"}`,
			},
			{
				ID: "m3", Key: "disabled/model", Provider: "openai", Model: "gpt-4o",
				Enabled: false, Status: "disabled",
				ConfigJSON: `{"api_base_url":"https://api.openai.com"}`,
			},
		},
	}

	router := NewRouter()
	bridge := NewModelCatalogBridge(router, reader, crypto, loggateway.NewNoop())
	registered, skipped, err := bridge.Sync(ctx)
	if err != nil {
		t.Fatalf("catalog sync failed: %v", err)
	}
	if registered != 2 || skipped != 1 {
		t.Fatalf("registered=%d skipped=%d, want 2/1", registered, skipped)
	}
	anthro, ok := router.Member("anthropic/claude-sonnet")
	if !ok || anthro.Protocol != ProtoAnthropic || anthro.APIKey != "sk-decrypted-catalog-key" || anthro.Pricing.InputMicroUSD != 3_000_000 {
		t.Fatalf("unexpected synced anthropic member: ok=%v member=%+v", ok, anthro)
	}
	localM, ok := router.Member("local/qwen")
	if !ok || localM.AuthKind != AuthLocalModel || !localM.Unredacted {
		t.Fatalf("unexpected synced local member: ok=%v member=%+v", ok, localM)
	}
}

type fakeUsageRecorder struct {
	mu     sync.Mutex
	events []usage.TokenUsageEvent
}

func (f *fakeUsageRecorder) RecordTokenUsageEvent(_ context.Context, e usage.TokenUsageEvent) (usage.TokenUsageEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, e)
	return e, nil
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestGatewayUsageSinkAndSmallModelSavingsLedger(t *testing.T) {
	mockTransport := roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		body, _ := json.Marshal(map[string]any{
			"id": "cmpl-fast", "model": "gpt-4o-mini",
			"choices": []any{map[string]any{
				"finish_reason": "stop",
				"message":       map[string]any{"role": "assistant", "content": "done"},
			}},
			"usage": map[string]any{
				"prompt_tokens":     10_000,
				"completion_tokens": 2_000,
				"prompt_tokens_details": map[string]any{
					"cached_tokens": 5_000,
				},
			},
		})
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(bytes.NewReader(body)),
		}, nil
	})

	router := NewRouter()
	router.allowLoopback = true
	_ = router.RegisterMember(UpstreamMember{
		ID: "fast-mini", ProviderName: "openai", Protocol: ProtoOpenAIChat,
		BaseURL: "https://api.openai.example", Model: "gpt-4o-mini", AuthKind: AuthAPIKey,
		Pricing: MemberPricing{InputMicroUSD: 150_000, OutputMicroUSD: 600_000, CacheReadMicro: 75_000},
	})
	_ = router.RegisterMember(UpstreamMember{
		ID: "strong-opus", ProviderName: "anthropic", Protocol: ProtoOpenAIChat,
		BaseURL: "https://api.anthropic.example", Model: "claude-opus", AuthKind: AuthAPIKey,
		Pricing: MemberPricing{InputMicroUSD: 15_000_000, OutputMicroUSD: 75_000_000, CacheReadMicro: 1_500_000},
	})
	_ = router.RegisterGroup(RoutingGroup{
		ID: "group/auto", Strategy: StrategyOrder, Members: []string{"strong-opus", "fast-mini"},
		IntentRouting: true, FastMemberID: "fast-mini", StrongMember: "strong-opus",
	})
	router.SetIntentClassifier(fakeIntentClassifier{})

	keys := NewKeyStore([]byte("test-usage-sink-secret"))
	gw := New(router, nil, nil, keys, loggateway.NewNoop())
	gw.allowLoopback = true
	gw.localClient.Transport = mockTransport
	gw.remoteClient.Transport = mockTransport

	recorder := &fakeUsageRecorder{}
	savings := fleet.NewSmallModelSavingsLedger()
	gw.SetUsageSink(NewUsageAndSavingsSink(recorder, savings, loggateway.NewNoop()))

	vk, err := keys.Issue("ws-savings", "task-99", "coder", nil, 0, time.Hour)
	if err != nil {
		t.Fatalf("issue key: %v", err)
	}

	// 1. Small-model route saves vs strong primary model.
	reqBody := []byte(`{"model":"group/auto","messages":[{"role":"user","content":"quick question"}]}`)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/gw/v1/chat/completions", bytes.NewReader(reqBody))
	req.Header.Set("Authorization", "Bearer "+vk.Token)
	gw.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Direct primary call with cache hit also records savings vs uncached pricing.
	reqBody2 := []byte(`{"model":"strong-opus","messages":[{"role":"user","content":"cached prompt"}]}`)
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/gw/v1/chat/completions", bytes.NewReader(reqBody2))
	req2.Header.Set("Authorization", "Bearer "+vk.Token)
	gw.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on direct call, got %d: %s", rec2.Code, rec2.Body.String())
	}

	recorder.mu.Lock()
	evCount := len(recorder.events)
	recorder.mu.Unlock()
	if evCount != 2 {
		t.Fatalf("expected 2 recorded usage events, got %d", evCount)
	}

	summary := savings.Summary()
	if summary.JobCount != 2 || summary.TotalSavedMicroUSD <= 0 {
		t.Fatalf("expected 2 savings jobs with positive total saved, got %+v", summary)
	}
	if summary.ByPurposeMicroUSD["quick-qa"] <= 0 || summary.ByPurposeMicroUSD["cache_hit"] <= 0 {
		t.Fatalf("expected savings broken down by quick-qa and cache_hit, got %+v", summary.ByPurposeMicroUSD)
	}
	// M2: ProviderName populated on UsageTiming -> UsageEventRecorder ProviderCode uses provider name, not protocol.
	recorder.mu.Lock()
	firstProv := recorder.events[0].ProviderCode
	recorder.mu.Unlock()
	if firstProv != "openai" {
		t.Fatalf("expected ProviderCode=openai from UsageTiming.ProviderName, got %q", firstProv)
	}
}
