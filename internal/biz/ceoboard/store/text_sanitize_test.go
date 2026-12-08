// 文本消毒与毒消息治理(评审 2026-11-09 H3):
//   - PG TEXT 列拒收非法 UTF-8 与 NUL(SQLSTATE 22021),消毒在写入边界统一
//     完成(事件/死信),消毒后同一原始键恒映射到同一建库键;
//   - 消毒后仍被拒收的持久性数据错误(SQLSTATE class 22)判为毒记录:spool
//     导入时单条隔离进 <段>.poison 后继续,不头阻塞整段。
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/lib/pq"
)

func TestSanitizeText(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"普通英文", "abcXYZ123", "abcXYZ123"},
		{"中文原样", "事件·信号·对账", "事件·信号·对账"},
		{"空串", "", ""},
		{"NUL 替换", "a\x00b", "a�b"},
		{"非法 UTF-8 替换", "a\xff\xf0b", "a�b"},
		{"混合污染", "\x00中\xff文\x00", "�中�文�"},
		{"多字节合法序列不拆", "日本語—ok", "日本語—ok"},
	}
	for _, c := range cases {
		if got := sanitizeText(c.in); got != c.want {
			t.Fatalf("%s: sanitizeText(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// 事件落库:消毒后的 uid 可检索;payload 无 NUL/非法 UTF-8,消毒形态入库。
func TestInsertEventSanitizes(t *testing.T) {
	st := openTest(t)
	rawUID := "u\x00id\xff"
	ev := testEvent(rawUID)
	ev.Payload = "p\x00a\xffy"
	inserted, err := st.InsertEvent(context.Background(), ev)
	if err != nil {
		t.Fatalf("消毒后落库不应失败: %v", err)
	}
	if !inserted {
		t.Fatal("首次写入应为新插入")
	}
	stored, err := st.GetEvent(context.Background(), sanitizeText(rawUID))
	if err != nil {
		t.Fatalf("消毒 uid 应可检索: %v", err)
	}
	if stored.Payload != sanitizeText("p\x00a\xffy") {
		t.Fatalf("payload 应为消毒形态,实际 %q", stored.Payload)
	}
	if strings.IndexByte(stored.Payload, 0) >= 0 {
		t.Fatal("payload 不应含 NUL")
	}
	if strings.Contains(stored.Payload, "�") == false {
		t.Fatal("污染字节应替换为 U+FFFD")
	}
}

// 死信查重键先消毒再比对:同一原始 refKey 的两次重试幂等返回同一 id
// (消毒前写/查键不一致会让每次都插新行)。
func TestAddDeadLetterSanitizedDedup(t *testing.T) {
	st := openTest(t)
	refKey := "rk\x00\xff"
	id1, err := st.AddDeadLetter(context.Background(), "webhook", "hcf", refKey, "p\x01", "r\x00")
	if err != nil {
		t.Fatal(err)
	}
	id2, err := st.AddDeadLetter(context.Background(), "webhook", "hcf", refKey, "p\x01", "r\x00")
	if err != nil {
		t.Fatal(err)
	}
	if id1 != id2 {
		t.Fatalf("同一原始 refKey 消毒后应幂等同 id,实际 %d / %d", id1, id2)
	}
	// 显式消毒形态的键也应命中同一行(键一致性)。
	id3, err := st.AddDeadLetter(context.Background(), "webhook", "hcf", sanitizeText(refKey), "p", "r")
	if err != nil {
		t.Fatal(err)
	}
	if id3 != id1 {
		t.Fatalf("消毒形态键应命中同一死信,实际 %d / %d", id3, id1)
	}
}

func TestIsPoisonDataErr(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"22021 非法 UTF-8", &pq.Error{Code: "22021"}, true},
		{"22001 值超长", &pq.Error{Code: "22001"}, true},
		{"23505 唯一冲突非数据异常", &pq.Error{Code: "23505"}, false},
		{"08006 连接类非数据异常", &pq.Error{Code: "08006"}, false},
		{"包装后仍可识别", fmt.Errorf("事件落库: %w", &pq.Error{Code: "22012"}), true},
		{"普通错误", errors.New("boom"), false},
		{"nil", nil, false},
	}
	for _, c := range cases {
		if got := isPoisonDataErr(c.err); got != c.want {
			t.Fatalf("%s: isPoisonDataErr = %v, want %v", c.name, got, c.want)
		}
	}
}

// 毒记录隔离:append 语义(JSONL,0600),可解析回原记录。
func TestAppendPoisonRecords(t *testing.T) {
	dir := t.TempDir()
	claim := filepath.Join(dir, "events-x.jsonl.importing")
	e1 := testEvent("p1")
	e2 := testEvent("p2")
	recs := []SpoolRecord{
		{Event: *e1, Reason: "22021", SpooledAt: time.Now().UTC()},
		{Event: *e2, Reason: "22001", SpooledAt: time.Now().UTC()},
	}
	path, err := appendPoisonRecords(claim, recs)
	if err != nil {
		t.Fatal(err)
	}
	if path != claim+".poison" {
		t.Fatalf("隔离文件名应为 <段>.poison: %s", path)
	}
	if runtime.GOOS != "windows" { // Windows 不支持 Unix 权限位
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("poison 文件权限应为 0600: %v", fi.Mode().Perm())
		}
	}
	// 再追加一条:文件应累计 3 行。
	if _, err := appendPoisonRecords(claim, recs[:1]); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("poison 应为 3 行(2+1 追加),实际 %d", len(lines))
	}
	var back SpoolRecord
	if err := json.Unmarshal([]byte(lines[0]), &back); err != nil {
		t.Fatalf("poison 行应可解析: %v", err)
	}
	if back.Event.UID != "p1" {
		t.Fatalf("首行事件 uid 应为 p1: %s", back.Event.UID)
	}
}

