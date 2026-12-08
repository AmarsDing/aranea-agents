// Package callbacks provides a priority-ordered chain of agent/model/tool callbacks
// that wrap the trpc-agent-go native callback types. It acts as the single
// registration hub for Aranea product-layer hooks, keeping the adapter
// code separate from the trpc-agent-go internals.
package callbacks

import (
	"context"
	"sort"
	"sync"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

// CallbackPoint identifies where in the agent lifecycle a callback fires.
type CallbackPoint int

const (
	PointBeforeAgent CallbackPoint = iota
	PointAfterAgent
	PointBeforeModel
	PointAfterModel
	PointBeforeTool
	PointAfterTool
	PointOnError
)

// SystemLayer classifies a hook's content by change frequency.
// Hooks in lower layers execute first, enabling prefix-based prompt caching.
type SystemLayer int

const (
	LayerStatic     SystemLayer = iota // Layer 1: content unchanged within session
	LayerSemiStatic                    // Layer 2: content changes on task/turn switch
	LayerDynamic                       // Layer 3: content changes every turn
)

// LayeredCallback is optionally implemented by Callback entries that
// declare which system layer their content belongs to.
// Unimplemented callbacks default to LayerDynamic (backward compatible).
type LayeredCallback interface {
	Layer() SystemLayer
}

// Callback is a single entry in a Chain. Implement exactly one Handle* method
// for the point(s) you care about; unused methods may be left as no-ops.
type Callback interface {
	// Point declares which lifecycle hook this callback handles.
	Point() CallbackPoint

	// Priority controls ordering within a Chain. Lower value = earlier execution.
	// Callbacks with equal priority run in registration order.
	Priority() int
}

// BeforeAgentHook is implemented by callbacks that fire before the agent runs.
type BeforeAgentHook interface {
	Callback
	HandleBeforeAgent(ctx context.Context, args *trpcagent.BeforeAgentArgs) (*trpcagent.BeforeAgentResult, error)
}

// AfterAgentHook is implemented by callbacks that fire after the agent runs.
type AfterAgentHook interface {
	Callback
	HandleAfterAgent(ctx context.Context, args *trpcagent.AfterAgentArgs) (*trpcagent.AfterAgentResult, error)
}

// BeforeModelHook fires before the model is called.
type BeforeModelHook interface {
	Callback
	HandleBeforeModel(ctx context.Context, args *trpcmodel.BeforeModelArgs) (*trpcmodel.BeforeModelResult, error)
}

// AfterModelHook fires after the model has responded.
type AfterModelHook interface {
	Callback
	HandleAfterModel(ctx context.Context, args *trpcmodel.AfterModelArgs) (*trpcmodel.AfterModelResult, error)
}

// BeforeToolHook fires before a tool is executed.
type BeforeToolHook interface {
	Callback
	HandleBeforeTool(ctx context.Context, args *trpctool.BeforeToolArgs) (*trpctool.BeforeToolResult, error)
}

// AfterToolHook fires after a tool has executed.
type AfterToolHook interface {
	Callback
	HandleAfterTool(ctx context.Context, args *trpctool.AfterToolArgs) (*trpctool.AfterToolResult, error)
}

// BeforeToolAbortHandler is optionally implemented by a BeforeToolHook that
// allocates per-call state or resources (such as inflight tracking slots or
// timeout timers). When a downstream BeforeToolHook short-circuits via
// CustomResult or returns an error, AdaptToolCallbacks invokes
// OnBeforeToolAborted in reverse order on all prior hooks that already ran.
type BeforeToolAbortHandler interface {
	OnBeforeToolAborted(ctx context.Context, args *trpctool.BeforeToolArgs)
}

// CleanupAfterToolHook is optionally implemented by an AfterToolHook that
// releases per-call resources (such as cancelling a timeout context).
// AdaptToolCallbacks defers cleanup hooks to run AFTER all regular AfterTool
// hooks (including high-priority DB hooks) and ALWAYS executes them even when
// an earlier hook returns a CustomResult or error.
type CleanupAfterToolHook interface {
	IsCleanupAfterTool() bool
}

type afterToolOverrideKey struct{}

type afterToolOverrideSlot struct {
	mu     sync.Mutex
	result any
	set    bool
}

// WithAfterToolPluginOverrideSlot attaches a per-tool-call slot to ctx so
// runner-level plugins (such as RetryAndReflectPlugin) can defer returning a
// CustomResult until after the Agent-level AfterTool chain finishes.
func WithAfterToolPluginOverrideSlot(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, afterToolOverrideKey{}, &afterToolOverrideSlot{})
}

