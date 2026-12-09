package decide

import (
	"os"
	"reflect"
	"strings"
	"sync"

	"aranea-agents/internal/biz/decision"
	"aranea-agents/pkg/loggateway"
)

// sharedRecorderKey identifies one process-wide recorder: the collector it
// writes to and the decision-model environment it was built with.
type sharedRecorderKey struct {
	c   decision.Collector
	env string
}

var sharedRecorders struct {
	mu sync.Mutex
	m  map[sharedRecorderKey]*Recorder
}

// SharedRecorder returns the process-wide Recorder for collector c, creating
// it on first use. Hot paths (per agent build or per turn) must use it instead
// of NewRecorder: every recorder with a decision model attached owns a
// background worker goroutine that is never stopped, so building one per turn
// leaks a goroutine per turn.
//
// A change to the decision-model environment yields a new recorder; the old
// one keeps serving whoever still holds it. A nil collector returns a disabled
// recorder without a worker. Only pointer collectors are shared (hashing a
// value type that wraps a non-comparable value would panic); any other kind
// falls back to a fresh recorder.
func SharedRecorder(c decision.Collector, lg loggateway.Logger) *Recorder {
	if c == nil {
		return NewRecorder(nil, lg)
	}
	if t := reflect.TypeOf(c); t == nil || t.Kind() != reflect.Pointer {
		return NewRecorder(c, lg)
	}
	key := sharedRecorderKey{c: c, env: deciderEnvKey()}
	sharedRecorders.mu.Lock()
	defer sharedRecorders.mu.Unlock()
	if r, ok := sharedRecorders.m[key]; ok {
		return r
	}
	if sharedRecorders.m == nil {
		sharedRecorders.m = map[sharedRecorderKey]*Recorder{}
	}
	r := NewRecorder(c, lg)
	sharedRecorders.m[key] = r
	return r
}

// deciderEnvKey is the environment DeciderFromEnv reads; a recorder built
// under one value must not be reused under another.
func deciderEnvKey() string {
	return strings.Join([]string{
		os.Getenv(envJEVURL),
		os.Getenv(envJEVModel),
		os.Getenv(envJEVTimeout),
		os.Getenv(envJEVBackend),
		os.Getenv(envJEVEpoch),
		os.Getenv(envJEVTempsJSON),
	}, "|")
}
