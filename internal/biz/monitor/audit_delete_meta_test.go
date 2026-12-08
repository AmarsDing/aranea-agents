package monitor_test

import (
	"context"
	"testing"

	"aranea-agents/internal/biz/monitor"
	"aranea-agents/pkg/auth"

	"github.com/go-kratos/kratos/v2/transport"
)

// DeleteAuditLogs must populate Actor, IP, UserAgent, RequestID from ctx on the self-audit entry.
func TestDeleteAuditLogs_PopulatesSelfAuditContextMeta(t *testing.T) {
	var recorded monitor.AuditLog
	repo := &mockRepo{
		deleteAuditLogsFn: func(context.Context) (int, error) { return 7, nil },
		insertAuditLogFn: func(_ context.Context, entry monitor.AuditLog) error {
			recorded = entry
			return nil
		},
	}
	uc := monitor.NewUsecase(repo, repo, repo, repo, repo, nil)

	ctx := auth.NewContext(context.Background(), &auth.Auth{UserID: 42, Access: "admin"})
	ctx = transport.NewServerContext(ctx, &testHeaderTransporter{
		headers: map[string]string{
			"X-Forwarded-For": "203.0.113.10, 10.0.0.1",
			"User-Agent":      "aranea-test/1.0",
			"X-Request-Id":    "req-xyz-123",
		},
	})

	deleted, err := uc.DeleteAuditLogs(ctx)
	if err != nil {
		t.Fatalf("DeleteAuditLogs error: %v", err)
	}
	if deleted != 7 {
		t.Fatalf("deleted = %d, want 7", deleted)
	}
	if recorded.Actor != "42" {
		t.Errorf("Actor = %q, want %q", recorded.Actor, "42")
	}
	if recorded.IP != "203.0.113.10" {
		t.Errorf("IP = %q, want %q", recorded.IP, "203.0.113.10")
	}
	if recorded.UserAgent != "aranea-test/1.0" {
		t.Errorf("UserAgent = %q, want %q", recorded.UserAgent, "aranea-test/1.0")
	}
	if recorded.RequestID != "req-xyz-123" {
		t.Errorf("RequestID = %q, want %q", recorded.RequestID, "req-xyz-123")
	}
}

type testHeaderTransporter struct {
	headers map[string]string
}

func (t *testHeaderTransporter) Kind() transport.Kind            { return transport.KindHTTP }
func (t *testHeaderTransporter) Endpoint() string                { return "" }
func (t *testHeaderTransporter) Operation() string               { return "" }
func (t *testHeaderTransporter) RequestHeader() transport.Header { return testMapHeader(t.headers) }
func (t *testHeaderTransporter) ReplyHeader() transport.Header   { return testMapHeader{} }

type testMapHeader map[string]string

func (h testMapHeader) Get(key string) string      { return h[key] }
func (h testMapHeader) Set(key, value string)      { h[key] = value }
func (h testMapHeader) Add(key, value string)      { h[key] = value }
func (h testMapHeader) Keys() []string             { return nil }
func (h testMapHeader) Values(key string) []string { return []string{h[key]} }
