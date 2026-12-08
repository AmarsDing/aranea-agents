package provider

import (
	"context"
	"fmt"
	"time"

	"aranea-agents/internal/metrics"
	"aranea-agents/internal/streamgen"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
)

// livenessGuardSlack 是消费端首字节守卫在「重试预算×尝试数 + 退避总和」
// 之外附加的宽限：覆盖 attempt 取消/排空与重建连的调度抖动，避免守卫与
// 最后一次尝试的超时同时开火导致误杀。
const livenessGuardSlack = 2 * time.Second

// 重连退避：1s/2s/4s/8s/16s，封顶 30s（与传输层 retry 退避同口径）。
const (
	stallBackoffBase = 1 * time.Second
	stallBackoffCap  = 30 * time.Second
)

// stallBackoff 返回第 n 次重连（1 基）前的退避时长。
func stallBackoff(n int) time.Duration {
	if n < 1 {
		n = 1
	}
	// 1s << 5 == 32s > 30s；提前封顶避免大 n 时 int64 左移溢出变为负值或 0。
	if n >= 6 {
		return stallBackoffCap
	}
	d := stallBackoffBase << (n - 1)
	if d > stallBackoffCap {
		d = stallBackoffCap
	}
	return d
}

// stallBackoffSum 返回 maxReconnects 次重连的退避总和（守卫预算重算用）。
func stallBackoffSum(maxReconnects int) time.Duration {
	var total time.Duration
	for i := 1; i <= maxReconnects; i++ {
		total += stallBackoff(i)
	}
	return total
}

// firstByteRetryBudgetKey 携带本轮每次模型调用允许的首字节静默预算。
// 编排层在解析出 firstByteTimeout 后注入 runCtx；模型调用链（framework
// flow → Model.GenerateContent/GenerateContentIter）继承同一 ctx，
// 装饰器据此在供应商静默超时时自动重连（P6-N3，S09 t32 实证：
// deepseek 首字节 stall 30s 直接打死整轮且无自动恢复）。
type firstByteRetryBudgetKey struct{}

// stallBudgetKey 携带首字节后的活性预算：事件间隔静默上限与重连次数
// （2026-09-01 活性守卫治理）。
type stallBudgetKey struct{}

type stallPolicy struct {
	timeout          time.Duration
	maxReconnects    int
	maxReconnectsSet bool
}

// WithFirstByteRetryBudget attaches the per-call first-byte silence budget to
// ctx. d<=0 is a no-op (decorator passes through without retry).
func WithFirstByteRetryBudget(ctx context.Context, d time.Duration) context.Context {
	if ctx == nil || d <= 0 {
		return ctx
	}
	return context.WithValue(ctx, firstByteRetryBudgetKey{}, d)
}

// firstByteRetryBudgetFromContext reads the budget; 0 means retry disabled.
func firstByteRetryBudgetFromContext(ctx context.Context) time.Duration {
	if ctx == nil {
		return 0
	}
	d, _ := ctx.Value(firstByteRetryBudgetKey{}).(time.Duration)
	return d
}

// WithStallBudget attaches the post-first-byte liveness policy to ctx:
// stallTimeout 是相邻事件间允许的最大静默；maxReconnects 是单次
// GenerateContent 允许的最大重连次数（总尝试 = 1 + maxReconnects）。
// stallTimeout <=0 落回 DefaultStallTimeout；maxReconnects <0 落回
// DefaultStallMaxReconnects，0 显式表示禁用重连（供共享重试预算递减到 0）。
func WithStallBudget(ctx context.Context, stallTimeout time.Duration, maxReconnects int) context.Context {
	if ctx == nil {
		return ctx
	}
	if stallTimeout <= 0 {
		stallTimeout = DefaultStallTimeout
	}
	if maxReconnects < 0 {
		maxReconnects = DefaultStallMaxReconnects
	}
	return context.WithValue(ctx, stallBudgetKey{}, stallPolicy{
		timeout:          stallTimeout,
		maxReconnects:    maxReconnects,
		maxReconnectsSet: true,
	})
}

