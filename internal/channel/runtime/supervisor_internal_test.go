package runtime

import (
	"testing"
	"time"
)

// Backoff must only reset after a provably stable run; fast-fail loops (bad
// credentials, instant dial errors) must keep exponential growth (CH-R1).
func TestShouldResetRunBackoff(t *testing.T) {
	cases := []struct {
		name   string
		runDur time.Duration
		want   bool
	}{
		{"instant failure keeps backoff", 10 * time.Millisecond, false},
		{"short run keeps backoff", 30 * time.Second, false},
		{"stable run resets", runtimeStableRunThreshold, true},
		{"long run resets", 10 * time.Minute, true},
	}
	for _, tc := range cases {
		if got := shouldResetRunBackoff(tc.runDur); got != tc.want {
			t.Errorf("%s: shouldResetRunBackoff(%v) = %v, want %v", tc.name, tc.runDur, got, tc.want)
		}
	}
}

func TestManagerRemoveIfFingerprint_PreservesReplacement(t *testing.T) {
	m := &Manager{
		running: map[string]runningInstance{
			"ch-1": {fingerprint: "fp-new"},
		},
	}
	m.removeIfFingerprint("ch-1", "fp-old")
	if _, ok := m.running["ch-1"]; !ok {
		t.Fatal("stale fingerprint exit must not remove replacement connector")
	}
	m.removeIfFingerprint("ch-1", "fp-new")
	if _, ok := m.running["ch-1"]; ok {
		t.Fatal("matching fingerprint exit should remove connector")
	}
}
