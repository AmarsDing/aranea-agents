package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	nethttp "net/http"
	"sync"
	"time"

	"aranea-agents/internal/service"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
)

const healthzProbeTimeout = 2 * time.Second

// HealthCheckFunc probes a single runtime dependency within ctx's deadline.
type HealthCheckFunc func(ctx context.Context) error

// HealthCheckResult reports the status and latency of one dependency probe in /healthz.
type HealthCheckResult struct {
	Status    string `json:"status"` // "ok" | "down"
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// HealthDependencyCheck configures a named runtime dependency probe for /healthz.
type HealthDependencyCheck struct {
	Name     string
	Required bool
	Probe    HealthCheckFunc
}

// postgresHealthProvider is optionally satisfied by ReadinessProbe implementations
// (such as *data.Data) so /healthz automatically probes Postgres without altering
// NewHTTPServer's Wire constructor signature.
type postgresHealthProvider interface {
	Postgres() *sql.DB
}

// HealthChecker stores named runtime dependency probes evaluated by /healthz.
type HealthChecker struct {
	mu      sync.RWMutex
	checks  map[string]HealthDependencyCheck
	timeout time.Duration
	lg      loggateway.Logger
}

// NewHealthChecker constructs a HealthChecker with the given per-probe timeout.
func NewHealthChecker(timeout time.Duration) *HealthChecker {
	if timeout <= 0 {
		timeout = healthzProbeTimeout
	}
	return &HealthChecker{
		checks:  make(map[string]HealthDependencyCheck),
		timeout: timeout,
		lg:      loggateway.NewNoop(),
	}
}

// SetLogger configures the structured logger used to record detailed dependency probe errors server-side.
func (hc *HealthChecker) SetLogger(lg loggateway.Logger) {
	if hc == nil {
		return
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	hc.mu.Lock()
	hc.lg = lg.With(loggateway.Domain("healthz"))
	hc.mu.Unlock()
}

var defaultHealthChecker = NewHealthChecker(healthzProbeTimeout)

// RegisterHealthCheck registers (or replaces) a named dependency probe on the
// process-default /healthz checker (e.g., Redis or NATS from composition root).
func RegisterHealthCheck(name string, required bool, probe HealthCheckFunc) {
	defaultHealthChecker.Register(HealthDependencyCheck{
		Name:     name,
		Required: required,
		Probe:    probe,
	})
}

// UnregisterHealthCheck removes a named dependency probe from the process-default checker.
func UnregisterHealthCheck(name string) {
	defaultHealthChecker.Unregister(name)
}

// Register adds or updates a dependency check on this HealthChecker.
func (hc *HealthChecker) Register(check HealthDependencyCheck) {
	if hc == nil || check.Name == "" || check.Probe == nil {
		return
	}
	hc.mu.Lock()
	hc.checks[check.Name] = check
	hc.mu.Unlock()
}

// Unregister removes a dependency check by name.
func (hc *HealthChecker) Unregister(name string) {
	if hc == nil || name == "" {
		return
	}
	hc.mu.Lock()
	delete(hc.checks, name)
	hc.mu.Unlock()
}

// Evaluate runs all applicable dependency probes (auto-detected Postgres from
// readiness plus any registered checks such as Redis/NATS) within a bounded
// timeout. Returns degraded=true when any Required dependency fails.
func (hc *HealthChecker) Evaluate(ctx context.Context, readiness ReadinessProbe) (bool, map[string]HealthCheckResult) {
	timeout := healthzProbeTimeout
	var pending []HealthDependencyCheck
	hasPG := false

	var lg loggateway.Logger
	if hc != nil {
		if hc.timeout > 0 {
			timeout = hc.timeout
		}
		hc.mu.RLock()
		lg = hc.lg
		for _, c := range hc.checks {
			if c.Name == "postgres" {
				hasPG = true
			}
			pending = append(pending, c)
		}
		hc.mu.RUnlock()
	}

	if !hasPG && readiness != nil {
		if prov, ok := readiness.(postgresHealthProvider); ok {
			if pg := prov.Postgres(); pg != nil {
				pending = append(pending, HealthDependencyCheck{
					Name:     "postgres",
					Required: true,
					Probe:    pg.PingContext,
				})
			}
		}
	}

	results := make(map[string]HealthCheckResult, len(pending))
	if len(pending) == 0 {
		return false, results
	}

	// Pre-mark every probe as failed before launching goroutines so a recovered
	// panic inside safego.Go can never silently leave a required probe healthy.
	for _, check := range pending {
		results[check.Name] = HealthCheckResult{
			Status: "down",
			Error:  "probe failed",
		}
	}

	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)
	for _, check := range pending {
		check := check
		wg.Add(1)
		safego.Go(ctx, "healthz.probe."+check.Name, func() {
			defer wg.Done()
			probeCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()

			start := time.Now()
			err := check.Probe(probeCtx)
			latencyMs := time.Since(start).Milliseconds()
			res := HealthCheckResult{
				Status:    "ok",
				LatencyMs: latencyMs,
			}
			if err != nil {
				res.Status = "down"
				res.Error = sanitizeHealthzProbeError(err)
				if lg != nil {
					lg.Warn("healthz dependency probe failed",
						loggateway.StepID("healthz.probe_failed"),
						loggateway.Str("dependency", check.Name),
						loggateway.Bool("required", check.Required),
						loggateway.Int64("latency_ms", latencyMs),
						loggateway.Err(err))
				}
			}

			mu.Lock()
			results[check.Name] = res
			mu.Unlock()
		})
	}
	wg.Wait()

	degraded := false
	for _, check := range pending {
		if check.Required && results[check.Name].Status != "ok" {
			degraded = true
			break
		}
	}
	return degraded, results
}

func sanitizeHealthzProbeError(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "probe timed out"
	case errors.Is(err, context.Canceled):
		return "probe canceled"
	default:
		return "dependency unavailable"
	}
}