// stallPolicyFromContext reads the injected policy; absent ctx value falls
// back to package defaults — the stall guard is always armed so long-stream
// calls are protected even on paths that forget to inject (the guard only
// fires on true silence; healthy streams are unaffected).
func stallPolicyFromContext(ctx context.Context) stallPolicy {
	p := stallPolicy{timeout: DefaultStallTimeout, maxReconnects: DefaultStallMaxReconnects}
	if ctx == nil {
		return p
	}
	if v, ok := ctx.Value(stallBudgetKey{}).(stallPolicy); ok {
		if v.timeout > 0 {
			p.timeout = v.timeout
		}
		if v.maxReconnectsSet || v.maxReconnects > 0 {
			p.maxReconnects = v.maxReconnects
		}
	}
	return p
}

// FirstByteGuardWithRetry 返回消费端首字节守卫在与模型级活性重连并存时应
// 使用的总时限：每次重连都重新经历一个首字节窗口，故守卫必须等满
// (1+maxReconnects) 个首字节预算 + 全部重连退避后才可判死，否则会在重连
// 中途取消 runCtx 把恢复中的调用误杀（两机制共享同一 runCtx）。
func FirstByteGuardWithRetry(budget time.Duration, maxReconnects int) time.Duration {
	if budget <= 0 {
		return budget
	}
	if maxReconnects < 0 {
		maxReconnects = 0
	}
	return time.Duration(1+maxReconnects)*budget + stallBackoffSum(maxReconnects) + livenessGuardSlack
}

// LivenessGuardOptions 携带活性守卫的每模型兜底预算（2026-10-29 自模型
// 目录 config_json 下沉）：first_byte_timeout_sec / stall_timeout_sec /
// stall_max_attempts。优先级：ctx 注入预算（WithFirstByteRetryBudget /
// WithStallBudget，聊天/团队编排路径）> 本结构体字段 > 包默认值。
// 零值结构体 = 与治理前行为完全一致（stall 落包默认 90s/5，首字节维度无
// ctx 注入时不监控）——睡眠记忆固化等不注入 ctx 预算的辅助调用链由此
// 吃到目录行声明的预算，而不是静默跑包默认值。
type LivenessGuardOptions struct {
	// FirstByteTimeoutFallback 无 ctx 首字节预算注入时使用的首字节预算；
	// <=0 保持「无注入不监控首字节维度」旧语义。
	FirstByteTimeoutFallback time.Duration
	// StallTimeoutFallback 无 ctx stall 预算注入时使用的事件间隔预算；
	// <=0 落回 DefaultStallTimeout。
	StallTimeoutFallback time.Duration
	// StallMaxReconnectsFallback 无 ctx stall 预算注入时使用的重连上限；
	// <=0 落回 DefaultStallMaxReconnects。
	StallMaxReconnectsFallback int
}

// WrapModelWithLivenessGuard wraps inner with a full-stream liveness guard
// （2026-09-01 治理由「首字节单发重试」升级）：
//
//   - 首事件前：首字节预算（ctx 注入 > 每模型兜底；两者皆无则该维度不
//     监控——保持旧语义）。
//   - 首事件后：相邻事件间隔 stall 预算（ctx 注入 > 每模型兜底 > 包默认
//     90s/5 次）。
//     任何事件到达即重置计时器——有响应就不超时，流可合法跑任意久。
//   - 计时器触发 / 中段 stream_error：取消本 attempt（断开 HTTP）→ 指数
//     退避 → 重发同一 Request，最多重连 maxReconnects 次（默认 5）。
//   - 重连穷尽：流尾产出终态错误响应（ErrorTypeStreamError +
//     ObjectTypeError），走正常失败链，不再重试。
//   - 语义错误（非 stream_error）直接透传，不触发重连。
//   - 错误响应归一化：转发时 Error != nil 且 Object 为空则置
//     ObjectTypeError（框架 isTerminalAgentErrorEvent 的 Object 门，
//     团队 WithPropagateChildAgentErrors 生效的必要条件）。
//
// 为什么安全：工具调用在完整响应组装后才执行，stall 发生时该次响应的
// 工具尚未进入执行阶段，半成品零副作用；重连 = 重新生成，最终消息采用
// 替换语义（openai accumulator 每调用独立），落库 = 成功 attempt 的完整
// 聚合。
//
// 出库说明（2026-11-03）：原 W-1/W-2 代际标记（GenerationID="reconnect-N"，
// 供 llmflow ID 归一化切断旧 ID、v2 projector 截断重发段）依赖 fork 的
// model.Response.GenerationID 字段；上游 v1.11.2 无此载体，且 llmflow 的
// normalizeResponseIDs 会在流内强制归一 Response.ID（重连后新 attempt 的
// 帧被克隆回旧 ID），无法借用 ID 通道。改为应用层代际计数器
// （internal/streamgen）：重连决策时按框架 invocation Bump，projector 处理
// delta 时按 ev.InvocationID 读取当前代际标签，截断语义与 fork 等价
// （差异与竞态窗口见 streamgen 包注释）。
// 消费端首字节守卫总时限已按 FirstByteGuardWithRetry 重算，不会误杀重连。
func WrapModelWithLivenessGuard(inner trpcmodel.Model, providerType, modelName string, lg loggateway.Logger, opts ...LivenessGuardOptions) trpcmodel.Model {
	if inner == nil {
		return nil
	}
	base := &livenessGuardModel{
		inner:    inner,
		provider: providerType,
		model:    modelName,
		lg:       lg,
	}
	if len(opts) > 0 {
		base.opts = opts[0]
	}
	if _, ok := inner.(trpcmodel.IterModel); ok {
		return &livenessGuardIterModel{livenessGuardModel: base}
	}
	return base
}

