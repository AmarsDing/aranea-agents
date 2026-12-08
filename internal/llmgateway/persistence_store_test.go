package llmgateway

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

func TestKeyStoreConcurrentIssueHydrateAndPreservedReservations(t *testing.T) {
	ctx := context.Background()
	store := newMemPersistenceStore()
	ks := NewKeyStore([]byte("0123456789abcdef0123456789abcdef"))
	ks.SetStore(store)
	if err := ks.HydrateFromStore(ctx); err != nil {
		t.Fatalf("initial hydrate: %v", err)
	}
	vk, err := ks.Issue("ws-res", "t1", "agent", nil, 1000, time.Hour)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if err := ks.ReserveBudget(vk.ID, 400); err != nil {
		t.Fatalf("reserve: %v", err)
	}

	// Concurrent Issue + HydrateFromStore must be race-free (-race) and preserve ReservedMicroUSD.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		safego.Go(ctx, "test.issue", func() {
			defer wg.Done()
			_, _ = ks.Issue("ws-res", "t-conc", "agent", nil, 500, time.Hour)
		})
		safego.Go(ctx, "test.hydrate", func() {
			defer wg.Done()
			_ = ks.HydrateFromStore(ctx)
		})
	}
	wg.Wait()

	ks.mu.Lock()
	live := ks.byID[vk.ID]
	reserved := int64(0)
	if live != nil {
		reserved = live.ReservedMicroUSD
	}
	ks.mu.Unlock()
	if reserved != 400 {
		t.Fatalf("expected preserved ReservedMicroUSD=400 after HydrateFromStore, got %d", reserved)
	}

	// Atomic cold-start SetStateIfAbsent: second replica must adopt first replica's secret.
	ks2 := NewKeyStore([]byte("fedcba9876543210fedcba9876543210"))
	ks2.SetStore(store)
	if err := ks2.HydrateFromStore(ctx); err != nil {
		t.Fatalf("ks2 hydrate: %v", err)
	}
	ks.mu.Lock()
	s1 := string(ks.secret)
	ks.mu.Unlock()
	ks2.mu.Lock()
	s2 := string(ks2.secret)
	ks2.mu.Unlock()
	if s1 != s2 {
		t.Fatalf("cold-start replicas diverged on hmac secret")
	}

	// H2: Revoke fails closed when persistence fails (memory not mutated).
	store.mu.Lock()
	store.revokeErr = errors.New("db unavailable")
	store.mu.Unlock()
	if err := ks.Revoke(vk.ID); err == nil {
		t.Fatal("expected Revoke error when store fails")
	}
	if _, err := ks.Authenticate(vk.Token); err != nil {
		t.Fatalf("failed revoke must not mutate in-memory state: %v", err)
	}
}

func TestModelCatalogBridgeSkipsUndecryptableAPIKey(t *testing.T) {
	ctx := context.Background()
	wrongKey := []byte("zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz")
	goodKey := []byte("0123456789abcdef0123456789abcdef")
	encCrypto := biz.NewCredentialCrypto(func(context.Context) ([]byte, error) { return goodKey, nil }, loggateway.NewNoop())
	badCrypto := biz.NewCredentialCrypto(func(context.Context) ([]byte, error) { return wrongKey, nil }, loggateway.NewNoop())
	encSecret, err := encCrypto.EncryptSecret(ctx, "sk-secret")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	reader := fakeCatalogReader{
		models: []biz.ProviderModel{
			{
				ID: "bad-enc", Key: "openai/bad", Provider: "openai", Model: "gpt-4o",
				Enabled: true, Status: "active",
				ConfigJSON: `{"api_base_url":"https://api.openai.com","api_key_enc":"` + encSecret + `"}`,
			},
			{
				ID: "raw-enc-prefix", Key: "openai/enc-prefix", Provider: "openai", Model: "gpt-4o-mini",
				Enabled: true, Status: "active",
				ConfigJSON: `{"api_base_url":"https://api.openai.com","api_key":"enc:corrupted"}`,
			},
		},
	}
	router := NewRouter()
	reg, skipped, err := NewModelCatalogBridge(router, reader, badCrypto, loggateway.NewNoop()).Sync(ctx)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if reg != 0 || skipped != 2 {
		t.Fatalf("expected undecryptable models skipped (0/2), got %d/%d", reg, skipped)
	}
}

func TestComputeCostMicroUSDFreeCacheReadNotDoubleCharged(t *testing.T) {
	m := UpstreamMember{
		Protocol: ProtoOpenAIChat,
		Pricing: MemberPricing{
			InputMicroUSD:  1_000_000, // $1 / 1M input
			OutputMicroUSD: 2_000_000, // $2 / 1M output
			CacheReadMicro: 0,         // free cache reads
		},
	}
	cost := computeCostMicroUSD(m, Usage{
		InputTokens:     1_000_000, // includes 600k cached
		CacheReadTokens: 600_000,
		OutputTokens:    0,
	})
	// Only 400k uncached input tokens should be billed = 400_000 micro-USD.
	if cost != 400_000 {
		t.Fatalf("cost=%d, want 400000 (cached tokens must not be billed at full input rate when CacheReadMicro==0)", cost)
	}
}