// SetAfterToolPluginOverride stores a deferred CustomResult in the active
// Agent tool-call slot. Returns true if a slot was present (the caller should
// return an empty AfterToolResult so trpc-agent-go still executes Agent
// AfterTool hooks). Returns false when no slot exists (e.g. direct plugin unit
// tests), in which case the caller should return CustomResult directly.
func SetAfterToolPluginOverride(ctx context.Context, customResult any) bool {
	if ctx == nil || customResult == nil {
		return false
	}
	slot, ok := ctx.Value(afterToolOverrideKey{}).(*afterToolOverrideSlot)
	if !ok || slot == nil {
		return false
	}
	slot.mu.Lock()
	slot.result = customResult
	slot.set = true
	slot.mu.Unlock()
	return true
}

func takeAfterToolPluginOverride(ctx context.Context) (any, bool) {
	if ctx == nil {
		return nil, false
	}
	slot, ok := ctx.Value(afterToolOverrideKey{}).(*afterToolOverrideSlot)
	if !ok || slot == nil {
		return nil, false
	}
	slot.mu.Lock()
	defer slot.mu.Unlock()
	if !slot.set {
		return nil, false
	}
	res := slot.result
	slot.result = nil
	slot.set = false
	return res, true
}

// PluginCallback marks a Chain entry that originated from a DB-backed plugin.
// Built-in plugins normally register via Runner WithPlugins; this interface is
// reserved for future Chain mirroring when double-invocation is ruled out.
type PluginCallback interface {
	Callback
	// PluginName returns the identifier of the originating plugin.
	PluginName() string
}

// Chain is a prioritised, immutable list of Callback entries.
// Build one with NewChain; use the Adapt* methods to convert to
// trpc-agent-go native callback slices.
type Chain struct {
	entries []Callback
}

// NewChain creates a Chain sorted by Layer then Priority.
// Hooks in lower layers (LayerStatic) execute first; within the same layer,
// lower Priority values execute first. Equal layer+priority preserves
// registration order via stable sort.
func NewChain(cbs ...Callback) *Chain {
	sorted := make([]Callback, len(cbs))
	copy(sorted, cbs)
	sort.SliceStable(sorted, func(i, j int) bool {
		li := layerOf(sorted[i])
		lj := layerOf(sorted[j])
		if li != lj {
			return li < lj
		}
		return sorted[i].Priority() < sorted[j].Priority()
	})
	return &Chain{entries: sorted}
}

// layerOf returns the SystemLayer for a callback.
// Defaults to LayerDynamic if the callback does not implement LayeredCallback.
func layerOf(cb Callback) SystemLayer {
	if lc, ok := cb.(LayeredCallback); ok {
		return lc.Layer()
	}
	return LayerDynamic
}

// Entries returns the sorted list of callbacks in the chain.
func (c *Chain) Entries() []Callback {
	if c == nil {
		return nil
	}
	return c.entries
}

// Append returns a new Chain with additional callbacks appended (and re-sorted).
func (c *Chain) Append(cbs ...Callback) *Chain {
	all := make([]Callback, len(c.entries)+len(cbs))
	copy(all, c.entries)
	copy(all[len(c.entries):], cbs)
	return NewChain(all...)
}

// HasAgentHooks reports whether the chain contains agent lifecycle hooks.
func (c *Chain) HasAgentHooks() bool {
	if c == nil {
		return false
	}
	for _, cb := range c.entries {
		switch cb.(type) {
		case BeforeAgentHook, AfterAgentHook:
			return true
		}
	}
	return false
}

// HasModelHooks reports whether the chain contains model lifecycle hooks.
func (c *Chain) HasModelHooks() bool {
	if c == nil {
		return false
	}
	for _, cb := range c.entries {
		switch cb.(type) {
		case BeforeModelHook, AfterModelHook:
			return true
		}
	}
	return false
}

