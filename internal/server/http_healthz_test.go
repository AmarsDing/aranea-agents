package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	nethttp "net/http"
	"net/http/httptest"
	"testing"
	"time"

	"aranea-agents/pkg/loggateway"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	_ "modernc.org/sqlite"
)

type stubReadiness struct {
	ready  bool
	failed bool
	reason string
	pg     *sql.DB
}

func (s stubReadiness) IsReady() bool        { return s.ready }
func (s stubReadiness) IsFailed() bool       { return s.failed }
func (s stubReadiness) FailedReason() string { return s.reason }
func (s stubReadiness) Postgres() *sql.DB    { return s.pg }

func newHealthzTestServer(readiness ReadinessProbe, checker *HealthChecker) *kratoshttp.Server {
	srv := kratoshttp.NewServer()
	srv.Route("/").GET("/healthz", func(ctx kratoshttp.Context) error {
		return serveHealthz(ctx, readiness, checker)
	})
	return srv
}

func decodeHealthzResp(t *testing.T, rec *httptest.ResponseRecorder) healthzOKResponse {
	t.Helper()
	var resp healthzOKResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode healthz JSON: %v (body=%s)", err, rec.Body.String())
	}
	return resp
}

func TestHealthz_NilDBAndNoChecksReturns200OK(t *testing.T) {
	srv := newHealthzTestServer(stubReadiness{ready: true}, NewHealthChecker(time.Second))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, "/healthz", nil))

	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}
	resp := decodeHealthzResp(t, rec)
	if resp.Status != "ok" {
		t.Fatalf("status=%q, want ok", resp.Status)
	}
	if resp.Checks == nil {
		t.Fatal("expected non-nil checks map")
	}
}

func TestHealthz_ProbesPostgresPoolHealthyAndDegraded(t *testing.T) {
	db, err := sql.Open("sqlite", "file:healthz_probe_test?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	srv := newHealthzTestServer(stubReadiness{ready: true, pg: db}, NewHealthChecker(time.Second))

	// Healthy DB -> 200 ok with postgres check ok.
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, "/healthz", nil))
	if rec.Code != nethttp.StatusOK {
		t.Fatalf("healthy DB status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}
	resp := decodeHealthzResp(t, rec)
	if resp.Status != "ok" || resp.Checks["postgres"].Status != "ok" {
		t.Fatalf("unexpected healthy response: %+v", resp)
	}

	// Closed DB -> PingContext fails -> 503 degraded with postgres down.
	_ = db.Close()
	rec2 := httptest.NewRecorder()
	srv.ServeHTTP(rec2, httptest.NewRequest(nethttp.MethodGet, "/healthz", nil))
	if rec2.Code != nethttp.StatusServiceUnavailable {
		t.Fatalf("down DB status=%d body=%s, want 503", rec2.Code, rec2.Body.String())
	}
	resp2 := decodeHealthzResp(t, rec2)
	if resp2.Status != "degraded" || resp2.Checks["postgres"].Status != "down" || resp2.Checks["postgres"].Error == "" {
		t.Fatalf("unexpected degraded response: %+v", resp2)
	}
}

func TestHealthz_OptionalAndRequiredRegisteredChecksAndTimeout(t *testing.T) {
	t.Run("optional dependency failure stays 200 while reporting down", func(t *testing.T) {
		hc := NewHealthChecker(time.Second)
		hc.Register(HealthDependencyCheck{
			Name:     "postgres",
			Required: true,
			Probe:    func(context.Context) error { return nil },
		})
		hc.Register(HealthDependencyCheck{
			Name:     "redis",
			Required: false,
			Probe:    func(context.Context) error { return errors.New("redis unreachable") },
		})
		hc.Register(HealthDependencyCheck{
			Name:     "nats",
			Required: false,
			Probe:    func(context.Context) error { return nil },
		})

		srv := newHealthzTestServer(stubReadiness{ready: true}, hc)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, "/healthz", nil))

		if rec.Code != nethttp.StatusOK {
			t.Fatalf("status=%d body=%s, want 200", rec.Code, rec.Body.String())
		}
		resp := decodeHealthzResp(t, rec)
		if resp.Status != "ok" || resp.Checks["postgres"].Status != "ok" || resp.Checks["redis"].Status != "down" || resp.Checks["nats"].Status != "ok" {
			t.Fatalf("unexpected checks: %+v", resp)
		}
	})

	t.Run("hung required dependency times out cleanly to 503 degraded", func(t *testing.T) {
		hc := NewHealthChecker(60 * time.Millisecond)
		hc.Register(HealthDependencyCheck{
			Name:     "postgres",
			Required: true,
			Probe: func(ctx context.Context) error {
				<-ctx.Done()
				return ctx.Err()
			},
		})

		srv := newHealthzTestServer(stubReadiness{ready: true}, hc)
		start := time.Now()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, "/healthz", nil))
		elapsed := time.Since(start)

		if rec.Code != nethttp.StatusServiceUnavailable {
			t.Fatalf("status=%d body=%s, want 503", rec.Code, rec.Body.String())
		}
		if elapsed > time.Second {
			t.Fatalf("healthz timeout not bounded: elapsed=%v", elapsed)
		}
		resp := decodeHealthzResp(t, rec)
		if resp.Status != "degraded" || resp.Checks["postgres"].Status != "down" {
			t.Fatalf("unexpected timeout response: %+v", resp)
		}
	})
}

