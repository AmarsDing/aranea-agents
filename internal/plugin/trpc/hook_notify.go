package plugintrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/hook"
	"aranea-agents/internal/conf"
	"aranea-agents/internal/event"
	"aranea-agents/internal/event/contract"
	arametrics "aranea-agents/internal/metrics"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/outboundwebhook"
	"aranea-agents/pkg/safego"
	"aranea-agents/pkg/webhookurl"

	"github.com/google/uuid"
)

// HookNotifier queues and delivers Hook notify webhooks.
// TECH-DEBT(BR1): HookNotifier 在 safego.Go 回调中直接调用 repo 写库，
// 未经过 EventBus 统一管道。当前已通过 safego.Go 异步化不阻塞回调热路径，
// 但应迁移到 EventBus + consumer 模式以保持架构一致性。
// 迁移时需确保 hook delivery 的重试语义和错误处理不变。

type HookNotifier struct {
	repo     biz.HookDeliveryRepo
	lg       loggateway.Logger
	hookConf conf.RuntimeHookConfig
	// monitorBus 流程日志总线；nil 时终态失败仅经发射器写进程日志，不发布事件。
	monitorBus contract.MonitorBus
}

// NewHookNotifier creates a HookNotifier. // WIRE: needs *conf.Runtime
func NewHookNotifier(runtimeConf *conf.Runtime, repo biz.HookDeliveryRepo, lg loggateway.Logger, bus contract.MonitorBus) *HookNotifier {
	return &HookNotifier{repo: repo, lg: lg, hookConf: runtimeConf.HookConfig(), monitorBus: bus}
}

// SetMonitorBus 注入/更新流程日志总线（装配层顺序无关性保障；nil = 仅进程日志）。
func (n *HookNotifier) SetMonitorBus(bus contract.MonitorBus) {
	if n == nil {
		return
	}
	n.monitorBus = bus
}

// EnqueueNotify schedules a webhook delivery. Synchronous validation/marshal errors are returned;
// durable enqueue and HTTP delivery run asynchronously via safego.
func (n *HookNotifier) EnqueueNotify(ctx context.Context, rh biz.ResolvedHook, payload map[string]any) error {
	url := strings.TrimSpace(rh.Rule.Action.WebhookURL)
	if url == "" {
		return apierror.BadRequest(apierror.DomainHook, "webhook_url required for notify action")
	}
	if err := webhookurl.ValidateNotifyURL(url); err != nil {
		return apierror.BadRequest(apierror.DomainHook, err.Error())
	}
	opts := biz.ParseHookNotifyOptions(rh.Rule.Action)
	body, err := json.Marshal(payload)
	if err != nil {
		return apierror.Internal(apierror.DomainHook, "notify payload marshal failed")
	}

	if n == nil || n.repo == nil {
		safego.Go(ctx, "hook.notify."+rh.Hook.Key, func() {
			if err := deliverHookWebhook(context.Background(), url, body, opts.WebhookSecret, opts.TimeoutSec); err != nil {
				getHookLogger().Warn("hook.notify: fire-and-forget delivery failed", "hook", rh.Hook.Key, "error", err)
			}
		})
		return nil
	}

	d := biz.HookDelivery{
		ID:             uuid.NewString(),
		HookKey:        rh.Hook.Key,
		HookID:         rh.Hook.ID,
		WebhookURL:     url,
		WebhookSecret:  opts.WebhookSecret,
		PayloadJSON:    string(body),
		Status:         biz.HookDeliveryPending,
		MaxAttempts:    opts.MaxAttempts,
		IdempotencyKey: hook.DeliveryIdempotencyKey(rh.Hook.ID, payload),
		CreatedAt:      time.Now().UTC().Format(time.RFC3339),
		UpdatedAt:      time.Now().UTC().Format(time.RFC3339),
	}
	safego.Go(ctx, "hook.notify.enqueue."+rh.Hook.Key, func() {
		maxAttempts := opts.MaxAttempts
		if maxAttempts <= 0 {
			maxAttempts = int(n.hookConf.DefaultMaxAttempts)
		}
		maxRetryDuration := calcMaxRetryDuration(maxAttempts, opts.TimeoutSec, n.hookConf.RetryBackoffBase)
		bg, cancel := context.WithTimeout(context.Background(), maxRetryDuration)
		defer cancel()
		inserted, err := n.repo.Insert(bg, d)
		if err != nil {
			// B-06 fix: do NOT fallback to synchronous HTTP delivery in the
			// callback hot path. Log the enqueue failure and let the
			// HookDeliveryRetryWorker pick it up on the next cycle.
			getHookLogger().Warn("hook.notify: enqueue failed; will be retried by delivery worker",
				"hook", rh.Hook.Key, "error", err)
			return
		}
		if !inserted {
			getHookLogger().Info("hook.notify: duplicate delivery suppressed by idempotency key",
				"hook", rh.Hook.Key, "idempotency_key", d.IdempotencyKey)
			return
		}
		n.processDelivery(bg, d, opts.TimeoutSec)
	})
	return nil
}

