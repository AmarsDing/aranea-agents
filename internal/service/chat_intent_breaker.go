package service

import (
	"os"
	"strings"
	"sync"
	"time"
)

// intentPassFuse bounds the per-turn intent pass. The turn waits for the
// artifact at most this long (see awaitIntentArtifact).
const intentPassFuse = 2500 * time.Millisecond

// intentFuseTimeoutShare: an intent pass that ended without an artifact after
// running at least this share of the fuse counts as having hit the fuse,
// whether the deadline or the waiter's cancel stopped it.
const intentFuseTimeoutShare = 0.8

const (
	// intentBreakerThreshold consecutive fuse timeouts open the breaker.
	intentBreakerThreshold = 3
	// intentBreakerBaseCooldown is how long a freshly opened breaker skips the
	// pass before letting a single turn probe again; each failed probe doubles
	// it up to intentBreakerMaxCooldown, so a short provider hiccup costs a
	// couple of minutes while a model that is always too slow is probed
	// rarely.
	intentBreakerBaseCooldown = 2 * time.Minute
	intentBreakerMaxCooldown  = 30 * time.Minute
	// intentBreakerProbeLease frees a probe slot whose result never came back
	// (a panic, or a caller that skipped Record).
	intentBreakerProbeLease = 4 * intentPassFuse
	// envIntentPassBreaker = "off" disables the breaker.
	envIntentPassBreaker = "ARANEA_INTENT_PASS_BREAKER"
)

// intentPassResult classifies one finished intent pass for the breaker.
type intentPassResult int

const (
	intentPassNeutral intentPassResult = iota
	intentPassSucceeded
	intentPassFused
)

// classifyIntentPass maps a Run outcome to a breaker result. An artifact
// within the fuse counts as success; an artifact that took longer than the
// fuse (possible on paths with a longer budget, such as voice speculation)
// shows the model is too slow for a turn. A model call cut off near the fuse
// counts as a timeout. Skips for other reasons (disabled, catalog, parse) say
// nothing about the model's speed.
func classifyIntentPass(outcome string, ctxDone bool, ran time.Duration) intentPassResult {
	switch outcome {
	case "completed", "cached":
		if ran > intentPassFuse {
			return intentPassFused
		}
		return intentPassSucceeded
	case "skipped_llm":
		if ctxDone && ran >= time.Duration(float64(intentPassFuse)*intentFuseTimeoutShare) {
			return intentPassFused
		}
	}
	return intentPassNeutral
}

// intentPassBreaker stops running the per-turn intent pass on a model that
// cannot answer within the fuse. Each such pass costs the turn the full fuse
// before the first token and, on a local model, competes with the turn's own
// generation for the same GPU, while its artifact is thrown away. 2026-12-08:
// Spark Qwen3.5-35B writes about 28 tokens/s and an artifact is 300-400
// tokens (11-15 s), so every pass hit the 2.5 s fuse.
//
// After intentBreakerThreshold consecutive fuse timeouts for one
// provider/model the pass is skipped for a cooldown; then exactly one turn
// probes again (half-open). A success closes it; a failed probe doubles the
// cooldown up to the maximum.
type intentPassBreaker struct {
	mu           sync.Mutex
	entries      map[string]*intentBreakerEntry
	threshold    int
	baseCooldown time.Duration
	maxCooldown  time.Duration
	now          func() time.Time
}

type intentBreakerEntry struct {
	timeouts     int
	cooldown     time.Duration
	openUntil    time.Time
	probing      bool
	probeStarted time.Time
}

func newIntentPassBreaker(threshold int, baseCooldown, maxCooldown time.Duration) *intentPassBreaker {
	return &intentPassBreaker{
		entries:      map[string]*intentBreakerEntry{},
		threshold:    threshold,
		baseCooldown: baseCooldown,
		maxCooldown:  maxCooldown,
		now:          time.Now,
	}
}

var defaultIntentPassBreaker = newIntentPassBreaker(intentBreakerThreshold, intentBreakerBaseCooldown, intentBreakerMaxCooldown)

func intentBreakerKey(provider, model string) string {
	return strings.ToLower(strings.TrimSpace(provider)) + "|" + strings.TrimSpace(model)
}

func intentBreakerDisabled() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv(envIntentPassBreaker)), "off")
}

// Allow reports whether the intent pass may run on provider/model now.
func (b *intentPassBreaker) Allow(provider, model string) bool {
	if b == nil || intentBreakerDisabled() {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.entries[intentBreakerKey(provider, model)]
	if !ok || e.openUntil.IsZero() {
		return true
	}
	now := b.now()
	if now.Before(e.openUntil) {
		return false
	}
	if e.probing && now.Sub(e.probeStarted) < intentBreakerProbeLease {
		return false
	}
	e.probing = true
	e.probeStarted = now
	return true
}

// Record feeds one finished pass back into the breaker.
func (b *intentPassBreaker) Record(provider, model string, r intentPassResult) {
	if b == nil {
		return
	}
	key := intentBreakerKey(provider, model)
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.entries[key]
	if !ok {
		if r != intentPassFused {
			return
		}
		e = &intentBreakerEntry{}
		b.entries[key] = e
	}
	switch r {
	case intentPassSucceeded:
		delete(b.entries, key)
	case intentPassFused:
		e.timeouts++
		switch {
		case e.probing:
			e.cooldown *= 2
			if e.cooldown > b.maxCooldown || e.cooldown <= 0 {
				e.cooldown = b.maxCooldown
			}
			e.openUntil = b.now().Add(e.cooldown)
		case e.openUntil.IsZero() && e.timeouts >= b.threshold:
			e.cooldown = b.baseCooldown
			e.openUntil = b.now().Add(e.cooldown)
		}
		e.probing = false
	default:
		// A neutral probe proves nothing; let the next turn probe.
		e.probing = false
	}
}
