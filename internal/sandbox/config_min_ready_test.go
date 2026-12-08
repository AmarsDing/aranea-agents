package sandbox

import (
	"context"
	"testing"

	"aranea-agents/internal/conf"
)

// min_ready < 0 turns the warm pool off: it survives both normalize passes
// (ConfigFromProto, then NewManager), replenish creates nothing, and an
// acquire still cold-creates. 0 stays "unset" and keeps the default of 2.
func TestNegativeMinReadyMeansNoWarmPool(t *testing.T) {
	cfg := ConfigFromProto(&conf.Sandbox{Enabled: true, Pool: &conf.Sandbox_Pool{MinReady: -1}})
	if got := cfg.normalize().Pool.MinReady; got >= 0 {
		t.Fatalf("negative min_ready must survive normalization, got %d", got)
	}
	if got := ConfigFromProto(&conf.Sandbox{Enabled: true, Pool: &conf.Sandbox_Pool{}}).Pool.MinReady; got != 2 {
		t.Fatalf("unset min_ready must default to 2, got %d", got)
	}

	eng := newFakeEngine()
	m := newTestManager(t, eng, func(c *Config) { c.Pool.MinReady = -1 })
	m.replenish(context.Background())
	if len(eng.created) != 0 || m.registry.countReady(DefaultProfileName) != 0 {
		t.Fatalf("no warm instances expected, created=%d", len(eng.created))
	}
	lease, err := m.Acquire(context.Background(), AcquireReq{AgentKey: "a1"})
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if len(eng.created) != 1 {
		t.Fatalf("acquire must cold-create one instance, created=%d", len(eng.created))
	}
	_ = lease.Release(context.Background())
}
