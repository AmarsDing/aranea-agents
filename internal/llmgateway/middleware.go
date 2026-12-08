package llmgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	defaultRequestHookTimeout = 250 * time.Millisecond
	defaultEventHookTimeout   = 50 * time.Millisecond
)

// RejectError returned by a middleware aborts the request with a client status code.
type RejectError struct {
	Status  int
	Message string
}

func (e *RejectError) Error() string { return e.Message }

// MiddlewareContext carries per-request metadata across middleware hooks.
// state and member access are mutex-guarded and unexported so timed-out middleware
// goroutines can never trigger a data race or concurrent map panic (P1-4, P1-2, P3-4).
type MiddlewareContext struct {
	WorkspaceID string
	ClientAgent string
	ProtocolIn  Protocol
	mu          sync.RWMutex
	member      *UpstreamMember
	state       map[string]any
}

// SetMember safely updates the active upstream member for this request.
func (m *MiddlewareContext) SetMember(mem *UpstreamMember) {
	if m == nil {
		return
	}
	var cp *UpstreamMember
	if mem != nil {
		v := *mem
		cp = &v
	}
	m.mu.Lock()
	m.member = cp
	m.mu.Unlock()
}

// CurrentMember safely returns a copy of the active upstream member.
func (m *MiddlewareContext) CurrentMember() *UpstreamMember {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	mem := m.member
	m.mu.RUnlock()
	if mem == nil {
		return nil
	}
	cp := *mem
	return &cp
}

// GetState safely reads a key from MiddlewareContext state.
func (m *MiddlewareContext) GetState(key string) (any, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.state == nil {
		return nil, false
	}
	v, ok := m.state[key]
	return v, ok
}

// SetState safely writes a key into MiddlewareContext state.
func (m *MiddlewareContext) SetState(key string, val any) {
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.state == nil {
		m.state = make(map[string]any)
	}
	m.state[key] = val
	m.mu.Unlock()
}

// GetOrInitState atomically returns an existing state entry or initializes one via fn.
func (m *MiddlewareContext) GetOrInitState(key string, fn func() any) any {
	if m == nil {
		return fn()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == nil {
		m.state = make(map[string]any)
	}
	if v, ok := m.state[key]; ok {
		return v
	}
	v := fn()
	m.state[key] = v
	return v
}

// Middleware defines a lightweight, fail-open gateway hook (modeled on Magpie middleware).
type Middleware interface {
	Name() string
	OnRequest(ctx context.Context, req *CanonicalRequest, mctx *MiddlewareContext) (*CanonicalRequest, error)
	OnEvent(ctx context.Context, chunk StreamChunk, mctx *MiddlewareContext) (StreamChunk, bool, error)
	OnResponse(ctx context.Context, resp *CanonicalResponse, mctx *MiddlewareContext) (*CanonicalResponse, error)
}

// MiddlewareStats tracks latency and fault counters for observability.
type MiddlewareStats struct {
	Name     string `json:"name"`
	Calls    int64  `json:"calls"`
	Failures int64  `json:"failures"`
	LastErr  string `json:"last_error,omitempty"`
}

// MiddlewareChain runs ordered middlewares with strict non-blocking timeout budgets and fail-open behavior.
type MiddlewareChain struct {
	mu    sync.RWMutex
	items []Middleware
	stats map[string]*MiddlewareStats
}

// NewMiddlewareChain creates a chain initialized with optional middlewares.
func NewMiddlewareChain(mws ...Middleware) *MiddlewareChain {
	c := &MiddlewareChain{stats: make(map[string]*MiddlewareStats)}
	for _, m := range mws {
		c.Register(m)
	}
	return c
}

// Register appends a middleware to the chain.
func (c *MiddlewareChain) Register(m Middleware) {
	if m == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = append(c.items, m)
	c.stats[m.Name()] = &MiddlewareStats{Name: m.Name()}
}

// Stats returns a snapshot of every registered middleware's telemetry.
func (c *MiddlewareChain) Stats() []MiddlewareStats {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]MiddlewareStats, 0, len(c.items))
	for _, m := range c.items {
		if st := c.stats[m.Name()]; st != nil {
			out = append(out, *st)
		}
	}
	return out
}

// RunRequest executes OnRequest hooks sequentially. RejectError aborts; panics/timeouts fail open.
func (c *MiddlewareChain) RunRequest(ctx context.Context, req *CanonicalRequest, mctx *MiddlewareContext) (*CanonicalRequest, error) {
	if c == nil {
		return req, nil
	}
	c.mu.RLock()
	mws := append([]Middleware(nil), c.items...)
	c.mu.RUnlock()

	cur := req
	for _, m := range mws {
		hctx, cancel := context.WithTimeout(ctx, defaultRequestHookTimeout)
		next, err := safeCallRequest(hctx, m, cur, mctx)
		cancel()
		if err != nil {
			var rej *RejectError
			if errors.As(err, &rej) {
				return nil, rej
			}
			c.recordFailure(m.Name(), err)
			continue
		}
		c.recordCall(m.Name())
		if next != nil {
			cur = next
		}
	}
	return cur, nil
}