func TestHealthz_StartingAndFailedStatesBypassProbing(t *testing.T) {
	called := false
	hc := NewHealthChecker(time.Second)
	hc.Register(HealthDependencyCheck{
		Name:     "postgres",
		Required: true,
		Probe: func(context.Context) error {
			called = true
			return nil
		},
	})

	for _, tc := range []struct {
		name string
		r    stubReadiness
		want string
	}{
		{name: "starting", r: stubReadiness{ready: false}, want: "starting"},
		{name: "failed", r: stubReadiness{failed: true, reason: "migration err"}, want: "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newHealthzTestServer(tc.r, hc)
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, "/healthz", nil))
			if rec.Code != nethttp.StatusServiceUnavailable {
				t.Fatalf("status=%d, want 503", rec.Code)
			}
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body["status"] != tc.want {
				t.Fatalf("status=%v, want %q", body["status"], tc.want)
			}
		})
	}
	if called {
		t.Fatal("probes should not run before P1 startup completes")
	}
}

func TestHealthz_SanitizesErrorsAndFailsClosedOnPanickingProbe(t *testing.T) {
	t.Run("raw driver error is sanitized in public JSON", func(t *testing.T) {
		hc := NewHealthChecker(time.Second)
		hc.SetLogger(loggateway.NewNoop())
		hc.Register(HealthDependencyCheck{
			Name:     "postgres",
			Required: true,
			Probe: func(context.Context) error {
				return errors.New(`pq: password authentication failed for user "secret_admin" at 10.20.30.40:5436`)
			},
		})
		srv := newHealthzTestServer(stubReadiness{ready: true}, hc)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, "/healthz", nil))
		if rec.Code != nethttp.StatusServiceUnavailable {
			t.Fatalf("status=%d, want 503", rec.Code)
		}
		rawBody := rec.Body.String()
		if containsAnyStr(rawBody, "secret_admin", "10.20.30.40", "password authentication") {
			t.Fatalf("raw driver error leaked into public /healthz body: %s", rawBody)
		}
		resp := decodeHealthzResp(t, rec)
		if resp.Checks["postgres"].Status != "down" || resp.Checks["postgres"].Error != "dependency unavailable" {
			t.Fatalf("unexpected sanitized check result: %+v", resp.Checks["postgres"])
		}
	})

	t.Run("panicking required probe fails closed as 503 down", func(t *testing.T) {
		hc := NewHealthChecker(time.Second)
		hc.Register(HealthDependencyCheck{
			Name:     "postgres",
			Required: true,
			Probe: func(context.Context) error {
				panic("simulated driver panic")
			},
		})
		srv := newHealthzTestServer(stubReadiness{ready: true}, hc)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, "/healthz", nil))
		if rec.Code != nethttp.StatusServiceUnavailable {
			t.Fatalf("panicking required probe must return 503, got %d body=%s", rec.Code, rec.Body.String())
		}
		resp := decodeHealthzResp(t, rec)
		if resp.Status != "degraded" || resp.Checks["postgres"].Status != "down" {
			t.Fatalf("expected degraded/down for panicked probe, got %+v", resp)
		}
	})
}

func containsAnyStr(s string, subs ...string) bool {
	for _, sub := range subs {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
	}
	return false
}
