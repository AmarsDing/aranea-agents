package ceoboard

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"aranea-agents/internal/biz/ceoboard/store"
	"aranea-agents/internal/biz/ceoboard/store/storetest"
	"aranea-agents/internal/conf"
	loggateway "aranea-agents/pkg/loggateway"
)

// captureLogger 捕获 Warn 消息(告警路径单测用)。
type captureLogger struct {
	mu    sync.Mutex
	warns []string
}

func (l *captureLogger) Debug(string, ...loggateway.Field) {}
func (l *captureLogger) Info(string, ...loggateway.Field)  {}
func (l *captureLogger) Error(string, ...loggateway.Field) {}
func (l *captureLogger) Warn(msg string, _ ...loggateway.Field) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.warns = append(l.warns, msg)
}
func (l *captureLogger) With(...loggateway.Field) loggateway.Logger { return l }

// newRuntimeArgs 给出最小可装配参数:空注册表目录 + 临时 spool/归档目录
// (NewRuntime 不启动周期循环,装配即返回)。
func newRuntimeArgs(t *testing.T, webhookKey string) (*conf.Ceoboard, *store.Store) {
	t.Helper()
	root := t.TempDir()
	regDir := filepath.Join(root, "workflows")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bc := &conf.Ceoboard{
		RegistryDir: regDir,
		SpoolDir:    filepath.Join(root, "spool"),
		ArchiveDir:  filepath.Join(root, "archive"),
		WebhookKey:  webhookKey,
	}
	client, _ := storetest.Open(t)
	return bc, store.New(client, nil)
}

// 评审 2026-11-09 M1(B2):webhook_key 为空必须在装配期打持久 Warn
// (no-auth 入口唯一闸门失效的可见性)。
func TestNewRuntimeWarnsOnEmptyWebhookKey(t *testing.T) {
	bc, st := newRuntimeArgs(t, "")
	lg := &captureLogger{}
	rt, err := NewRuntime(bc, st, lg)
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Stop()

	found := false
	for _, w := range lg.warns {
		if strings.Contains(w, "webhook_key") {
			found = true
		}
	}
	if !found {
		t.Fatalf("空 webhook_key 应打 Warn,得到 warns=%v", lg.warns)
	}
}

func TestNewRuntimeEmptyWebhookKeyFailsClosedOutsideDevBypass(t *testing.T) {
	t.Setenv("KRATOS_HTTP_AUTH_DISABLED", "")
	t.Setenv("DEPLOY_ENV", "production")

	bc, st := newRuntimeArgs(t, "")
	lg := &captureLogger{}
	rt, err := NewRuntime(bc, st, lg)
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Stop()

	req := httptest.NewRequest(http.MethodPost, "/v1/ceoboard/webhooks/aranea", strings.NewReader(`{"event":"ping"}`))
	rec := httptest.NewRecorder()
	rt.Receiver.Handler("aranea").ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("空 webhook_key 且非 dev-bypass 应 fail-closed 返回 403,实际 %d body=%s", rec.Code, rec.Body.String())
	}
	if n, err := st.TotalEvents(req.Context()); err != nil || n != 0 {
		t.Fatalf("被拒请求不得入库: n=%d err=%v", n, err)
	}
}

func TestNewRuntimeEmptyWebhookKeyAllowsInDevBypassMode(t *testing.T) {
	t.Setenv("KRATOS_HTTP_AUTH_DISABLED", "1")
	t.Setenv("DEPLOY_ENV", "dev")

	bc, st := newRuntimeArgs(t, "")
	lg := &captureLogger{}
	rt, err := NewRuntime(bc, st, lg)
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Stop()

	req := httptest.NewRequest(http.MethodPost, "/v1/ceoboard/webhooks/aranea", strings.NewReader(`{"event_id":"dev-1","event":"ping"}`))
	rec := httptest.NewRecorder()
	rt.Receiver.Handler("aranea").ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("dev-bypass 模式下空 webhook_key 应放行 202,实际 %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestNewRuntimeConfiguredWebhookKeyEnforcesAuth(t *testing.T) {
	t.Setenv("KRATOS_HTTP_AUTH_DISABLED", "")
	t.Setenv("DEPLOY_ENV", "production")

	bc, st := newRuntimeArgs(t, "top-secret-key")
	rt, err := NewRuntime(bc, st, &captureLogger{})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Stop()

	badReq := httptest.NewRequest(http.MethodPost, "/v1/ceoboard/webhooks/aranea", strings.NewReader(`{"event":"ping"}`))
	badReq.Header.Set("X-CEO-Key", "wrong")
	badRec := httptest.NewRecorder()
	rt.Receiver.Handler("aranea").ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("错误密钥应返回 401,实际 %d", badRec.Code)
	}

	okReq := httptest.NewRequest(http.MethodPost, "/v1/ceoboard/webhooks/aranea", strings.NewReader(`{"event_id":"ok-1","event":"ping"}`))
	okReq.Header.Set("X-CEO-Key", "top-secret-key")
	okRec := httptest.NewRecorder()
	rt.Receiver.Handler("aranea").ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusAccepted {
		t.Fatalf("正确密钥应返回 202,实际 %d body=%s", okRec.Code, okRec.Body.String())
	}
}

func TestNewRuntimeNoWarnWhenWebhookKeySet(t *testing.T) {
	bc, st := newRuntimeArgs(t, "secret")
	lg := &captureLogger{}
	rt, err := NewRuntime(bc, st, lg)
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Stop()

	for _, w := range lg.warns {
		if strings.Contains(w, "webhook") {
			t.Fatalf("已配置 webhook_key 不应打 webhook 告警,得到 %q", w)
		}
	}
}