// RunEvent executes OnEvent hooks on a streamed chunk. Returns (chunk, keep).
func (c *MiddlewareChain) RunEvent(ctx context.Context, chunk StreamChunk, mctx *MiddlewareContext) (StreamChunk, bool) {
	if c == nil {
		return chunk, true
	}
	c.mu.RLock()
	mws := append([]Middleware(nil), c.items...)
	c.mu.RUnlock()

	cur := chunk
	for _, m := range mws {
		hctx, cancel := context.WithTimeout(ctx, defaultEventHookTimeout)
		next, keep, err := safeCallEvent(hctx, m, cur, mctx)
		cancel()
		if err != nil {
			c.recordFailure(m.Name(), err)
			continue
		}
		c.recordCall(m.Name())
		if !keep {
			return StreamChunk{}, false
		}
		cur = next
	}
	return cur, true
}

// RunResponse executes OnResponse hooks on a non-streaming reply.
func (c *MiddlewareChain) RunResponse(ctx context.Context, resp *CanonicalResponse, mctx *MiddlewareContext) *CanonicalResponse {
	if c == nil || resp == nil {
		return resp
	}
	c.mu.RLock()
	mws := append([]Middleware(nil), c.items...)
	c.mu.RUnlock()

	cur := resp
	for _, m := range mws {
		hctx, cancel := context.WithTimeout(ctx, defaultRequestHookTimeout)
		next, err := safeCallResponse(hctx, m, cur, mctx)
		cancel()
		if err != nil {
			c.recordFailure(m.Name(), err)
			continue
		}
		c.recordCall(m.Name())
		if next != nil {
			cur = next
		}
	}
	return cur
}

func (c *MiddlewareChain) recordCall(name string) {
	c.mu.Lock()
	if st := c.stats[name]; st != nil {
		st.Calls++
	}
	c.mu.Unlock()
}

func (c *MiddlewareChain) recordFailure(name string, err error) {
	c.mu.Lock()
	if st := c.stats[name]; st != nil {
		st.Calls++
		st.Failures++
		st.LastErr = err.Error()
	}
	c.mu.Unlock()
}

func safeCallRequest(ctx context.Context, m Middleware, req *CanonicalRequest, mctx *MiddlewareContext) (*CanonicalRequest, error) {
	type res struct {
		out *CanonicalRequest
		err error
	}
	ch := make(chan res, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- res{err: fmt.Errorf("middleware %s panic: %v", m.Name(), r)}
			}
		}()
		out, err := m.OnRequest(ctx, req, mctx)
		ch <- res{out: out, err: err}
	}()
	select {
	case r := <-ch:
		return r.out, r.err
	case <-ctx.Done():
		return nil, fmt.Errorf("middleware %s timeout: %w", m.Name(), ctx.Err())
	}
}

func cloneStreamChunk(ch StreamChunk) StreamChunk {
	if len(ch.ToolCalls) > 0 {
		tcs := make([]CanonicalToolCall, len(ch.ToolCalls))
		for i, tc := range ch.ToolCalls {
			if len(tc.Arguments) > 0 {
				tc.Arguments = append(json.RawMessage(nil), tc.Arguments...)
			}
			tcs[i] = tc
		}
		ch.ToolCalls = tcs
	}
	if ch.Usage != nil {
		u := *ch.Usage
		ch.Usage = &u
	}
	return ch
}

func safeCallEvent(ctx context.Context, m Middleware, chunk StreamChunk, mctx *MiddlewareContext) (StreamChunk, bool, error) {
	type res struct {
		out  StreamChunk
		keep bool
		err  error
	}
	// Pass an isolated deep copy to the hook goroutine so a timed-out middleware
	// mutating ToolCalls/Usage can never race with the caller's chunk (P1-1).
	hookChunk := cloneStreamChunk(chunk)
	ch := make(chan res, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- res{keep: true, err: fmt.Errorf("middleware %s panic: %v", m.Name(), r)}
			}
		}()
		out, keep, err := m.OnEvent(ctx, hookChunk, mctx)
		ch <- res{out: out, keep: keep, err: err}
	}()
	select {
	case r := <-ch:
		return r.out, r.keep, r.err
	case <-ctx.Done():
		return chunk, true, fmt.Errorf("middleware %s timeout: %w", m.Name(), ctx.Err())
	}
}

func safeCallResponse(ctx context.Context, m Middleware, resp *CanonicalResponse, mctx *MiddlewareContext) (*CanonicalResponse, error) {
	type res struct {
		out *CanonicalResponse
		err error
	}
	ch := make(chan res, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- res{err: fmt.Errorf("middleware %s panic: %v", m.Name(), r)}
			}
		}()
		out, err := m.OnResponse(ctx, resp, mctx)
		ch <- res{out: out, err: err}
	}()
	select {
	case r := <-ch:
		return r.out, r.err
	case <-ctx.Done():
		return nil, fmt.Errorf("middleware %s timeout: %w", m.Name(), ctx.Err())
	}
}

// BaseMiddleware provides no-op defaults for partial implementations.
type BaseMiddleware struct{}

func (BaseMiddleware) OnRequest(_ context.Context, req *CanonicalRequest, _ *MiddlewareContext) (*CanonicalRequest, error) {
	return req, nil
}
func (BaseMiddleware) OnEvent(_ context.Context, ch StreamChunk, _ *MiddlewareContext) (StreamChunk, bool, error) {
	return ch, true, nil
}
func (BaseMiddleware) OnResponse(_ context.Context, resp *CanonicalResponse, _ *MiddlewareContext) (*CanonicalResponse, error) {
	return resp, nil
}