type livenessGuardModel struct {
	inner    trpcmodel.Model
	provider string
	model    string
	lg       loggateway.Logger
	opts     LivenessGuardOptions
}

type livenessGuardIterModel struct {
	*livenessGuardModel
}

// firstByteBudget 按「ctx 注入 > 每模型兜底 > 0（该维度不监控，旧语义）」
// 解析本轮首字节预算。
func (m *livenessGuardModel) firstByteBudget(ctx context.Context) time.Duration {
	if d := firstByteRetryBudgetFromContext(ctx); d > 0 {
		return d
	}
	return m.opts.FirstByteTimeoutFallback
}

// stallPolicy 按「ctx 注入 > 每模型兜底 > 包默认值」解析本轮 stall 策略。
func (m *livenessGuardModel) stallPolicy(ctx context.Context) stallPolicy {
	p := stallPolicy{timeout: DefaultStallTimeout, maxReconnects: DefaultStallMaxReconnects}
	if m.opts.StallTimeoutFallback > 0 {
		p.timeout = m.opts.StallTimeoutFallback
	}
	if m.opts.StallMaxReconnectsFallback > 0 {
		p.maxReconnects = m.opts.StallMaxReconnectsFallback
	}
	if ctx != nil {
		if v, ok := ctx.Value(stallBudgetKey{}).(stallPolicy); ok {
			if v.timeout > 0 {
				p.timeout = v.timeout
			}
			if v.maxReconnectsSet || v.maxReconnects > 0 {
				p.maxReconnects = v.maxReconnects
			}
		}
	}
	return p
}

func (m *livenessGuardModel) Info() trpcmodel.Info {
	return m.inner.Info()
}

func (m *livenessGuardModel) GenerateContent(ctx context.Context, request *trpcmodel.Request) (<-chan *trpcmodel.Response, error) {
	return m.generateWithGuard(ctx, request)
}

func (m *livenessGuardIterModel) GenerateContentIter(ctx context.Context, request *trpcmodel.Request) (trpcmodel.Seq[*trpcmodel.Response], error) {
	ch, err := m.generateWithGuard(ctx, request)
	if err != nil {
		return nil, err
	}
	if ch == nil {
		return nil, ErrModelNilChannel
	}
	return func(yield func(*trpcmodel.Response) bool) {
		for resp := range ch {
			if !yield(resp) {
				// 消费者提前停止（框架出错/取消）：排空 ch，避免
				// generateWithGuard 的转发 goroutine 永远阻塞在 out<-。
				safego.Go(ctx, "liveness-guard-drain-abandoned", func() { drainResponseChannel(ch) })
				return
			}
		}
	}, nil
}

