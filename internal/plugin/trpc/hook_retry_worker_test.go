package plugintrpc

import (
	"context"
	"sync"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/conf"
	"aranea-agents/pkg/loggateway"
)

// blockingStaleRepo 让 retryStale 卡在 ListStalePending 内，模拟 N-B3 的
// 「Stop 时 worker 正在长查询」窗口。
type blockingStaleRepo struct {
	enteredOnce sync.Once
	entered     chan struct{}
	release     chan struct{}
}

func newBlockingStaleRepo() *blockingStaleRepo {
	return &blockingStaleRepo{entered: make(chan struct{}), release: make(chan struct{})}
}

func (r *blockingStaleRepo) Insert(context.Context, biz.HookDelivery) (bool, error) { return true, nil }
func (r *blockingStaleRepo) UpdateResult(context.Context, string, biz.HookDeliveryStatus, int, string) error {
	return nil
}
func (r *blockingStaleRepo) List(context.Context, biz.HookDeliveryQuery) (biz.HookDeliveryListResult, error) {
	return biz.HookDeliveryListResult{}, nil
}
func (r *blockingStaleRepo) ListStalePending(ctx context.Context, _ time.Time, _ int) ([]biz.HookDelivery, error) {
	r.enteredOnce.Do(func() { close(r.entered) })
	select {
	case <-r.release:
		return nil, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (r *blockingStaleRepo) TryClaimForRetry(context.Context, string, int) (bool, error) {
	return false, nil
}

func fastHookRuntimeConf() *conf.Runtime {
	return &conf.Runtime{Hook: &conf.Runtime_Hook{
		RetryPollIntervalMs: 10,
		RetryQueryTimeoutMs: 5000,
		RetryStaleAfterMs:   0,
		RetryBatchSize:      5,
	}}
}

// N-B3 回归：Stop 在 retryStale 进行中被调用时信号不得丢失，loop 必须退出。
// 旧实现（无缓冲 channel + 非阻塞发送）在此场景必丢信号，本测试会超时失败。
func TestHookDeliveryRetryWorker_StopDuringRetryExits(t *testing.T) {
	repo := newBlockingStaleRepo()
	w := NewHookDeliveryRetryWorker(fastHookRuntimeConf(), repo, nil, loggateway.NewNoop())
	w.Start()
	select {
	case <-repo.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not enter retryStale in time")
	}
	// retryStale 正卡在 ListStalePending —— 旧实现这里 Stop 信号必丢。
	w.Stop()
	close(repo.release)
	if !w.Wait(2 * time.Second) {
		t.Fatal("worker loop did not exit after Stop during retryStale (signal lost)")
	}
	// 幂等：重复 Stop / Stop(nil) 不得 panic 或阻塞。
	w.Stop()
	var nilWorker *HookDeliveryRetryWorker
	nilWorker.Stop()
	if !nilWorker.Wait(time.Second) {
		t.Fatal("nil worker Wait should return true")
	}
}

// Wait 对从未 Start 的 worker 必须立即返回（Runtime.Close 路径）。
func TestHookDeliveryRetryWorker_WaitNeverStarted(t *testing.T) {
	w := NewHookDeliveryRetryWorker(fastHookRuntimeConf(), newBlockingStaleRepo(), nil, loggateway.NewNoop())
	if !w.Wait(50 * time.Millisecond) {
		t.Fatal("Wait on never-started worker must return immediately")
	}
}

type claimRecordingRepo struct {
	mu      sync.Mutex
	claimed bool
	results []struct {
		status       biz.HookDeliveryStatus
		attemptCount int
		lastErr      string
	}
}

func (r *claimRecordingRepo) Insert(context.Context, biz.HookDelivery) (bool, error) { return true, nil }
func (r *claimRecordingRepo) List(context.Context, biz.HookDeliveryQuery) (biz.HookDeliveryListResult, error) {
	return biz.HookDeliveryListResult{}, nil
}
func (r *claimRecordingRepo) ListStalePending(context.Context, time.Time, int) ([]biz.HookDelivery, error) {
	return nil, nil
}
func (r *claimRecordingRepo) TryClaimForRetry(context.Context, string, int) (bool, error) {
	r.mu.Lock()
	r.claimed = true
	r.mu.Unlock()
	return true, nil
}
func (r *claimRecordingRepo) UpdateResult(_ context.Context, _ string, status biz.HookDeliveryStatus, attemptCount int, lastErr string) error {
	r.mu.Lock()
	r.results = append(r.results, struct {
		status       biz.HookDeliveryStatus
		attemptCount int
		lastErr      string
	}{status: status, attemptCount: attemptCount, lastErr: lastErr})
	r.mu.Unlock()
	return nil
}

// 回归：当 AttemptCount == MaxAttempts-1（还剩最后一次重试机会）时，TryClaimForRetry
// 抢占第 MaxAttempts 次尝试，retryOne 必须传入 startAttempt=d.AttemptCount+1 执行该次
// 投递，不得因 +2 越界而跳过最后一次投递直接报 "max attempts reached"。
func TestHookDeliveryRetryWorker_FinalAttemptIsNotSkipped(t *testing.T) {
	repo := &claimRecordingRepo{}
	notifier := NewHookNotifier(fastHookRuntimeConf(), repo, loggateway.NewNoop(), nil)
	w := NewHookDeliveryRetryWorker(fastHookRuntimeConf(), repo, notifier, loggateway.NewNoop())

	// 使用私网地址让 deliverHookWebhook 立即确定性失败，不触发外网请求。
	w.retryOne(biz.HookDelivery{
		ID:           "del-final",
		HookKey:      "hk-1",
		WebhookURL:   "http://127.0.0.1/blocked",
		PayloadJSON:  `{}`,
		Status:       biz.HookDeliveryPending,
		AttemptCount: 2,
		MaxAttempts:  3,
	})

	repo.mu.Lock()
	defer repo.mu.Unlock()
	if !repo.claimed {
		t.Fatal("expected TryClaimForRetry to be called")
	}
	if len(repo.results) < 2 {
		t.Fatalf("expected HTTP attempt to execute (pending + failed updates), got %+v", repo.results)
	}
	last := repo.results[len(repo.results)-1]
	if last.status != biz.HookDeliveryFailed || last.attemptCount != 3 {
		t.Fatalf("final result = %+v, want failed at attempt 3", last)
	}
	if last.lastErr == "max attempts reached" {
		t.Fatalf("final retry attempt was skipped instead of executed: lastErr=%q", last.lastErr)
	}
}
