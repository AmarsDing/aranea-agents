package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	mcpconfig "aranea-agents/internal/mcp/config"
	"aranea-agents/internal/tools"
	"aranea-agents/pkg/loggateway"
)

func clearOAuth2CacheEntry(serverKey, tokenURL, clientID string) {
	oauth2CacheMu.Lock()
	delete(oauth2Cache, oauth2RefreshCacheKey(serverKey, tokenURL, clientID, "", ""))
	oauth2CacheMu.Unlock()
}

// 轮换场景：provider 返回新 refresh_token 时必须经 persister 回写持久层，
// 否则进程重启后旧（已撤销）refresh token 导致永久鉴权失败。
func TestResolveMCPAuthToken_RefreshRotationPersists(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		if got := r.Form.Get("refresh_token"); got != "old-refresh" {
			t.Errorf("refresh_token sent = %q, want old-refresh", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "at-new",
			"expires_in":    3600,
			"refresh_token": "rotated-refresh",
		})
	}))
	defer srv.Close()
	defer clearOAuth2CacheEntry("srv1", srv.URL, "cid")

	var gotKey, gotRefresh string
	SetMCPRefreshTokenPersister(func(_ context.Context, serverKey, refreshToken string) error {
		gotKey, gotRefresh = serverKey, refreshToken
		return nil
	})
	defer SetMCPRefreshTokenPersister(nil)

	token, err := ResolveMCPAuthToken(context.Background(), "srv1", mcpconfig.AuthConfig{
		Type:         "oauth2_refresh",
		TokenURL:     srv.URL,
		ClientID:     "cid",
		RefreshToken: "old-refresh",
	})
	if err != nil {
		t.Fatalf("ResolveMCPAuthToken: %v", err)
	}
	if token != "at-new" {
		t.Fatalf("access token = %q, want at-new", token)
	}
	if gotKey != "srv1" || gotRefresh != "rotated-refresh" {
		t.Fatalf("persister called with (%q, %q), want (srv1, rotated-refresh)", gotKey, gotRefresh)
	}
}

// 非轮换场景：provider 不返回新 refresh_token 时不得触发回写。
func TestResolveMCPAuthToken_RefreshNoRotationNoPersist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "at-plain",
			"expires_in":   3600,
		})
	}))
	defer srv.Close()
	defer clearOAuth2CacheEntry("srv1", srv.URL, "cid")

	called := false
	SetMCPRefreshTokenPersister(func(_ context.Context, _, _ string) error {
		called = true
		return nil
	})
	defer SetMCPRefreshTokenPersister(nil)

	if _, err := ResolveMCPAuthToken(context.Background(), "srv1", mcpconfig.AuthConfig{
		Type:         "oauth2_refresh",
		TokenURL:     srv.URL,
		ClientID:     "cid",
		RefreshToken: "old-refresh",
	}); err != nil {
		t.Fatalf("ResolveMCPAuthToken: %v", err)
	}
	if called {
		t.Fatal("persister must not be called when provider returns no new refresh_token")
	}
}

func TestOAuth2CacheKeyIsolationAndRedirectRefusal(t *testing.T) {
	kA := oauth2RefreshCacheKey("srv-tenant-a", "https://oauth.example.com/token", "shared-cid", "", "rt-a")
	kB := oauth2RefreshCacheKey("srv-tenant-b", "https://oauth.example.com/token", "shared-cid", "", "rt-b")
	if kA == kB {
		t.Fatalf("refresh cache keys must be isolated across servers sharing tokenURL+clientID: %s", kA)
	}
	kAdhoc1 := oauth2RefreshCacheKey("", "https://oauth.example.com/token", "", "", "rt-1")
	kAdhoc2 := oauth2RefreshCacheKey("", "https://oauth.example.com/token", "", "", "rt-2")
	if kAdhoc1 == kAdhoc2 {
		t.Fatalf("ad-hoc refresh cache keys must be isolated by refresh token: %s", kAdhoc1)
	}
	kCC1 := oauth2ClientCredsCacheKey("https://oauth.example.com/token", "cid", "read", "sec1")
	kCC2 := oauth2ClientCredsCacheKey("https://oauth.example.com/token", "cid", "admin", "sec1")
	if kCC1 == kCC2 {
		t.Fatalf("client_credentials cache keys must be isolated by scope: %s", kCC1)
	}
	if oauth2HTTPClient.CheckRedirect == nil {
		t.Fatal("oauth2HTTPClient must set CheckRedirect to block SSRF redirect bypasses")
	}
	if err := oauth2HTTPClient.CheckRedirect(&http.Request{}, nil); err != http.ErrUseLastResponse {
		t.Fatalf("oauth2HTTPClient.CheckRedirect = %v, want http.ErrUseLastResponse", err)
	}
}

func TestMCPToolServerConfig_DynamicPlatformOAuthRefreshesWithoutBreakingPool(t *testing.T) {
	var seq atomic.Int32
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := seq.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": fmt.Sprintf("dyn-tok-%d", n),
			"expires_in":   1, // within 30s early-refresh window so next call refreshes
		})
	}))
	defer idp.Close()

	rawCfg, _ := json.Marshal(map[string]any{
		"transport": "streamable",
		"url":       "https://mcp.example.com/v1",
		"headers":   map[string]string{"X-Custom": "static-val"},
		"auth": map[string]any{
			"type":          "oauth2_client_credentials",
			"token_url":     idp.URL,
			"client_id":     "cid-dyn",
			"client_secret": "sec-dyn",
		},
	})
	cfg, ok := mcpToolServerConfig(context.Background(), TRPCBuilderDeps{}, biz.EffectiveMCPServer{
		ServerKey:  "srv-dyn",
		ConfigJSON: string(rawCfg),
	}, false, loggateway.NewNoop())
	if !ok {
		t.Fatal("mcpToolServerConfig returned ok=false")
	}
	if seq.Load() != 0 {
		t.Fatalf("build-time config assembly must not eagerly hit OAuth IdP, got %d calls", seq.Load())
	}
	if cfg.Headers["Authorization"] != "" {
		t.Fatalf("dynamic OAuth token must not be frozen in static Headers, got %q", cfg.Headers["Authorization"])
	}
	if cfg.Headers["X-Custom"] != "static-val" {
		t.Fatalf("static custom header lost: %+v", cfg.Headers)
	}
	if !tools.MCPServerConfigShareable(cfg) {
		t.Fatal("platform OAuth config must remain poolable/shareable across sessions")
	}
	if cfg.PlatformHeaderInjector == nil || cfg.PlatformAuthFingerprint == "" {
		t.Fatal("expected PlatformHeaderInjector and PlatformAuthFingerprint to be populated")
	}

	h1, err := cfg.PlatformHeaderInjector(context.Background())
	if err != nil || h1["Authorization"] != "Bearer dyn-tok-1" {
		t.Fatalf("call 1 headers = %+v, err = %v", h1, err)
	}
	// Simulate expiry past early-refresh window -> next call fetches dyn-tok-2.
	oauth2CacheMu.Lock()
	for _, entry := range oauth2Cache {
		entry.ExpiresAt = time.Now().Add(-time.Minute)
	}
	oauth2CacheMu.Unlock()

	h2, err := cfg.PlatformHeaderInjector(context.Background())
	if err != nil || h2["Authorization"] != "Bearer dyn-tok-2" {
		t.Fatalf("call 2 headers = %+v, err = %v", h2, err)
	}
}