// callOnce performs one attempt, normalizing both model flavors into a
// channel so the deadline-select logic lives in exactly one place. When the
// inner model only offers the iterator form, a pump goroutine pulls the seq
// (the seq executes the HTTP request lazily on first pull, so the pump must
// start immediately — not after the deadline fires).
func (m *livenessGuardModel) callOnce(ctx context.Context, request *trpcmodel.Request) (<-chan *trpcmodel.Response, error) {
	if iter, ok := m.inner.(trpcmodel.IterModel); ok {
		seq, err := iter.GenerateContentIter(ctx, request)
		if err != nil {
			return nil, err
		}
		if seq == nil {
			return nil, ErrModelNilChannel
		}
		ch := make(chan *trpcmodel.Response, 16)
		safego.Go(ctx, "liveness-guard-iter-pump", func() {
			defer close(ch)
			seq(func(resp *trpcmodel.Response) bool {
				select {
				case ch <- resp:
					return true
				case <-ctx.Done():
					return false
				}
			})
		})
		return ch, nil
	}
	return m.inner.GenerateContent(ctx, request)
}

// generateWithGuard 首发 attempt 同步发起（保持 GenerateContent 的错误契约），
// 随后的首字节等待、stall 监控、重连循环全部在后台 goroutine 执行。
// 返回的 out 在任何终局（成功流尽 / 重连穷尽终态错误 / ctx 取消）都会关闭。
func (m *livenessGuardModel) generateWithGuard(ctx context.Context, request *trpcmodel.Request) (<-chan *trpcmodel.Response, error) {
	if ctx.Err() != nil {
		return m.callOnce(ctx, request)
	}
	fbBudget := m.firstByteBudget(ctx)
	policy := m.stallPolicy(ctx)

	attemptCtx, cancelAttempt := context.WithCancel(ctx)
	ch1, err := m.callOnce(attemptCtx, request)
	if err != nil {
		cancelAttempt()
		return nil, err
	}
	if ch1 == nil {
		cancelAttempt()
		return nil, ErrModelNilChannel
	}

	out := make(chan *trpcmodel.Response, 16)
	// 代际机制（streamgen）：本次调用的框架 invocation id 在调用入口解析
	// 一次（ctx 由 llmflow 传入，携带 agent.Invocation），重连时 Bump。
	invID := ""
	if inv, ok := trpcagent.InvocationFromContext(ctx); ok && inv != nil {
		invID = inv.InvocationID
	}
	safego.Go(ctx, "liveness-guard-forward", func() {
		defer close(out)
		m.forwardLoop(ctx, request, ch1, cancelAttempt, fbBudget, policy, invID, out)
	})
	return out, nil
}