// HasToolHooks reports whether the chain contains tool lifecycle hooks.
func (c *Chain) HasToolHooks() bool {
	if c == nil {
		return false
	}
	for _, cb := range c.entries {
		switch cb.(type) {
		case BeforeToolHook, AfterToolHook:
			return true
		}
	}
	return false
}

// AdaptAgentCallbacks constructs a *trpcagent.Callbacks from every
// BeforeAgentHook and AfterAgentHook in the chain.
func (c *Chain) AdaptAgentCallbacks() *trpcagent.Callbacks {
	ac := trpcagent.NewCallbacks(trpcagent.WithContinueOnError(false))
	for _, cb := range c.entries {
		if h, ok := cb.(BeforeAgentHook); ok {
			h := h
			ac.RegisterBeforeAgent(trpcagent.BeforeAgentCallbackStructured(
				func(ctx context.Context, args *trpcagent.BeforeAgentArgs) (*trpcagent.BeforeAgentResult, error) {
					return h.HandleBeforeAgent(ctx, args)
				},
			))
		}
		if h, ok := cb.(AfterAgentHook); ok {
			h := h
			ac.RegisterAfterAgent(trpcagent.AfterAgentCallbackStructured(
				func(ctx context.Context, args *trpcagent.AfterAgentArgs) (*trpcagent.AfterAgentResult, error) {
					return h.HandleAfterAgent(ctx, args)
				},
			))
		}
	}
	return ac
}

// AdaptModelCallbacks constructs a *trpcmodel.Callbacks from every
// BeforeModelHook and AfterModelHook in the chain.
func (c *Chain) AdaptModelCallbacks() *trpcmodel.Callbacks {
	mc := trpcmodel.NewCallbacks()
	for _, cb := range c.entries {
		if h, ok := cb.(BeforeModelHook); ok {
			h := h
			mc.RegisterBeforeModel(trpcmodel.BeforeModelCallbackStructured(
				func(ctx context.Context, args *trpcmodel.BeforeModelArgs) (*trpcmodel.BeforeModelResult, error) {
					return h.HandleBeforeModel(ctx, args)
				},
			))
		}
		if h, ok := cb.(AfterModelHook); ok {
			h := h
			mc.RegisterAfterModel(trpcmodel.AfterModelCallbackStructured(
				func(ctx context.Context, args *trpcmodel.AfterModelArgs) (*trpcmodel.AfterModelResult, error) {
					return h.HandleAfterModel(ctx, args)
				},
			))
		}
	}
	return mc
}

