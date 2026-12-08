package mcphub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	runCodeMaxConcurrency = 8
	runCodeMaxCalls       = 100
	runCodeMaxTimeout     = 50 * time.Second
	runCodeMaxOutputBytes = 40_000
)

type runCodeGuardKey struct{}

func withInRunCode(ctx context.Context) context.Context {
	return context.WithValue(ctx, runCodeGuardKey{}, true)
}

func isInRunCode(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(runCodeGuardKey{}).(bool)
	return v
}

// BatchStep represents one tool call inside a run_code batching pipeline.
type BatchStep struct {
	ID        string         `json:"id"`
	Tool      string         `json:"tool"`
	Arguments map[string]any `json:"arguments,omitempty"`
	Parallel  bool           `json:"parallel,omitempty"`
}

// BatchStepResult holds one step's outcome inside a run_code execution.
type BatchStepResult struct {
	ID      string `json:"id"`
	Tool    string `json:"tool"`
	Result  any    `json:"result,omitempty"`
	Error   string `json:"error,omitempty"`
	Elapsed int64  `json:"elapsed_ms"`
}

// RunCodePipeline executes a bounded multi-step tool batching plan with up to
// 8 concurrent tool calls, a hard cap of 100 total calls, a 50s timeout,
// context-based recursion protection, panic recovery, and UTF-8-safe 40KB truncation.
func (h *Hub) RunCodePipeline(ctx context.Context, args map[string]any) (any, error) {
	if isInRunCode(ctx) {
		return nil, errors.New("nested run_code is not permitted")
	}
	rawSteps, ok := args["steps"]
	if !ok {
		return nil, errors.New("run_code requires steps array")
	}
	b, err := json.Marshal(rawSteps)
	if err != nil {
		return nil, err
	}
	var steps []BatchStep
	if err := json.Unmarshal(b, &steps); err != nil {
		return nil, fmt.Errorf("invalid steps: %w", err)
	}
	if len(steps) == 0 {
		return nil, errors.New("steps must not be empty")
	}
	if len(steps) > runCodeMaxCalls {
		return nil, fmt.Errorf("run_code call limit exceeded: %d > %d", len(steps), runCodeMaxCalls)
	}

	pctx, cancel := context.WithTimeout(withInRunCode(ctx), runCodeMaxTimeout)
	defer cancel()

	results := make([]BatchStepResult, len(steps))
	var mu sync.Mutex
	completed := make(map[string]any, len(steps))

	execOne := func(idx int, st BatchStep) {
		t0 := time.Now()
		defer func() {
			if rec := recover(); rec != nil {
				results[idx] = BatchStepResult{
					ID:      st.ID,
					Tool:    st.Tool,
					Error:   fmt.Sprintf("tool panic: %v", rec),
					Elapsed: time.Since(t0).Milliseconds(),
				}
			}
		}()
		toolName := strings.TrimSpace(st.Tool)
		if toolName == "run_code" {
			results[idx] = BatchStepResult{ID: st.ID, Tool: st.Tool, Error: "nested run_code is not permitted"}
			return
		}
		mu.Lock()
		resolvedArgs := interpolateStepArgs(st.Arguments, completed)
		mu.Unlock()

		res, callErr := h.CallTool(pctx, toolName, resolvedArgs)
		r := BatchStepResult{ID: st.ID, Tool: st.Tool, Elapsed: time.Since(t0).Milliseconds()}
		if callErr != nil {
			r.Error = callErr.Error()
		} else {
			r.Result = res
			mu.Lock()
			completed[st.ID] = deepCloneJSONValue(res)
			mu.Unlock()
		}
		results[idx] = r
	}

	sem := make(chan struct{}, runCodeMaxConcurrency)
	i := 0
	for i < len(steps) {
		if !steps[i].Parallel {
			execOne(i, steps[i])
			i++
			continue
		}
		var wg sync.WaitGroup
		for i < len(steps) && steps[i].Parallel {
			idx, st := i, steps[i]
			wg.Add(1)
			go func() {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
					execOne(idx, st)
				case <-pctx.Done():
					results[idx] = BatchStepResult{ID: st.ID, Tool: st.Tool, Error: pctx.Err().Error()}
				}
			}()
			i++
		}
		wg.Wait()
	}

	payload := map[string]any{"steps": results, "total_calls": len(steps)}
	encoded, merr := json.Marshal(payload)
	if merr != nil {
		return nil, fmt.Errorf("run_code encode result: %w", merr)
	}
	if len(encoded) > runCodeMaxOutputBytes {
		preview := truncateUTF8Bytes(encoded, runCodeMaxOutputBytes)
		return map[string]any{
			"truncated":      true,
			"original_bytes": len(encoded),
			"preview":        preview,
			"omitted_bytes":  len(encoded) - len(preview),
			"total_calls":    len(steps),
		}, nil
	}
	return payload, nil
}

// interpolateStepArgs substitutes "$step_id.field" references with deep-cloned copies
// so concurrent parallel steps never race on shared maps or slices (P1-4).
func interpolateStepArgs(args map[string]any, completed map[string]any) map[string]any {
	if len(args) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		if s, ok := v.(string); ok && strings.HasPrefix(s, "$") && strings.Contains(s, ".") {
			parts := strings.SplitN(strings.TrimPrefix(s, "$"), ".", 2)
			if prev, exists := completed[parts[0]]; exists {
				if m, ok := prev.(map[string]any); ok {
					if val, found := m[parts[1]]; found {
						out[k] = deepCloneJSONValue(val)
						continue
					}
				}
			}
		}
		out[k] = deepCloneJSONValue(v)
	}
	return out
}

func deepCloneJSONValue(v any) any {
	if v == nil {
		return nil
	}
	switch v.(type) {
	case string, bool, int, int64, float64:
		return v
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var cp any
	if err := json.Unmarshal(raw, &cp); err != nil {
		return v
	}
	return cp
}

func truncateUTF8Bytes(b []byte, maxBytes int) string {
	if len(b) <= maxBytes {
		return string(b)
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(b[cut]) {
		cut--
	}
	return string(b[:cut])
}