func TestTruncateUTF8RuneSafe(t *testing.T) {
	cases := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{"空串", "", 10, ""},
		{"零上限", "你好世界", 0, ""},
		{"负上限", "你好世界", -5, ""},
		{"未超长中文", "你好世界", 12, "你好世界"},
		{"中文边界不拆字符", "你好世界测试", 10, "你好…"},
		{"混合ASCII与中文", "a你好世界", 10, "a你好…"},
		{"极小预算放不下省略号", "你好", 2, ""},
		{"极小预算刚好放ASCII", "abcd", 3, "abc"},
		{"4字节Emoji不拆", "🚀🚀🚀", 10, "🚀…"},
		{"非法UTF8先消毒再截断", "错\xff误信息很长很长", 12, "错\ufffd误…"},
	}
	for _, c := range cases {
		got := truncate(c.in, c.n)
		if got != c.want {
			t.Fatalf("%s: truncate(%q, %d) = %q, want %q", c.name, c.in, c.n, got, c.want)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("%s: 结果必须是合法 UTF-8: %q", c.name, got)
		}
		if c.n > 0 && len(got) > c.n {
			t.Fatalf("%s: 结果字节数 %d 超过上限 %d: %q", c.name, len(got), c.n, got)
		}
	}

	// 压测所有切点长度，确保长中文串在任意上限下均合法 UTF-8 且不超 Ent MaxLen 字节限制。
	longZH := "异常详情：" + strings.Repeat("死信重放失败原因中文描述", 120)
	for _, limit := range []int{64, 128, 256, 1024} {
		got := truncate(longZH, limit)
		if !utf8.ValidString(got) {
			t.Fatalf("limit=%d: 截断后出现非法 UTF-8", limit)
		}
		if len(got) > limit {
			t.Fatalf("limit=%d: 字节数 %d 超过上限", limit, len(got))
		}
		if !strings.HasSuffix(got, "…") {
			t.Fatalf("limit=%d: 超长字符串应以省略号收尾", limit)
		}
	}

	// 端到端写入 ceoboard_audit 与 ceoboard_dead_letters.reason，验证 Ent MaxLen 与读回均正常。
	st := openTest(t)
	ctx := context.Background()
	if err := st.AddAudit(ctx, strings.Repeat("用户", 80), strings.Repeat("动作", 40), strings.Repeat("目标", 150), false, longZH); err != nil {
		t.Fatalf("长中文审计落库失败: %v", err)
	}
	audits, err := st.ListAudit(ctx, 10, "")
	if err != nil || len(audits) != 1 {
		t.Fatalf("读取审计失败: len=%d err=%v", len(audits), err)
	}
	for _, field := range []string{audits[0].Actor, audits[0].Action, audits[0].Target, audits[0].Detail} {
		if !utf8.ValidString(field) {
			t.Fatalf("审计字段含非法 UTF-8: %q", field)
		}
	}
	dlID, err := st.AddDeadLetter(ctx, "webhook-process", "aranea", "zh-trunc-1", `{"x":1}`, longZH)
	if err != nil {
		t.Fatalf("长中文死信 reason 落库失败: %v", err)
	}
	dl, err := st.GetDeadLetter(ctx, dlID)
	if err != nil {
		t.Fatalf("读取死信失败: %v", err)
	}
	if !utf8.ValidString(dl.Reason) || len(dl.Reason) > 1024 {
		t.Fatalf("死信 reason 截断异常: valid=%v len=%d", utf8.ValidString(dl.Reason), len(dl.Reason))
	}
}