// AdaptToolCallbacks constructs a *trpctool.Callbacks from every
// BeforeToolHook and AfterToolHook in the chain.
//
// Hooks are aggregated into a single composite BeforeTool callback and a single
// composite AfterTool callback so that:
//  1. ModifiedArguments produced by earlier BeforeTool hooks (e.g. JSON repair,
//     arg guards stripping internal identity fields) are preserved across
//     subsequent hooks that return &BeforeToolResult{Context: ctx} with nil
//     ModifiedArguments (upstream trpc-agent-go overwrites lastResult).
//  2. If any BeforeTool hook errors or short-circuits with CustomResult, prior
//     hooks implementing BeforeToolAbortHandler are rolled back in reverse
//     order (preventing loopGuard inflight leaks and timeout timer leaks).
//  3. AfterTool hooks returning CustomResult update args.Result and continue
//     the chain instead of short-circuiting downstream hooks (output limiter,
//     DB hooks, timeout cancel).
//  4. CleanupAfterToolHook entries (e.g. tool timeout cancel) always execute
//     last — after all regular AfterTool hooks including user DB hooks, and
//     even on error — so downstream hooks never receive an already-cancelled ctx.
//  5. Runner plugins that defer CustomResult via SetAfterToolPluginOverride
//     allow Agent AfterTool hooks (loopGuard, circuit breaker, recorder) to
//     observe the real tool error before the reflection result is returned.
func (c *Chain) AdaptToolCallbacks() *trpctool.Callbacks {
	tc := trpctool.NewCallbacks()
	var beforeHooks []BeforeToolHook
	var regularAfter []AfterToolHook
	var cleanupAfter []AfterToolHook
	for _, cb := range c.entries {
		if h, ok := cb.(BeforeToolHook); ok {
			beforeHooks = append(beforeHooks, h)
		}
		if h, ok := cb.(AfterToolHook); ok {
			if ch, isCleanup := h.(CleanupAfterToolHook); isCleanup && ch.IsCleanupAfterTool() {
				cleanupAfter = append(cleanupAfter, h)
			} else {
				regularAfter = append(regularAfter, h)
			}
		}
	}

	if len(beforeHooks) > 0 || len(regularAfter) > 0 || len(cleanupAfter) > 0 {
		tc.RegisterBeforeTool(trpctool.BeforeToolCallbackStructured(
			func(ctx context.Context, args *trpctool.BeforeToolArgs) (*trpctool.BeforeToolResult, error) {
				curCtx := WithAfterToolPluginOverrideSlot(ctx)
				var lastModArgs []byte
				ranCount := 0
				completed := false
				defer func() {
					if !completed && ranCount > 0 {
						abortBeforeToolHooks(curCtx, args, beforeHooks[:ranCount])
					}
				}()
				for i, h := range beforeHooks {
					res, err := h.HandleBeforeTool(curCtx, args)
					if err != nil {
						ranCount = i
						return nil, err
					}
					ranCount = i + 1
					if res == nil {
						continue
					}
					if res.Context != nil {
						curCtx = res.Context
					}
					if res.ModifiedArguments != nil {
						lastModArgs = res.ModifiedArguments
						if args != nil {
							args.Arguments = res.ModifiedArguments
						}
					}
					if res.CustomResult != nil {
						ranCount = i
						return &trpctool.BeforeToolResult{
							Context:           curCtx,
							CustomResult:      res.CustomResult,
							ModifiedArguments: lastModArgs,
						}, nil
					}
				}
				completed = true
				return &trpctool.BeforeToolResult{
					Context:           curCtx,
					ModifiedArguments: lastModArgs,
				}, nil
			},
		))
	}

	if len(beforeHooks) > 0 || len(regularAfter) > 0 || len(cleanupAfter) > 0 {
		tc.RegisterAfterTool(trpctool.AfterToolCallbackStructured(
			func(ctx context.Context, args *trpctool.AfterToolArgs) (*trpctool.AfterToolResult, error) {
				curCtx := ctx
				var lastCustom any
				var skipSum bool
				var firstErr error
				cleanupRan := false
				defer func() {
					if !cleanupRan {
						for _, h := range cleanupAfter {
							_, _ = h.HandleAfterTool(curCtx, args)
						}
					}
				}()

				for _, h := range regularAfter {
					res, err := h.HandleAfterTool(curCtx, args)
					if err != nil {
						firstErr = err
						break
					}
					if res == nil {
						continue
					}
					if res.Context != nil {
						curCtx = res.Context
					}
					if res.SkipSummarization {
						skipSum = true
					}
					if res.CustomResult != nil {
						lastCustom = res.CustomResult
						if args != nil {
							args.Result = res.CustomResult
						}
					}
				}

				if firstErr == nil && lastCustom == nil {
					if deferred, ok := takeAfterToolPluginOverride(curCtx); ok && deferred != nil {
						lastCustom = deferred
					}
				}

				wasCanceled := curCtx.Err() != nil
				cleanupRan = true
				for _, h := range cleanupAfter {
					res, _ := h.HandleAfterTool(curCtx, args)
					if res != nil && res.Context != nil {
						curCtx = res.Context
					}
				}
				// If a cleanup hook (e.g. tool timeout cancel) canceled curCtx
				// after regular AfterTool hooks succeeded, detach cancellation
				// while preserving context values (such as extension filter state)
				// so any downstream framework/extension AfterTool hooks still see
				// a live context unless the parent context was already canceled.
				if !wasCanceled && curCtx.Err() != nil {
					curCtx = context.WithoutCancel(curCtx)
				}

				if firstErr != nil {
					return nil, firstErr
				}
				return &trpctool.AfterToolResult{
					Context:           curCtx,
					CustomResult:      lastCustom,
					SkipSummarization: skipSum,
				}, nil
			},
		))
	}

	return tc
}

func abortBeforeToolHooks(ctx context.Context, args *trpctool.BeforeToolArgs, ran []BeforeToolHook) {
	for i := len(ran) - 1; i >= 0; i-- {
		if ah, ok := ran[i].(BeforeToolAbortHandler); ok {
			ah.OnBeforeToolAborted(ctx, args)
		}
	}
}