// calcMaxRetryDuration bounds the total wall-clock budget for maxAttempts HTTP
// attempts (each up to timeoutSec) plus linear backoff (1+2+...+(maxAttempts-1))
// * backoffBase and a 5s persistence buffer.
func calcMaxRetryDuration(maxAttempts, timeoutSec int, backoffBase time.Duration) time.Duration {
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	if timeoutSec <= 0 {
		timeoutSec = 8
	}
	backoffSteps := maxAttempts * (maxAttempts - 1) / 2
	return time.Duration(backoffSteps)*backoffBase + time.Duration(maxAttempts*timeoutSec)*time.Second + 5*time.Second
}

// processDelivery attempts delivery starting from attempt number 1.
// For retries after crash recovery use processDeliveryFrom with startAttempt=d.AttemptCount+1.
func (n *HookNotifier) processDelivery(ctx context.Context, d biz.HookDelivery, timeoutSec int) {
	n.processDeliveryFrom(ctx, d, timeoutSec, 1)
}

// processDeliveryFrom runs delivery attempts from startAttempt up to d.MaxAttempts.
// Callers must ensure startAttempt > 0 and that the DB attempt_count has already
// been advanced to startAttempt-1 (e.g. via TryClaimForRetry) before calling.
func (n *HookNotifier) processDeliveryFrom(ctx context.Context, d biz.HookDelivery, timeoutSec, startAttempt int) {
	if n == nil || n.repo == nil {
		return
	}
	max := d.MaxAttempts
	if max <= 0 {
		max = int(n.hookConf.DefaultMaxAttempts)
	}
	if startAttempt <= 0 {
		startAttempt = 1
	}
	if startAttempt > max {
		// All attempts already consumed — mark failed and return.
		if err := n.repo.UpdateResult(ctx, d.ID, biz.HookDeliveryFailed, max, "max attempts reached"); err != nil {
			n.lg.Warn("hook.notify: UpdateResult failed",
				loggateway.StepID("plugin.hook.update_result_fail"),
				loggateway.Str("id", d.ID),
				loggateway.Err(err))
		}
		n.emitDeliveryFailedFlow(ctx, d, max, "max attempts reached")
		return
	}

	var lastErr string
	for attempt := startAttempt; attempt <= max; attempt++ {
		if ctx.Err() != nil {
			return
		}
		err := deliverHookWebhook(ctx, d.WebhookURL, []byte(d.PayloadJSON), d.WebhookSecret, timeoutSec)
		if err == nil {
			if uerr := n.repo.UpdateResult(ctx, d.ID, biz.HookDeliverySuccess, attempt, ""); uerr != nil {
				n.lg.Warn("hook.notify: UpdateResult(success) failed",
					loggateway.StepID("plugin.hook.update_result_fail"),
					loggateway.Str("id", d.ID),
					loggateway.Err(uerr))
			}
			return
		}
		lastErr = err.Error()
		if uerr := n.repo.UpdateResult(ctx, d.ID, biz.HookDeliveryPending, attempt, lastErr); uerr != nil {
			n.lg.Warn("hook.notify: UpdateResult(pending) failed",
				loggateway.StepID("plugin.hook.update_result_fail"),
				loggateway.Str("id", d.ID),
				loggateway.Int("attempt", attempt),
				loggateway.Err(uerr))
		}
		if attempt < max {
			select {
			case <-time.After(time.Duration(attempt) * n.hookConf.RetryBackoffBase):
			case <-ctx.Done():
				return
			}
		}
	}
	if uerr := n.repo.UpdateResult(ctx, d.ID, biz.HookDeliveryFailed, max, lastErr); uerr != nil {
		n.lg.Warn("hook.notify: UpdateResult(failed) failed",
			loggateway.StepID("plugin.hook.update_result_fail"),
			loggateway.Str("id", d.ID),
			loggateway.Err(uerr))
	}
	arametrics.PluginInvokeTotal.WithLabelValues("hook:"+d.HookKey, "notify", "delivery_failed").Inc()
	n.emitDeliveryFailedFlow(ctx, d, max, lastErr)
}

// emitDeliveryFailedFlow 在 Hook 投递重试耗尽（终态失败）时发射系统域流程日志。
// monitorBus 为 nil 时发射器仅写进程日志，不发布总线事件（nil-safe）。
// extra 不含 webhook URL / secret / payload，避免泄露凭据。
func (n *HookNotifier) emitDeliveryFailedFlow(ctx context.Context, d biz.HookDelivery, attempts int, lastErr string) {
	if n == nil {
		return
	}
	flow := event.NewTraceEmitterForRun(event.TraceEmitterOpts{
		Ctx:    ctx,
		Domain: event.TraceDomainSystem,
		LG:     n.lg,
		Infra:  event.NewInfraFromBus(n.monitorBus),
	})
	flow.LogError("system.hook.delivery_failed", "Hook 投递重试耗尽",
		event.P("delivery_id", d.ID),
		event.P("hook_key", d.HookKey),
		event.P("attempts", attempts),
		event.P("error", lastErr),
	)
}

func deliverHookWebhook(ctx context.Context, url string, body []byte, secret string, timeoutSec int) error {
	if err := webhookurl.ValidateNotifyURL(url); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if timeoutSec <= 0 {
		timeoutSec = 8
	}
	client := webhookurl.NewOutboundHTTPClient(time.Duration(timeoutSec) * time.Second)
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	outboundwebhook.AddSignatureHeaders(req, secret, body)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return apierror.Internal(apierror.DomainHook, fmt.Sprintf("webhook HTTP %d", resp.StatusCode))
	}
	return nil
}