func TestMarkReplayedAtomicAndRetryFailedDelivery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mark-replay.db")
	st, db := openFileStore(t, path)
	t.Cleanup(func() { st.client.Close(); db.Close() })
	ctx := context.Background()

	// 1. 不存在的死信返回 NotFound。
	if err := st.MarkReplayed(ctx, 99999); !IsNotFound(err) {
		t.Fatalf("不存在的死信应返回 NotFound, 实际 %v", err)
	}

	// 2. 并发 MarkReplayed: 仅允许恰好 1 个成功，其余全部返回 ErrDeadLetterAlreadyReplayed。
	id, err := st.AddDeadLetter(ctx, "webhook-process", "aranea", "atomic-1", `{"event":"x"}`, "err")
	if err != nil {
		t.Fatal(err)
	}
	const workers = 12
	var okCnt, alreadyCnt atomic.Int32
	var otherErrs sync.Mutex
	var unexpected []error
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			err := st.MarkReplayed(ctx, id)
			switch {
			case err == nil:
				okCnt.Add(1)
			case errors.Is(err, ErrDeadLetterAlreadyReplayed):
				alreadyCnt.Add(1)
			default:
				otherErrs.Lock()
				unexpected = append(unexpected, err)
				otherErrs.Unlock()
			}
		}()
	}
	close(start)
	wg.Wait()
	if len(unexpected) > 0 {
		t.Fatalf("出现意外错误: %v", unexpected)
	}
	if okCnt.Load() != 1 || alreadyCnt.Load() != workers-1 {
		t.Fatalf("原子 MarkReplayed 应恰好 1 成功 %d 冲突, 实际 ok=%d conflict=%d", workers-1, okCnt.Load(), alreadyCnt.Load())
	}

	// 3. RetryFailedDelivery: failed 行可升级为 ok；已 ok 行保持幂等不变。
	now := time.Now().UTC()
	if inserted, err := st.InsertDelivery(ctx, &Delivery{
		Key: "k-retry", Source: "aranea", At: now.Add(-time.Minute), Status: "failed", Error: "bad json", Fields: "{}",
	}); err != nil || !inserted {
		t.Fatalf("首插 failed 投递失败: inserted=%v err=%v", inserted, err)
	}
	updated, err := st.RetryFailedDelivery(ctx, &Delivery{
		Key: "k-retry", Source: "aranea", Event: "opportunity.created", EntityID: "o-1",
		At: now, Digest: "abc", Fields: `{"id":"o-1"}`, Status: "ok", Error: "",
	})
	if err != nil || !updated {
		t.Fatalf("failed 投递应允许升级为 ok: updated=%v err=%v", updated, err)
	}
	// 再次对已 ok 行调用 RetryFailedDelivery 必须返回 updated=false（去重不覆盖）。
	updated2, err := st.RetryFailedDelivery(ctx, &Delivery{
		Key: "k-retry", Source: "aranea", Event: "opportunity.other", EntityID: "o-2",
		At: now.Add(time.Minute), Digest: "def", Fields: `{}`, Status: "ok",
	})
	if err != nil || updated2 {
		t.Fatalf("已 ok 投递不得再次被覆盖: updated=%v err=%v", updated2, err)
	}
	ds, err := st.RecentDeliveries(ctx, "aranea", 10)
	if err != nil || len(ds) != 1 || ds[0].Status != "ok" || ds[0].Event != "opportunity.created" {
		t.Fatalf("投递状态不符: ds=%+v err=%v", ds, err)
	}
}
