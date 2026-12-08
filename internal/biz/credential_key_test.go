package biz

import (
	"context"
	"encoding/hex"
	"os"
	"strings"
	"sync"
	"testing"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
)

func TestParseCredentialKeyMaterial_InvalidEnv(t *testing.T) {
	_, err := parseCredentialKeyMaterial("not-a-valid-key")
	if err == nil {
		t.Fatal("expected error for invalid key material")
	}
}

func TestResolveCredentialAESKey_InvalidEnv(t *testing.T) {
	_ = os.Setenv(envCredentialKey, "short")
	defer os.Unsetenv(envCredentialKey)

	_, err := ResolveCredentialAESKey(context.Background(), nil)
	if err == nil {
		t.Fatal("expected error when env key is invalid")
	}
}

func TestParseProviderConfigJSON_Invalid(t *testing.T) {
	_, err := parseProviderConfigJSON(`{not-json`)
	if err == nil {
		t.Fatal("expected error for invalid config_json")
	}
}

func TestProcessConfigJSONForStorage_InvalidJSON(t *testing.T) {
	c := NewCredentialCrypto(nil, loggateway.NewNoop())
	_, err := c.ProcessConfigJSONForStorage(context.Background(), `{invalid`)
	if err == nil {
		t.Fatal("expected error for invalid config_json")
	}
}

func TestMergeConfigJSONForUpdate_InvalidPatch(t *testing.T) {
	_, err := mergeConfigJSONForUpdate(`{"api_key_enc":"x"}`, `{bad`)
	if err == nil {
		t.Fatal("expected error for invalid patch config_json")
	}
}

func TestProcessConfigJSONForStorage_RejectsPlaintextWithoutKey(t *testing.T) {
	_ = os.Unsetenv(envCredentialKey)
	c := NewCredentialCrypto(nil, loggateway.NewNoop())

	_, err := c.ProcessConfigJSONForStorage(context.Background(), `{"api_key":"sk-test","provider_type":"openai"}`)
	if err == nil {
		t.Fatal("expected error when storing plaintext without encryption key")
	}
}

func TestProcessConfigJSONForStorage_AllowsMetadataWithoutKey(t *testing.T) {
	_ = os.Unsetenv(envCredentialKey)
	c := NewCredentialCrypto(nil, loggateway.NewNoop())

	out, err := c.ProcessConfigJSONForStorage(context.Background(), `{"provider_type":"openai","api_base_url":"https://api.example.com"}`)
	if err != nil {
		t.Fatal(err)
	}
	if out == "" {
		t.Fatal("expected metadata-only config to pass through")
	}
}

func TestProcessConfigJSONForStorage_EncryptsWithEnvKey(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	_ = os.Setenv(envCredentialKey, hex.EncodeToString(key))
	defer os.Unsetenv(envCredentialKey)
	c := NewCredentialCrypto(nil, loggateway.NewNoop())

	out, err := c.ProcessConfigJSONForStorage(context.Background(), `{"api_key":"sk-test","provider_type":"openai"}`)
	if err != nil {
		t.Fatal(err)
	}
	if out == "" || strings.Contains(out, `"api_key":"sk-test"`) {
		t.Fatalf("expected encrypted config, got %s", out)
	}
}

func TestCredentialCrypto_IsAvailable(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("DEPLOY_ENV", "")
	t.Setenv(envCredentialKey, "")

	c := NewCredentialCrypto(nil, loggateway.NewNoop())
	if c.IsAvailable() {
		t.Fatal("expected IsAvailable=false with no resolver and no env")
	}

	resolver := CredentialKeyResolver(func(ctx context.Context) ([]byte, error) { return nil, nil })
	c2 := NewCredentialCrypto(resolver, loggateway.NewNoop())
	if c2.IsAvailable() {
		t.Fatal("expected IsAvailable=false when DEPLOY_ENV is unset and env key is empty (fail-closed)")
	}

	t.Setenv("DEPLOY_ENV", "staging")
	if c2.IsAvailable() {
		t.Fatal("expected IsAvailable=false in staging without env key (fail-closed)")
	}

	t.Setenv("DEPLOY_ENV", "dev")
	if !c2.IsAvailable() {
		t.Fatal("expected IsAvailable=true in dev with resolver")
	}

	t.Setenv("DEPLOY_ENV", "production")
	t.Setenv(envCredentialKey, strings.Repeat("00", 32))
	if !c2.IsAvailable() {
		t.Fatal("expected IsAvailable=true in production when ARANEA_CREDENTIAL_KEY is set")
	}
}