// healthzOKResponse 在既有 auth.HealthAuthInfo 之上追加 P0-6 协调模式与实时依赖探活结果
// （只新增字段，不改动既有键值，保持监控/启动器解析兼容）。
type healthzOKResponse struct {
	auth.HealthAuth
	CoordinationMode string                       `json:"coordination_mode"`
	DeclaredReplicas int                          `json:"declared_replicas"`
	Checks           map[string]HealthCheckResult `json:"checks"`
}

func serveHealthz(ctx kratoshttp.Context, readiness ReadinessProbe, checker *HealthChecker) error {
	w := ctx.Response()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	rs := service.CurrentReplicaSafety()
	if readiness != nil && readiness.IsFailed() {
		w.WriteHeader(nethttp.StatusServiceUnavailable)
		return json.NewEncoder(w).Encode(map[string]any{
			"status":            "failed",
			"reason":            readiness.FailedReason(),
			"auth_mode":         auth.HealthAuthInfo().AuthMode,
			"coordination_mode": rs.Mode,
			"declared_replicas": rs.DeclaredReplicas,
		})
	}
	if readiness != nil && !readiness.IsReady() {
		w.WriteHeader(nethttp.StatusServiceUnavailable)
		return json.NewEncoder(w).Encode(map[string]any{
			"status":            "starting",
			"auth_mode":         auth.HealthAuthInfo().AuthMode,
			"coordination_mode": rs.Mode,
			"declared_replicas": rs.DeclaredReplicas,
		})
	}

	reqCtx := context.Background()
	if req := ctx.Request(); req != nil {
		reqCtx = req.Context()
	}
	degraded, checks := checker.Evaluate(reqCtx, readiness)
	ha := auth.HealthAuthInfo()
	statusCode := nethttp.StatusOK
	if degraded {
		ha.Status = "degraded"
		statusCode = nethttp.StatusServiceUnavailable
	}
	w.WriteHeader(statusCode)
	return json.NewEncoder(w).Encode(healthzOKResponse{
		HealthAuth:       ha,
		CoordinationMode: rs.Mode,
		DeclaredReplicas: rs.DeclaredReplicas,
		Checks:           checks,
	})
}