// forwardLoop 是活性守卫主循环：转发当前 attempt 的事件流，监控活性；
// stall / stream_error 触发重连，直到成功流尽或重连穷尽。
// ch 与 cancelAttempt 属于当前 attempt（重连时整体替换）。
func (m *livenessGuardModel) forwardLoop(
	ctx context.Context,
	request *trpcmodel.Request,
	ch <-chan *trpcmodel.Response,
	cancelAttempt context.CancelFunc,
	fbBudget time.Duration,
	policy stallPolicy,
	invID string,
	out chan<- *trpcmodel.Response,
) {
	// 闭包捕获变量而非 defer 时求值：重连替换 cancelAttempt 后，
	// 退出时必须取消的是最新 attempt 的 ctx。
	defer func() { cancelAttempt() }()
	reconnects := 0
	gotFirstEvent := false
	for {
		// 活性计时器：首事件前用首字节预算（0 = 该维度不监控，仅靠 stall
		// 预算兜底首事件），首事件后用 stall 预算。nil channel 永不触发。
		var timer *time.Timer
		var timerC <-chan time.Time
		if d := m.activeBudget(fbBudget, policy, gotFirstEvent); d > 0 {
			timer = time.NewTimer(d)
			timerC = timer.C
		}
		select {
		case resp, ok := <-ch:
			if timer != nil {
				timer.Stop()
			}
			if !ok {
				// 本 attempt 流尽：正常收官。
				return
			}
			gotFirstEvent = true
			if isReconnectableStreamError(resp) && reconnects < policy.maxReconnects {
				// 中段 stream_error（连接健康类故障）：不转发半截错误，
				// 直接重连重新生成。
				if next, nextCancel, ok2 := m.reconnect(ctx, request, ch, cancelAttempt, reconnects, policy, invID, "stream_error"); ok2 {
					ch, cancelAttempt = next, nextCancel
					reconnects++
					gotFirstEvent = false
					continue
				}
				// If reconnect failed while ctx is still live, always emit an
				// explicit terminal error so downstream consumers do not persist
				// a silently truncated half-reply or empty step as status="ok".
				if ctx.Err() == nil {
					m.emitTerminalStallError(ctx, out, "stream_error_reconnect_failed", policy, reconnects+1)
				}
				return
			}
			if !forwardResponse(ctx, out, normalizeErrorObject(resp)) {
				safego.Go(context.Background(), "liveness-guard-drain", func() { drainResponseChannel(ch) })
				return
			}
		case <-timerC:
			// 活性超时：取消本 attempt（断开 HTTP），退避后重连。
			phase := "first_byte"
			if gotFirstEvent {
				phase = "stall"
			}
			if reconnects >= policy.maxReconnects {
				m.emitTerminalStallError(ctx, out, phase, policy, reconnects)
				safego.Go(context.Background(), "liveness-guard-drain", func() { drainResponseChannel(ch) })
				return
			}
			if next, nextCancel, ok := m.reconnect(ctx, request, ch, cancelAttempt, reconnects, policy, invID, phase); ok {
				ch, cancelAttempt = next, nextCancel
				reconnects++
				gotFirstEvent = false
				continue
			}
			// If reconnect failed while ctx is still live, always emit an
			// explicit terminal error response onto out so downstream consumers
			// do NOT persist a silently truncated or empty step as ok.
			if ctx.Err() == nil {
				m.emitTerminalStallError(ctx, out, phase+"_reconnect_failed", policy, reconnects+1)
			}
			return
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			// 用户取消/整轮超时优先于重连决策。
			safego.Go(context.Background(), "liveness-guard-drain", func() { drainResponseChannel(ch) })
			return
		}
	}
}

// activeBudget 返回当前阶段的活性预算：首事件前优先首字节预算（0 = 该
// 维度不监控，由 stall 预算兜底首事件）；首事件后一律 stall 预算。
func (m *livenessGuardModel) activeBudget(fbBudget time.Duration, policy stallPolicy, gotFirstEvent bool) time.Duration {
	if gotFirstEvent {
		return policy.timeout
	}
	if fbBudget > 0 {
		return fbBudget
	}
	return policy.timeout
}

// reconnect 取消当前 attempt、排空其 channel、按第 n+1 次重连退避，然后
// 发起新 attempt。返回 ok=false 表示终局已定（ctx 取消或重连发起失败，
// 失败已记日志，out 由 forwardLoop  defer 关闭，消费端守卫按首字节超时
// 判死整轮），调用方直接结束循环。
//
// 代际 Bump 在进入本函数（重连决策点）即执行而非退避后：决策后 forwardLoop
// 不再转发旧 attempt 的任何帧（旧 channel 被 drain 到黑洞），而 projector
// 侧是异步消费——越早 Bump，「决策前最后一帧被误读为新代际」的窗口越小
// （详见 internal/streamgen 包注释的竞态分析）。Bump 后退避期间 ctx 取消
// 导致重连未发起也无害：流随之终结，不再产生 delta。
func (m *livenessGuardModel) reconnect(
	ctx context.Context,
	request *trpcmodel.Request,
	ch <-chan *trpcmodel.Response,
	cancelAttempt context.CancelFunc,
	reconnects int,
	policy stallPolicy,
	invID string,
	reason string,
) (<-chan *trpcmodel.Response, context.CancelFunc, bool) {
	newGen := streamgen.Bump(invID)
	cancelAttempt()
	safego.Go(context.Background(), "liveness-guard-drain", func() { drainResponseChannel(ch) })
	// LLMFirstByteRetryTotal 语义随治理扩展为「活性重连总数」（首字节
	// 静默 + 流中段 stall + 中段 stream_error），metric 名保留以兼容
	// 既有 dashboard；区分维度看 provider.liveness_reconnect 日志 reason。
	metrics.LLMFirstByteRetryTotal.WithLabelValues(m.provider, m.model).Inc()
	if m.lg != nil {
		m.lg.Warn("LLM 流活性缺失，取消本次调用并重连",
			loggateway.StepID("provider.liveness_reconnect"),
			loggateway.Str("provider", m.provider),
			loggateway.Str("model", m.model),
			loggateway.Str("reason", reason),
			loggateway.Str("generation", newGen),
			loggateway.Str("invocation_id", invID),
			loggateway.Int("reconnect", reconnects+1),
			loggateway.Int("max_reconnects", policy.maxReconnects),
			loggateway.Str("stall_timeout", policy.timeout.String()))
	}
	backoff := stallBackoff(reconnects + 1)
	timer := time.NewTimer(backoff)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return nil, nil, false
	}
	attemptCtx, cancel := context.WithCancel(ctx)
	next, err := m.callOnce(attemptCtx, request)
	if err != nil {
		cancel()
		m.logReconnectFailure(err)
		return nil, nil, false
	}
	if next == nil {
		cancel()
		m.logReconnectFailure(ErrModelNilChannel)
		return nil, nil, false
	}
	return next, cancel, true
}

