// rest-poll / webhook-recv 单测(移植自 ceo-dashboard/internal/adapter/adapter_test.go)。
// 移植差异:SQLite 直开 → storetest 基建(内存唯一命名 / 文件 WAL);存储调用穿 ctx。
package adapter

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aranea-agents/internal/biz/ceoboard/store"
)

// rest-poll:成功解析 items;连续失败达到阈值后断路,断路期间不再请求源。
func TestPoller_BreakerOpens(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	p := NewPoller(PollerConfig{QPSPerHost: 1000, Timeout: time.Second, FailThreshold: 3, OpenDuration: time.Hour})
	for i := 0; i < 5; i++ {
		p.PollOnce(context.Background(), "k", "GET", srv.URL)
	}
	st := p.Lookup("k")
	if st.FailCount < 3 {
		t.Fatalf("FailCount=%d", st.FailCount)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("断路后仍在请求源: calls=%d, 期望 3", got)
	}
	if !st.CircuitOpen(time.Now()) {
		t.Fatal("断路器应断开")
	}
}

// rest-poll:成功时归一 items 并记录 last_ok_at。
func TestPoller_SuccessExtractsItems(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"items":[{"state":"queued"},{"state":"done"}],"total":2}`)
	}))
	defer srv.Close()
	p := NewPoller(PollerConfig{QPSPerHost: 1000, Timeout: time.Second})
	p.PollOnce(context.Background(), "k", "GET", srv.URL)
	st := p.Lookup("k")
	if st == nil || st.LastOKAt.IsZero() {
		t.Fatal("未记录成功")
	}
	if len(st.Items) != 2 {
		t.Fatalf("items=%v", st.Items)
	}
}

// rest-poll:items 归一的三种形状(顶层数组 / 单对象包一层 / 非法 JSON)。
func TestPoller_ExtractItemsShapes(t *testing.T) {
	cases := []struct {
		body string
		want int
	}{
		{`[{"a":1},{"a":2},{"a":3}]`, 3}, // 顶层数组
		{`{"state":"queued"}`, 1},        // 单对象包一层
		{`{"items":[{"a":1}]}`, 1},       // items 包装
		{`{not json`, 0},                 // 非法 JSON → nil
	}
	for i, c := range cases {
		if got := len(extractItems([]byte(c.body))); got != c.want {
			t.Fatalf("case %d: len=%d 期望 %d", i, got, c.want)
		}
	}
}

// webhook-recv:幂等键去重;重复投递不计数。
func TestWebhookReceiver_Dedupe(t *testing.T) {
	ctx := context.Background()
	r := NewWebhookReceiver(openTestStore(t), "")
	body := []byte(`{"schema_version":"1","event":"opportunity.created","opportunity":{"id":"o-1","title":"t","status":"open"}}`)
	h := make(http.Header)
	h.Set("Idempotency-Key", "key-1")

	ev1 := r.Ingest(ctx, "aranea", h, body)
	if ev1.Deduped {
		t.Fatal("首次不应判重")
	}
	ev2 := r.Ingest(ctx, "aranea", h, body)
	if !ev2.Deduped {
		t.Fatal("重复投递应判重")
	}
	if n := r.CountSince(ctx, "aranea", "opportunity.", time.Now().Add(-time.Hour)); n != 1 {
		t.Fatalf("CountSince=%d, 期望 1", n)
	}
	if n := r.CountSince(ctx, "aranea", "", time.Now().Add(-time.Hour)); n != 1 {
		t.Fatalf("CountSince(all)=%d, 期望 1", n)
	}
}

// webhook-recv:共享密钥校验。
func TestWebhookReceiver_Auth(t *testing.T) {
	r := NewWebhookReceiver(openTestStore(t), "secret")
	h := r.Handler("aranea")
	req := httptest.NewRequest(http.MethodPost, "/v1/ceoboard/webhooks/aranea", nil)
	rec := httptest.NewRecorder()
	h(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("无密钥应 401,实际 %d", rec.Code)
	}
	req2 := httptest.NewRequest(http.MethodPost, "/v1/ceoboard/webhooks/aranea", nil)
	req2.Header.Set("X-CEO-Key", "secret")
	rec2 := httptest.NewRecorder()
	h(rec2, req2)
	if rec2.Code != http.StatusAccepted {
		t.Fatalf("带密钥应 202,实际 %d", rec2.Code)
	}
}

func TestWebhookReceiver_EmptyKeyFailsClosedByDefault(t *testing.T) {
	r := NewWebhookReceiver(openTestStore(t), "")
	req := httptest.NewRequest(http.MethodPost, "/v1/ceoboard/webhooks/aranea", nil)
	rec := httptest.NewRecorder()
	r.Handler("aranea").ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("未配置密钥默认应 fail-closed 返回 403,实际 %d", rec.Code)
	}

	// 显式 dev-bypass 放行后允许通过。
	r.SetAllowEmptyKey(true)
	req2 := httptest.NewRequest(http.MethodPost, "/v1/ceoboard/webhooks/aranea", nil)
	rec2 := httptest.NewRecorder()
	r.Handler("aranea").ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusAccepted {
		t.Fatalf("显式 SetAllowEmptyKey(true) 后应 202,实际 %d", rec2.Code)
	}
}

// 核心证据:重启(换库连接)后幂等去重仍成立,数据不丢。
func TestWebhookReceiver_PersistsAcrossRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "wh.db")
	st1, db1 := openFileStore(t, path)
	r1 := NewWebhookReceiver(st1, "")
	body := []byte(`{"event":"opportunity.created","opportunity":{"id":"o-9","status":"open"}}`)
	h := make(http.Header)
	h.Set("Idempotency-Key", "restart-key")
	r1.Ingest(ctx, "aranea", h, body)
	if err := db1.Close(); err != nil { // "重启":关闭旧连接
		t.Fatal(err)
	}

	st2, _ := openFileStore(t, path)
	r2 := NewWebhookReceiver(st2, "")
	ev := r2.Ingest(ctx, "aranea", h, body)
	if !ev.Deduped {
		t.Fatal("重启后重复投递仍应判重")
	}
	if n := r2.CountSince(ctx, "aranea", "", time.Now().Add(-time.Hour)); n != 1 {
		t.Fatalf("重启后投递计数应为 1,实际 %d", n)
	}
}

// 处理失败(非法 JSON)进死信;重放时载荷仍非法则拒绝标记已重放;
// 当死信对应历史投递为 failed 且载荷合法时,允许升级为 ok 并标记已重放;
// 对已 ok 投递重放保持幂等去重;重复/并发/非 webhook 类型重放均准确拒绝。
func TestWebhookReceiver_DeadLetterReplay(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	r := NewWebhookReceiver(st, "")
	bad := []byte(`{not json`)
	ev := r.Ingest(ctx, "aranea", make(http.Header), bad)
	if ev.Status != "failed" {
		t.Fatalf("非法 JSON 应 failed,实际 %s", ev.Status)
	}
	dls, err := st.ListDeadLetters(ctx, 10)
	if err != nil || len(dls) != 1 {
		t.Fatalf("应产生 1 条死信,实际 %d err=%v", len(dls), err)
	}
	if dls[0].Kind != "webhook-process" || dls[0].Source != "aranea" {
		t.Fatalf("死信字段错误: %+v", dls[0])
	}
	// 1. 重放非法载荷: 必须返回 ErrDeadLetterReplayFailed，且绝不标记 replayed_at。
	if _, err := r.ReplayDeadLetter(ctx, dls[0].ID); !errors.Is(err, ErrDeadLetterReplayFailed) {
		t.Fatalf("非法载荷重放应返回 ErrDeadLetterReplayFailed, 实际 %v", err)
	}
	if n := r.CountSince(ctx, "aranea", "", time.Now().Add(-time.Hour)); n != 0 {
		t.Fatalf("failed 投递不计入成功数,实际 %d", n)
	}
	dl, _ := st.GetDeadLetter(ctx, dls[0].ID)
	if dl.ReplayedAt != nil {
		t.Fatal("处理失败的重放不得标记 replayed_at")
	}

	// 2. 存在历史 failed 投递行 + 有效载荷的 webhook-process 死信: 重放应原地升级为 ok 且 Deduped=false。
	if _, err := st.InsertDelivery(ctx, &store.Delivery{
		Key: "retry-key-1", Source: "aranea", At: time.Now().Add(-time.Minute),
		Status: "failed", Error: "transient failure", Fields: "{}",
	}); err != nil {
		t.Fatal(err)
	}
	validBody := `{"event":"opportunity.created","opportunity":{"id":"o-retry","status":"open"}}`
	dlRetryID, err := st.AddDeadLetter(ctx, "webhook-process", "aranea", "retry-key-1", validBody, "transient failure")
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := r.ReplayDeadLetter(ctx, dlRetryID)
	if err != nil {
		t.Fatalf("合法载荷重放历史 failed 投递应成功: %v", err)
	}
	if replayed.Deduped {
		t.Fatal("升级历史 failed 投递不应视为 deduped")
	}
	if replayed.Status != "ok" || replayed.Event != "opportunity.created" {
		t.Fatalf("重放结果不符: %+v", replayed)
	}
	if n := r.CountSince(ctx, "aranea", "opportunity.", time.Now().Add(-time.Hour)); n != 1 {
		t.Fatalf("升级后成功投递计数应为 1,实际 %d", n)
	}
	dlAfter, _ := st.GetDeadLetter(ctx, dlRetryID)
	if dlAfter.ReplayedAt == nil {
		t.Fatal("重放成功后应标记 replayed_at")
	}
	// 重复重放已标记死信应返回 ErrDeadLetterAlreadyReplayed。
	if _, err := r.ReplayDeadLetter(ctx, dlRetryID); !errors.Is(err, ErrDeadLetterAlreadyReplayed) {
		t.Fatalf("重复重放应返回 ErrDeadLetterAlreadyReplayed, 实际 %v", err)
	}

	// 3. 已有 status='ok' 投递行时重放同类死信: 保持幂等去重 (Deduped=true), 计数仍为 1。
	dlDupID, err := st.AddDeadLetter(ctx, "webhook-receive", "aranea", "retry-key-1", validBody, "late duplicate")
	if err != nil {
		t.Fatal(err)
	}
	replayedDup, err := r.ReplayDeadLetter(ctx, dlDupID)
	if err != nil {
		t.Fatalf("已 ok 投递的死信重放应幂等成功: %v", err)
	}
	if !replayedDup.Deduped {
		t.Fatal("已 ok 投递重放应命中去重 (Deduped=true)")
	}
	if n := r.CountSince(ctx, "aranea", "opportunity.", time.Now().Add(-time.Hour)); n != 1 {
		t.Fatalf("去重后成功投递计数仍应为 1,实际 %d", n)
	}

	// 4. 非 webhook 类型死信 (如 nats-decode) 应返回 ErrDeadLetterUnsupportedKind，不标记已重放。
	natsDLID, err := st.AddDeadLetter(ctx, "nats-decode", "hcf", "evt-nats-1", `{"a":1}`, "decode failed")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReplayDeadLetter(ctx, natsDLID); !errors.Is(err, ErrDeadLetterUnsupportedKind) {
		t.Fatalf("非 webhook 死信应返回 ErrDeadLetterUnsupportedKind, 实际 %v", err)
	}
	natsDL, _ := st.GetDeadLetter(ctx, natsDLID)
	if natsDL.ReplayedAt != nil {
		t.Fatal("不支持类型的死信不得标记 replayed_at")
	}

	// 5. 不存在的死信返回 ErrDeadLetterNotFound。
	if _, err := r.ReplayDeadLetter(ctx, 999999); !errors.Is(err, ErrDeadLetterNotFound) {
		t.Fatalf("不存在的死信应返回 ErrDeadLetterNotFound, 实际 %v", err)
	}
}

// 并发双重重放防护: 同一死信同时并发重放(单实例内与双实例跨库)最多只能成功一次，
// 其余并发调用必须返回 ErrDeadLetterAlreadyReplayed。
func TestWebhookReceiver_ReplayDeadLetterConcurrent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "replay-race.db")
	st1, db1 := openFileStore(t, path)
	st2, db2 := openFileStore(t, path)
	t.Cleanup(func() { db1.Close(); db2.Close() })

	r1 := NewWebhookReceiver(st1, "")
	r2 := NewWebhookReceiver(st2, "")

	const rounds = 20
	for i := 0; i < rounds; i++ {
		key := fmt.Sprintf("race-dl-%d", i)
		body := fmt.Sprintf(`{"event":"opportunity.created","event_id":"%s","opportunity":{"id":"o-%d"}}`, key, i)
		id, err := st1.AddDeadLetter(ctx, "webhook-process", "aranea", key, body, "transient")
		if err != nil {
			t.Fatal(err)
		}
		const workers = 6
		var okCnt, conflictCnt atomic.Int32
		var mu sync.Mutex
		var otherErrs []error
		start := make(chan struct{})
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			rec := r1
			if w%2 == 1 {
				rec = r2
			}
			go func(receiver *WebhookReceiver) {
				defer wg.Done()
				<-start
				_, rerr := receiver.ReplayDeadLetter(ctx, id)
				switch {
				case rerr == nil:
					okCnt.Add(1)
				case errors.Is(rerr, ErrDeadLetterAlreadyReplayed):
					conflictCnt.Add(1)
				default:
					mu.Lock()
					otherErrs = append(otherErrs, rerr)
					mu.Unlock()
				}
			}(rec)
		}
		close(start)
		wg.Wait()
		if len(otherErrs) > 0 {
			t.Fatalf("round %d 出现非预期错误: %v", i, otherErrs)
		}
		if okCnt.Load() != 1 || conflictCnt.Load() != workers-1 {
			t.Fatalf("round %d 并发重放应恰好 1 次成功 %d 次冲突, 实际 ok=%d conflict=%d",
				i, workers-1, okCnt.Load(), conflictCnt.Load())
		}
	}
	if n := r1.CountSince(ctx, "aranea", "opportunity.", time.Now().Add(-time.Hour)); n != rounds {
		t.Fatalf("成功投递数应为 %d, 实际 %d", rounds, n)
	}
}
