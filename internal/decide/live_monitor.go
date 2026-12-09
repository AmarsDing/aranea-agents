package decide

import (
	"os"
	"strings"
	"sync"
)

// Live gate monitoring (plan G1): a gate that has taken decisions over keeps
// watching its own health over a rolling window and switches itself off when
// the model drifts. Recovery is manual (a process restart), so a tripped gate
// never flaps back on by itself.
const (
	liveMonitorWindow      = 200
	liveMonitorMinEvents   = 50
	liveMonitorMaxFlipRate = 0.20
	liveMonitorMaxFailRate = 0.20
)

// EnvJEVRecallGateMode selects which direction the live recall gate may
// decide: "add_only" (default) lets the model only add recall to turns the
// rule would skip; "both" also lets it skip recall.
const EnvJEVRecallGateMode = "ARANEA_JEV_RECALL_GATE_MODE"

// RecallGateModeAddOnly / RecallGateModeBoth are the accepted mode values.
const (
	RecallGateModeAddOnly = "add_only"
	RecallGateModeBoth    = "both"
)

// RecallGateModeFromEnv returns the configured mode; anything but "both" is
// add_only, the direction that cannot lose information.
func RecallGateModeFromEnv() string {
	if strings.EqualFold(strings.TrimSpace(os.Getenv(EnvJEVRecallGateMode)), RecallGateModeBoth) {
		return RecallGateModeBoth
	}
	return RecallGateModeAddOnly
}

// LiveMonitor keeps the last liveMonitorWindow outcomes of a live gate's
// model consultations: whether the two option orders disagreed, and whether
// the call failed (error or timeout). When either rate exceeds its limit over
// at least liveMonitorMinEvents consultations the monitor trips.
type LiveMonitor struct {
	mu      sync.Mutex
	events  []liveEvent
	next    int
	full    bool
	tripped bool
	reason  string
}

type liveEvent struct {
	flip, fail bool
}

// Record adds one consultation and reports whether this call tripped the
// monitor (true exactly once).
func (m *LiveMonitor) Record(flip, fail bool) (trippedNow bool, reason string) {
	if m == nil {
		return false, ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tripped {
		return false, m.reason
	}
	if m.events == nil {
		m.events = make([]liveEvent, liveMonitorWindow)
	}
	m.events[m.next] = liveEvent{flip: flip, fail: fail}
	m.next = (m.next + 1) % liveMonitorWindow
	if m.next == 0 {
		m.full = true
	}
	n := m.next
	if m.full {
		n = liveMonitorWindow
	}
	if n < liveMonitorMinEvents {
		return false, ""
	}
	flips, fails, answered := 0, 0, 0
	for i := 0; i < n; i++ {
		e := m.events[i]
		if e.fail {
			fails++
			continue
		}
		answered++
		if e.flip {
			flips++
		}
	}
	switch {
	case float64(fails)/float64(n) > liveMonitorMaxFailRate:
		m.tripped, m.reason = true, "failure_rate"
	case answered > 0 && float64(flips)/float64(answered) > liveMonitorMaxFlipRate:
		m.tripped, m.reason = true, "shuffle_disagreement_rate"
	}
	return m.tripped, m.reason
}

// Tripped reports whether the monitor has switched the gate off.
func (m *LiveMonitor) Tripped() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tripped
}