// emitTerminalStallError 在重连穷尽时向流尾产出终态错误响应（走正常失败链）。
func (m *livenessGuardModel) emitTerminalStallError(ctx context.Context, out chan<- *trpcmodel.Response, phase string, policy stallPolicy, reconnects int) {
	msg := fmt.Sprintf("llm stream liveness exhausted: phase=%s reconnects=%d/%d stall_timeout=%s",
		phase, reconnects, policy.maxReconnects, policy.timeout)
	if m.lg != nil {
		m.lg.Warn("LLM 流活性重连穷尽，判死",
			loggateway.StepID("provider.liveness_exhausted"),
			loggateway.Str("provider", m.provider),
			loggateway.Str("model", m.model),
			loggateway.Str("reason", msg))
	}
	resp := &trpcmodel.Response{
		Object: trpcmodel.ObjectTypeError,
		Done:   true,
		Error: &trpcmodel.ResponseError{
			Type:    trpcmodel.ErrorTypeStreamError,
			Message: msg,
		},
	}
	forwardResponse(ctx, out, resp)
}

// logReconnectFailure 记录重连发起失败；out 由 forwardLoop 的 defer close
// 关闭，消费端首字节守卫会按首字节超时判死整轮。
func (m *livenessGuardModel) logReconnectFailure(err error) {
	if m.lg != nil {
		m.lg.Warn("LLM 重连发起失败，放弃",
			loggateway.StepID("provider.liveness_reconnect_fail"),
			loggateway.Str("provider", m.provider),
			loggateway.Str("model", m.model),
			loggateway.Err(err))
	}
}

// isReconnectableStreamError 判定中段连接健康类错误（可重连）；语义错误
// （api_error/flow_error/billing 等）不可重连，直接透传。
func isReconnectableStreamError(resp *trpcmodel.Response) bool {
	return resp != nil && resp.Error != nil && resp.Error.Type == trpcmodel.ErrorTypeStreamError
}

// normalizeErrorObject 归一化错误响应：Error 非空而 Object 为空时置
// ObjectTypeError——框架 isTerminalAgentErrorEvent 的 Object 门要求
// Object == "error"，openai 适配器错误响应原生 Object 为空，不归一化则
// 团队 WithPropagateChildAgentErrors 对 stream_error 不生效。
func normalizeErrorObject(resp *trpcmodel.Response) *trpcmodel.Response {
	if resp != nil && resp.Error != nil && resp.Object == "" {
		resp.Object = trpcmodel.ObjectTypeError
	}
	return resp
}

// 代际标记（2026-11-03 恢复）：fork 的 stampGeneration 依赖
// model.Response.GenerationID 扩展字段，已随出库移除；等价能力由
// internal/streamgen 代际计数器提供（重连决策点在 reconnect() 内 Bump）。

// forwardResponse forwards one response, returning false when ctx is done.
func forwardResponse(ctx context.Context, out chan<- *trpcmodel.Response, resp *trpcmodel.Response) bool {
	select {
	case <-ctx.Done():
		return false
	case out <- resp:
		return true
	}
}