// TestCredentialCrypto_RequireKeyForSecret G-38 ⑤ 铁律链钉（W5）：无 key
// 拒写硬错（不静默明文降级）、非法长度拒、32B 通过、resolver 故障透传。
func TestCredentialCrypto_RequireKeyForSecret(t *testing.T) {
	_ = os.Unsetenv(envCredentialKey)
	// 无 resolver 无 env → 硬错
	c := NewCredentialCrypto(nil, loggateway.NewNoop())
	if err := c.RequireKeyForSecret(context.Background()); err == nil {
		t.Fatal("no key must hard-fail")
	}
	// env 非法长度 → 硬错
	_ = os.Setenv(envCredentialKey, "deadbeef")
	if err := c.RequireKeyForSecret(context.Background()); err == nil {
		t.Fatal("non-32-byte key must hard-fail")
	}
	// resolver 返回错误 → 透传硬错
	badResolver := CredentialKeyResolver(func(ctx context.Context) ([]byte, error) {
		return nil, apierror.Internal("CREDENTIAL_KEY", "resolver down")
	})
	c2 := NewCredentialCrypto(badResolver, loggateway.NewNoop())
	if err := c2.RequireKeyForSecret(context.Background()); err == nil {
		t.Fatal("resolver error must hard-fail")
	}
	// 32B 合法 key → 通过
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	_ = os.Setenv(envCredentialKey, hex.EncodeToString(key))
	defer os.Unsetenv(envCredentialKey)
	if err := c.RequireKeyForSecret(context.Background()); err != nil {
		t.Fatalf("valid 32-byte key must pass: %v", err)
	}
}

type spyCredentialKeyRepo struct {
	key   string
	calls int
}

func (s *spyCredentialKeyRepo) EnsureCredentialEncryptionKey(context.Context) (string, error) {
	s.calls++
	return s.key, nil
}

type credKeyWarnLogger struct {
	mu    sync.Mutex
	warns []string
}

func (l *credKeyWarnLogger) Debug(string, ...loggateway.Field) {}
func (l *credKeyWarnLogger) Info(string, ...loggateway.Field)  {}
func (l *credKeyWarnLogger) Error(string, ...loggateway.Field) {}
func (l *credKeyWarnLogger) Warn(msg string, _ ...loggateway.Field) {
	l.mu.Lock()
	l.warns = append(l.warns, msg)
	l.mu.Unlock()
}
func (l *credKeyWarnLogger) With(...loggateway.Field) loggateway.Logger { return l }

func TestResolveCredentialAESKey_ProdFailsClosedWithoutEnvKey(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	hexKey := hex.EncodeToString(key)

	for _, deployEnv := range []string{"", "staging", "prod", "production", " Production "} {
		t.Run("deploy_env="+strings.TrimSpace(deployEnv), func(t *testing.T) {
			t.Setenv("CI", "")
			t.Setenv("DEPLOY_ENV", deployEnv)
			t.Setenv(envCredentialKey, "")
			repo := &spyCredentialKeyRepo{key: hexKey}

			_, err := ResolveCredentialAESKey(context.Background(), repo)
			if err == nil {
				t.Fatalf("DEPLOY_ENV=%q with unset %s must fail closed", deployEnv, envCredentialKey)
			}
			ae, ok := apierror.From(err)
			if !ok || ae.Code != apierror.CodeFailedPrecondition {
				t.Fatalf("expected FAILED_PRECONDITION apierror, got %v", err)
			}
			if repo.calls != 0 {
				t.Fatalf("DB fallback must never be called outside dev/test, got %d calls", repo.calls)
			}
		})
	}

	t.Run("prod succeeds when env key is set", func(t *testing.T) {
		t.Setenv("CI", "")
		t.Setenv("DEPLOY_ENV", "production")
		t.Setenv(envCredentialKey, hexKey)
		repo := &spyCredentialKeyRepo{key: hexKey}

		got, err := ResolveCredentialAESKey(context.Background(), repo)
		if err != nil {
			t.Fatalf("expected env key to succeed in prod: %v", err)
		}
		if len(got) != 32 {
			t.Fatalf("key len = %d, want 32", len(got))
		}
		if repo.calls != 0 {
			t.Fatalf("DB repo must not be queried when env key is set, got %d calls", repo.calls)
		}
	})
}

func TestCredentialCrypto_DevAllowsDBFallbackWithWarning(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 7)
	}
	hexKey := hex.EncodeToString(key)

	t.Setenv("DEPLOY_ENV", "dev")
	t.Setenv(envCredentialKey, "")

	repo := &spyCredentialKeyRepo{key: hexKey}
	lg := &credKeyWarnLogger{}
	cc := NewCredentialCrypto(func(ctx context.Context) ([]byte, error) {
		return ResolveCredentialAESKey(ctx, repo)
	}, lg)

	if err := cc.RequireKeyForSecret(context.Background()); err != nil {
		t.Fatalf("dev DB fallback should succeed: %v", err)
	}
	if err := cc.RequireKeyForSecret(context.Background()); err != nil {
		t.Fatalf("second call should succeed: %v", err)
	}
	if repo.calls != 2 {
		t.Fatalf("repo calls = %d, want 2", repo.calls)
	}
	lg.mu.Lock()
	warnCount := len(lg.warns)
	lg.mu.Unlock()
	if warnCount != 1 {
		t.Fatalf("expected 1 once-only warning log for DB fallback, got %d (%v)", warnCount, lg.warns)
	}
}
