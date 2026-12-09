package service

import (
	"testing"
	"time"
)

func TestClassifyIntentPass(t *testing.T) {
	cases := []struct {
		outcome string
		done    bool
		ran     time.Duration
		want    intentPassResult
	}{
		{"completed", false, time.Second, intentPassSucceeded},
		{"cached", false, 0, intentPassSucceeded},
		{"completed", false, 12 * time.Second, intentPassFused},            // voice path: too slow for a turn
		{"skipped_llm", true, 2490 * time.Millisecond, intentPassFused},    // cut off by the fuse
		{"skipped_llm", true, 300 * time.Millisecond, intentPassNeutral},   // turn failed early, cancel
		{"skipped_llm", false, 2490 * time.Millisecond, intentPassNeutral}, // provider error, not the fuse
		{"skipped_parse", true, 2490 * time.Millisecond, intentPassNeutral},
		{"skipped_disabled", false, 0, intentPassNeutral},
	}
	for _, c := range cases {
		if got := classifyIntentPass(c.outcome, c.done, c.ran); got != c.want {
			t.Fatalf("classify(%q, done=%v, %s) = %v, want %v", c.outcome, c.done, c.ran, got, c.want)
		}
	}
}

func TestIntentPassBreaker_OpensProbesBacksOffAndCloses(t *testing.T) {
	t.Setenv(envIntentPassBreaker, "")
	now := time.Unix(0, 0)
	b := newIntentPassBreaker(3, 2*time.Minute, 30*time.Minute)
	b.now = func() time.Time { return now }

	b.Record("spark", "qwen", intentPassFused)
	b.Record("spark", "qwen", intentPassFused)
	if !b.Allow("spark", "qwen") {
		t.Fatal("two timeouts must not open the breaker")
	}
	b.Record("spark", "qwen", intentPassFused)
	if b.Allow("spark", "qwen") {
		t.Fatal("three consecutive timeouts must open the breaker")
	}
	if !b.Allow("deepseek", "flash") {
		t.Fatal("other models are unaffected")
	}

	// Base cooldown, then exactly one probe.
	now = now.Add(3 * time.Minute)
	if !b.Allow("spark", "qwen") || b.Allow("spark", "qwen") {
		t.Fatal("after the base cooldown exactly one probe may run")
	}
	// Failed probe doubles the cooldown (4 min).
	b.Record("spark", "qwen", intentPassFused)
	now = now.Add(3 * time.Minute)
	if b.Allow("spark", "qwen") {
		t.Fatal("cooldown must have doubled after a failed probe")
	}
	now = now.Add(2 * time.Minute)
	if !b.Allow("spark", "qwen") {
		t.Fatal("probe allowed after the doubled cooldown")
	}
	// A probe whose result never returns frees its slot after the lease.
	if b.Allow("spark", "qwen") {
		t.Fatal("slot held while the probe runs")
	}
	now = now.Add(intentBreakerProbeLease + time.Second)
	if !b.Allow("spark", "qwen") {
		t.Fatal("an abandoned probe slot must expire")
	}
	// Neutral probe releases the slot; success closes the breaker.
	b.Record("spark", "qwen", intentPassNeutral)
	if !b.Allow("spark", "qwen") {
		t.Fatal("neutral probe must release the probe slot")
	}
	b.Record("spark", "qwen", intentPassSucceeded)
	if !b.Allow("spark", "qwen") || !b.Allow("spark", "qwen") {
		t.Fatal("success must close the breaker")
	}
	// Timeouts must be consecutive.
	b.Record("spark", "qwen", intentPassFused)
	b.Record("spark", "qwen", intentPassFused)
	b.Record("spark", "qwen", intentPassSucceeded)
	b.Record("spark", "qwen", intentPassFused)
	if !b.Allow("spark", "qwen") {
		t.Fatal("a success in between resets the count")
	}
}

func TestIntentPassBreaker_CooldownCapped(t *testing.T) {
	t.Setenv(envIntentPassBreaker, "")
	now := time.Unix(0, 0)
	b := newIntentPassBreaker(1, 10*time.Minute, 30*time.Minute)
	b.now = func() time.Time { return now }
	b.Record("m", "x", intentPassFused)
	for i := 0; i < 5; i++ {
		now = now.Add(31 * time.Minute)
		if !b.Allow("m", "x") {
			t.Fatalf("round %d: cooldown must never exceed the cap", i)
		}
		b.Record("m", "x", intentPassFused)
	}
}

func TestIntentPassBreaker_EnvOff(t *testing.T) {
	b := newIntentPassBreaker(1, time.Hour, time.Hour)
	b.Record("spark", "qwen", intentPassFused)
	t.Setenv(envIntentPassBreaker, "off")
	if !b.Allow("spark", "qwen") {
		t.Fatal("ARANEA_INTENT_PASS_BREAKER=off must always allow")
	}
}
