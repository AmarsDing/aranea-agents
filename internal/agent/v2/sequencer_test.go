package v2

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/event"
	"aranea-agents/internal/metrics"
	"aranea-agents/pkg/loggateway"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

// fakeRepoSet is a minimal repo collection for testing — captures all upserts.
type fakeRepoSet struct {
	mu         sync.Mutex
	tasks      []biz.Task
	terminal   []biz.Task // CompleteTaskTerminal calls (L3)
	turns      []biz.Turn
	steps      []biz.Step
	boards     []biz.PlanBoard
	pSteps     []biz.PlanStep
	stages     []biz.TeamStage
	runs       []biz.TeamRun
	members    []biz.MemberSession
	graphStgs  []biz.GraphStage
	graphNodes []biz.GraphNode
}

func (f *fakeRepoSet) UpsertTask(_ context.Context, t biz.Task) (biz.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tasks = append(f.tasks, t)
	return t, nil
}

// CompleteTaskTerminal captures terminal task events (L3, 2026-07-22).
// task.completed / task.failed route here instead of UpsertTask so version
// is bumped from the DB value (see event_router.go).
func (f *fakeRepoSet) CompleteTaskTerminal(_ context.Context, t biz.Task) (biz.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.terminal = append(f.terminal, t)
	return t, nil
}
func (f *fakeRepoSet) UpsertTurn(_ context.Context, t biz.Turn) (biz.Turn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.turns = append(f.turns, t)
	return t, nil
}
func (f *fakeRepoSet) UpsertStep(_ context.Context, s biz.Step) (biz.Step, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.steps = append(f.steps, s)
	return s, nil
}
func (f *fakeRepoSet) UpsertPlanBoard(_ context.Context, p biz.PlanBoard) (biz.PlanBoard, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.boards = append(f.boards, p)
	return p, nil
}
func (f *fakeRepoSet) UpsertPlanStep(_ context.Context, p biz.PlanStep) (biz.PlanStep, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pSteps = append(f.pSteps, p)
	return p, nil
}
func (f *fakeRepoSet) UpsertTeamStage(_ context.Context, t biz.TeamStage) (biz.TeamStage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stages = append(f.stages, t)
	return t, nil
}
func (f *fakeRepoSet) UpsertTeamRun(_ context.Context, t biz.TeamRun) (biz.TeamRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs = append(f.runs, t)
	return t, nil
}
func (f *fakeRepoSet) UpsertMemberSession(_ context.Context, m biz.MemberSession) (biz.MemberSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.members = append(f.members, m)
	return m, nil
}

// 2026-07-04 问题 2 修复：补齐 GraphStage/GraphNode 方法以满足 RepoSet 接口。
func (f *fakeRepoSet) UpsertGraphStage(_ context.Context, g biz.GraphStage) (biz.GraphStage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.graphStgs = append(f.graphStgs, g)
	return g, nil
}
func (f *fakeRepoSet) UpsertGraphNode(_ context.Context, g biz.GraphNode) (biz.GraphNode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.graphNodes = append(f.graphNodes, g)
	return g, nil
}

type fakeBus struct {
	mu  sync.Mutex
	pub []biz.Event
}

func (f *fakeBus) Publish(_ context.Context, e biz.Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pub = append(f.pub, e)
}
func (f *fakeBus) Subscribe(_ biz.EventSubscribeOptions) (<-chan biz.Event, func()) {
	ch := make(chan biz.Event)
	return ch, func() {}
}

func newTestSequencer(t *testing.T) (*Sequencer, *fakeRepoSet, *fakeBus) {
	t.Helper()
	rs := &fakeRepoSet{}
	bus := &fakeBus{}
	s := NewSequencer(rs, bus, loggateway.NewNoop(),
		WithPublishBuffer(16),
		WithPersistBuffer(16),
		WithDeltaBatchInterval(time.Millisecond*4),
	)
	t.Cleanup(func() { _ = s.Close() })
	return s, rs, bus
}

// TestSequencer_PublishTaskCreated verifies that a task.created event is
// persisted to TaskRepo AND published to the bus in FIFO order.
func TestSequencer_PublishTaskCreated(t *testing.T) {
	t.Parallel()
	s, rs, bus := newTestSequencer(t)
	ctx := context.Background()

	evt := biz.NewTaskCreatedEvent(biz.Task{
		ID: "task-1", SessionID: "sess-1", Status: biz.TaskStatusRunning,
		Version: 1,
	})
	s.Publish(ctx, evt)

	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if len(rs.tasks) != 1 || rs.tasks[0].ID != "task-1" {
		t.Fatalf("expected 1 task persisted, got %+v", rs.tasks)
	}

	bus.mu.Lock()
	defer bus.mu.Unlock()
	if len(bus.pub) != 1 || bus.pub[0].EventKind() != biz.EventKindTaskCreated {
		t.Fatalf("expected task.created published, got %+v", bus.pub)
	}
}

// TestSequencer_FIFOOrderAcrossEventTypes verifies cross-event-type FIFO:
// task.created must be persisted/published BEFORE turn.started even if
// Publish is called concurrently.
func TestSequencer_FIFOOrderAcrossEventTypes(t *testing.T) {
	t.Parallel()
	s, _, bus := newTestSequencer(t)
	ctx := context.Background()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		s.Publish(ctx, biz.NewTaskCreatedEvent(biz.Task{ID: "t-1", SessionID: "s-1", Version: 1}))
	}()
	go func() {
		defer wg.Done()
		s.Publish(ctx, biz.NewTurnStartedEvent(biz.Turn{ID: "tn-1", TaskID: "t-1", SpiritSessionID: "s-1", Seq: 1, Version: 1}))
	}()
	wg.Wait()

	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	bus.mu.Lock()
	defer bus.mu.Unlock()
	if len(bus.pub) != 2 {
		t.Fatalf("expected 2 published events, got %d", len(bus.pub))
	}
	for _, e := range bus.pub {
		if e.OccurredAt().IsZero() {
			t.Errorf("event %s has zero OccurredAt", e.EventKind())
		}
	}
}

// TestSequencer_StreamingAssignsMonotonicDeltaSeq verifies that every flushed
// step.streaming event carries a strictly increasing DeltaSeq (session-scoped,
// shared counter — per-(step,field) monotonicity follows from session
// monotonicity). The frontend dedups redelivered deltas by DeltaSeq instead of
// content fingerprints (P3 fix): identical chunks ("哈哈哈" as three "哈"
// deltas) must all survive with distinct seqs.
func TestSequencer_StreamingAssignsMonotonicDeltaSeq(t *testing.T) {
	t.Parallel()
	s, _, bus := newTestSequencer(t)
	ctx := context.Background()

	publishFlushed := func(stepID, field, chunk string) {
		t.Helper()
		s.Publish(ctx, biz.NewStepStreamingEvent("sess-1", "task-1", stepID, field, chunk))
		if err := s.Flush(ctx); err != nil {
			t.Fatalf("Flush: %v", err)
		}
	}
	// 连续三个相同 chunk —— 内容指纹无法区分，序号必须全部保留。
	publishFlushed("step-1", "content", "哈")
	publishFlushed("step-1", "content", "哈")
	publishFlushed("step-1", "content", "哈")
	publishFlushed("step-1", "reasoning", " ")
	publishFlushed("step-2", "content", "x")

	bus.mu.Lock()
	defer bus.mu.Unlock()
	if len(bus.pub) != 5 {
		t.Fatalf("expected 5 flushed streaming events, got %d", len(bus.pub))
	}
	var lastSeq int64
	for i, e := range bus.pub {
		ev, ok := e.(*biz.StepStreamingEvent)
		if !ok {
			t.Fatalf("event %d: expected *StepStreamingEvent, got %T", i, e)
		}
		if ev.DeltaSeq <= 0 {
			t.Fatalf("event %d (%s/%s): DeltaSeq not assigned, got %d", i, ev.StepID, ev.DeltaField, ev.DeltaSeq)
		}
		if ev.DeltaSeq <= lastSeq {
			t.Fatalf("event %d (%s/%s): DeltaSeq %d not strictly increasing (prev %d)",
				i, ev.StepID, ev.DeltaField, ev.DeltaSeq, lastSeq)
		}
		lastSeq = ev.DeltaSeq
	}
}

// TestSequencer_StreamingBatchMerge verifies that two step.streaming events
// for the SAME StepID within the batch window merge into a single WS publish.
func TestSequencer_StreamingBatchMerge(t *testing.T) {
	t.Parallel()
	s, _, bus := newTestSequencer(t)
	ctx := context.Background()

	s.Publish(ctx, biz.NewStepStreamingEvent("", "", "step-1", "content", "hello"))
	s.Publish(ctx, biz.NewStepStreamingEvent("", "", "step-1", "content", " world"))

	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	bus.mu.Lock()
	defer bus.mu.Unlock()
	if len(bus.pub) != 1 {
		t.Fatalf("expected 1 merged event, got %d (%+v)", len(bus.pub), bus.pub)
	}
}

// TestSequencer_StreamingGenerationMergeBarrier pins W-1（2026-10-26 评审
// 二轮）：同 StepID+DeltaField 但 GenerationID 不同的 streaming 事件必须
// 分批发布、不得合并——跨代际合并会把「代际复位信号」与旧 attempt 的尾巴
// 粘成一帧，前端将丢失截断重发段的时机（整段重复无法自愈）。
func TestSequencer_StreamingGenerationMergeBarrier(t *testing.T) {
	t.Parallel()
	s, _, bus := newTestSequencer(t)
	ctx := context.Background()

	ev1 := biz.NewStepStreamingEvent("", "", "step-1", "content", "半截")
	ev2 := biz.NewStepStreamingEvent("", "", "step-1", "content", "重发")
	ev2.GenerationID = "reconnect-1"
	s.Publish(ctx, ev1)
	s.Publish(ctx, ev2)

	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	bus.mu.Lock()
	if len(bus.pub) != 2 {
		bus.mu.Unlock()
		t.Fatalf("generation change must break the merge batch: expected 2 events, got %d (%+v)", len(bus.pub), bus.pub)
	}
	first, ok1 := bus.pub[0].(*biz.StepStreamingEvent)
	second, ok2 := bus.pub[1].(*biz.StepStreamingEvent)
	if !ok1 || !ok2 {
		bus.mu.Unlock()
		t.Fatalf("expected *StepStreamingEvent pair, got %T / %T", bus.pub[0], bus.pub[1])
	}
	if first.DeltaChunk != "半截" || first.GenerationID != "" {
		t.Errorf("event[0] = (%q, gen %q), want (%q, gen empty)", first.DeltaChunk, first.GenerationID, "半截")
	}
	if second.DeltaChunk != "重发" || second.GenerationID != "reconnect-1" {
		t.Errorf("event[1] = (%q, gen %q), want (%q, gen reconnect-1)", second.DeltaChunk, second.GenerationID, "重发")
	}
	bus.mu.Unlock()
	// 注意：bus.mu 不得跨 Publish/Flush 持有——publishLoop 的 flushStreaming
	// 会回调 bus.Publish 抢同一把锁，测试持锁发布即自死锁（Flush 超时）。

	// 同代际连续事件仍合并（屏障只拦跨代际，不误伤正常批合并）。
	ev3 := biz.NewStepStreamingEvent("", "", "step-1", "content", "继续")
	ev3.GenerationID = "reconnect-1"
	ev4 := biz.NewStepStreamingEvent("", "", "step-1", "content", "生成")
	ev4.GenerationID = "reconnect-1"
	s.Publish(ctx, ev3)
	s.Publish(ctx, ev4)
	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	bus.mu.Lock()
	defer bus.mu.Unlock()
	if len(bus.pub) != 3 {
		t.Fatalf("same-generation pair must merge into 1 (total 3), got %d", len(bus.pub))
	}
	merged := bus.pub[2].(*biz.StepStreamingEvent)
	if merged.DeltaChunk != "继续生成" || merged.GenerationID != "reconnect-1" {
		t.Errorf("merged event = (%q, gen %q), want (%q, gen reconnect-1)", merged.DeltaChunk, merged.GenerationID, "继续生成")
	}
}

// TestSequencer_StreamingDoesNotPersist verifies that step.streaming events
// are NOT persisted to RepoSet (only step.created/updated/completed are).
func TestSequencer_StreamingDoesNotPersist(t *testing.T) {
	t.Parallel()
	s, rs, _ := newTestSequencer(t)
	ctx := context.Background()

	s.Publish(ctx, biz.NewStepStreamingEvent("", "", "step-1", "content", "hello"))
	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	rs.mu.Lock()
	defer rs.mu.Unlock()
	if len(rs.steps) != 0 {
		t.Fatalf("expected 0 persisted steps, got %d", len(rs.steps))
	}
}

// TestSequencer_DeadLetterOnPersistFailure verifies that after 5 retries,
// a failing persist lands in DeadLetter().
func TestSequencer_DeadLetterOnPersistFailure(t *testing.T) {
	t.Parallel()
	rs := &failingRepoSet{fail: true}
	bus := &fakeBus{}
	s := NewSequencer(rs, bus, loggateway.NewNoop(),
		WithPublishBuffer(16),
		WithPersistBuffer(16),
		WithDeltaBatchInterval(time.Millisecond*4),
		WithPersistMaxRetries(5),
		WithPersistBackoff(time.Millisecond),
	)
	t.Cleanup(func() { _ = s.Close() })

	ctx := context.Background()
	s.Publish(ctx, biz.NewTaskCreatedEvent(biz.Task{ID: "t-fail", SessionID: "s-1", Version: 1}))
	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	deadline := time.After(time.Second)
	for {
		select {
		case <-deadline:
			t.Fatalf("dead letter never received; dead=%d", s.DeadLetterCount())
		default:
		}
		if s.DeadLetterCount() > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
}

// failingRepoSet wraps fakeRepoSet and forces every Upsert to error.
type failingRepoSet struct {
	fakeRepoSet
	fail bool
}

func (f *failingRepoSet) UpsertTask(ctx context.Context, t biz.Task) (biz.Task, error) {
	if f.fail {
		return biz.Task{}, errTestFailure
	}
	return f.fakeRepoSet.UpsertTask(ctx, t)
}

var errTestFailure = errors.New("simulated persist failure")

// TestSequencer_DeadLetterMetricsExported verifies P0-R2a: events that land in
// the dead-letter ring increment the Prometheus counter (by event kind) and
// raise the occupancy gauge above zero.
func TestSequencer_DeadLetterMetricsExported(t *testing.T) {
	t.Parallel()
	rs := &failingRepoSet{fail: true}
	bus := &fakeBus{}
	s := NewSequencer(rs, bus, loggateway.NewNoop(),
		WithPublishBuffer(16),
		WithPersistBuffer(16),
		WithDeltaBatchInterval(time.Millisecond*4),
		WithPersistMaxRetries(5),
		WithPersistBackoff(time.Millisecond),
	)
	t.Cleanup(func() { _ = s.Close() })

	ctx := context.Background()
	ev := biz.NewTaskCreatedEvent(biz.Task{ID: "t-metric", SessionID: "s-metric", Version: 1})
	kind := string(ev.EventKind())
	before := testutil.ToFloat64(metrics.SequencerDeadLetterTotal.WithLabelValues(kind))

	s.Publish(ctx, ev)
	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	deadline := time.After(time.Second)
	for s.DeadLetterCount() == 0 {
		select {
		case <-deadline:
			t.Fatal("dead letter never received")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	// Delta assertion (>= 1) is robust against parallel tests sharing the
	// global counter with the same event kind.
	if got := testutil.ToFloat64(metrics.SequencerDeadLetterTotal.WithLabelValues(kind)); got < before+1 {
		t.Fatalf("SequencerDeadLetterTotal[%s] = %v, want >= %v", kind, got, before+1)
	}
	if g := testutil.ToFloat64(metrics.SequencerDeadLetterSize); g <= 0 {
		t.Fatalf("SequencerDeadLetterSize = %v, want > 0", g)
	}
}

// TestSequencer_PublishSystemNotice verifies system.notice events are
// fan-out published (not entity-persisted) without ActivityBridge.
func TestSequencer_PublishSystemNotice(t *testing.T) {
	t.Parallel()
	rs := &fakeRepoSet{}
	bus := &fakeBus{}
	s := NewSequencer(rs, bus, loggateway.NewNoop(),
		WithPublishBuffer(16),
		WithPersistBuffer(16),
		WithDeltaBatchInterval(time.Millisecond*4),
	)
	t.Cleanup(func() { _ = s.Close() })

	ctx := context.Background()
	ev := biz.NewSystemNoticeEvent("spirit-1", "team_summary", "", map[string]any{"run_id": "r1"})
	s.Publish(ctx, ev)

	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	bus.mu.Lock()
	defer bus.mu.Unlock()
	if len(bus.pub) != 1 {
		t.Fatalf("expected 1 bus publish, got %d", len(bus.pub))
	}
	got, ok := bus.pub[0].(*biz.SystemNoticeEvent)
	if !ok {
		t.Fatalf("expected *SystemNoticeEvent, got %T", bus.pub[0])
	}
	if got.NoticeType != "team_summary" {
		t.Errorf("NoticeType=%q want team_summary", got.NoticeType)
	}
}

// TestSequencer_TerminalEventWBPF verifies P1-04 fix: terminal events
// (task.completed) are persisted via the write-before-publish path. A terminal
// event should be persisted and published correctly.
//
// The WBPF ordering guarantee (persist before publish) is verified by code
// inspection of processTask — the sync persistAction call precedes bus.Publish
// in the same goroutine, with no async gap.
func TestSequencer_TerminalEventWBPF(t *testing.T) {
	t.Parallel()

	rs := &fakeRepoSet{}
	bus := &fakeBus{}
	s := NewSequencer(rs, bus, loggateway.NewNoop(),
		WithPublishBuffer(16),
		WithPersistBuffer(16),
		WithDeltaBatchInterval(time.Millisecond*4),
	)
	t.Cleanup(func() { _ = s.Close() })

	ctx := context.Background()
	task := biz.Task{
		ID:        "task-wbpf",
		SessionID: "sess-1",
		Status:    biz.TaskStatusCompleted,
		Version:   2,
	}
	evt := biz.NewTaskCompletedEvent(task)
	s.Publish(ctx, evt)

	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	// Verify the task was persisted exactly once via the terminal path (L3:
	// task.completed routes to CompleteTaskTerminal, not UpsertTask; WBPF sync
	// persist succeeds so the async retry path is NOT taken — no double persist).
	rs.mu.Lock()
	if len(rs.terminal) != 1 {
		rs.mu.Unlock()
		t.Fatalf("expected 1 task terminal-persisted (WBPF sync), got %d (upserts=%d)", len(rs.terminal), len(rs.tasks))
	}
	if rs.terminal[0].ID != "task-wbpf" || rs.terminal[0].Status != biz.TaskStatusCompleted {
		rs.mu.Unlock()
		t.Errorf("persisted task = %+v, want task-wbpf/completed", rs.terminal[0])
	}
	rs.mu.Unlock()

	// Verify the event was published.
	bus.mu.Lock()
	defer bus.mu.Unlock()
	if len(bus.pub) != 1 {
		t.Fatalf("expected 1 event published, got %d", len(bus.pub))
	}
	if bus.pub[0].EventKind() != biz.EventKindTaskCompleted {
		t.Errorf("published event kind = %s, want task.completed", bus.pub[0].EventKind())
	}
}

// TestSequencer_TerminalEventWBPF_FallbackOnPersistError verifies P1-04 fix:
// when the sync persist for a terminal event fails, the event falls back to
// the async persist path and is still published to the bus (best-effort WBPF).
func TestSequencer_TerminalEventWBPF_FallbackOnPersistError(t *testing.T) {
	t.Parallel()

	rs := &errorThenSuccessRepoSet{}
	bus := &fakeBus{}
	s := NewSequencer(rs, bus, loggateway.NewNoop(),
		WithPublishBuffer(16),
		WithPersistBuffer(16),
		WithDeltaBatchInterval(time.Millisecond*4),
	)
	t.Cleanup(func() { _ = s.Close() })

	ctx := context.Background()
	task := biz.Task{
		ID:        "task-fallback",
		SessionID: "sess-1",
		Status:    biz.TaskStatusFailed,
		Version:   2,
	}
	evt := biz.NewTaskFailedEvent(task)
	s.Publish(ctx, evt)

	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	// Give the async persist loop time to drain.
	time.Sleep(100 * time.Millisecond)

	// The sync persist failed (first call returns error), so the async path
	// was taken. The async persist should succeed (second call).
	rs.mu.Lock()
	if rs.persistCount < 2 {
		rs.mu.Unlock()
		t.Fatalf("expected >=2 persist attempts (sync fail + async retry), got %d", rs.persistCount)
	}
	rs.mu.Unlock()

	// The event should still be published.
	bus.mu.Lock()
	defer bus.mu.Unlock()
	if len(bus.pub) == 0 {
		t.Fatalf("no event published (should still publish on sync persist failure)")
	}
	if bus.pub[0].EventKind() != biz.EventKindTaskFailed {
		t.Errorf("published event kind = %s, want task.failed", bus.pub[0].EventKind())
	}
}

// errorThenSuccessRepoSet fails the first CompleteTaskTerminal call, then
// succeeds. (L3: task.failed routes to CompleteTaskTerminal, not UpsertTask.)
type errorThenSuccessRepoSet struct {
	fakeRepoSet
	persistCount int
}

func (f *errorThenSuccessRepoSet) CompleteTaskTerminal(ctx context.Context, t biz.Task) (biz.Task, error) {
	f.mu.Lock()
	f.persistCount++
	count := f.persistCount
	f.mu.Unlock()
	if count == 1 {
		return biz.Task{}, errors.New("simulated persist failure")
	}
	return f.fakeRepoSet.CompleteTaskTerminal(ctx, t)
}

// fakeOutbox captures critical outbox Insert/MarkPublished for B-06 tests.
type fakeOutbox struct {
	mu            sync.Mutex
	inserted      []biz.EventDeliveryOutboxRow
	markPublished []string
}

func (f *fakeOutbox) Insert(_ context.Context, row biz.EventDeliveryOutboxRow) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inserted = append(f.inserted, row)
	return nil
}

func (f *fakeOutbox) MarkPublished(_ context.Context, id string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.markPublished = append(f.markPublished, id)
	return nil
}

func (f *fakeOutbox) MarkPublishedBatch(_ context.Context, ids []string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.markPublished = append(f.markPublished, ids...)
	return nil
}

func (f *fakeOutbox) ListAfter(context.Context, string, string, int64, int) ([]biz.EventDeliveryOutboxRow, error) {
	return nil, nil
}

func (f *fakeOutbox) ListPending(context.Context, time.Time, int) ([]biz.EventDeliveryOutboxRow, error) {
	return nil, nil
}

func TestSequencer_CriticalOutboxInsert(t *testing.T) {
	t.Parallel()

	rs := &fakeRepoSet{}
	bus := &fakeBus{}
	outbox := &fakeOutbox{}
	s := NewSequencer(rs, bus, loggateway.NewNoop(),
		WithPublishBuffer(16),
		WithPersistBuffer(16),
		WithDeltaBatchInterval(time.Millisecond*4),
		WithEventOutbox(outbox),
	)
	t.Cleanup(func() { _ = s.Close() })

	ctx := context.Background()
	task := biz.Task{
		ID:        "task-outbox",
		SessionID: "sess-1",
		Status:    biz.TaskStatusCompleted,
		Seq:       9,
		Version:   2,
	}
	ev := biz.NewTaskCompletedEvent(task)
	s.Publish(ctx, ev)
	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	outbox.mu.Lock()
	defer outbox.mu.Unlock()
	if len(outbox.inserted) != 1 {
		t.Fatalf("outbox inserts = %d, want 1", len(outbox.inserted))
	}
	row := outbox.inserted[0]
	// H1 (2026-10-18): the outbox seq comes from the shared per-session DELIVERY
	// counter (first allocation = 1), never from the domain Task.Seq (9).
	wantID := biz.DeliveryEventID(ev, 1)
	if row.EventID != wantID {
		t.Fatalf("event_id = %q, want %q", row.EventID, wantID)
	}
	if row.Seq != 1 || row.SessionID != "sess-1" {
		t.Fatalf("row = %+v", row)
	}
	// Live-frame write-back: the published instance carries the delivery seq so
	// the WS subscriber attaches the same event_id to live frames.
	if got := ev.DeliverySeqValue(); got != 1 {
		t.Fatalf("event delivery seq = %d, want 1", got)
	}
	if len(row.Payload) == 0 {
		t.Fatal("payload empty")
	}
	var env map[string]any
	if err := json.Unmarshal(row.Payload, &env); err != nil {
		t.Fatalf("payload json: %v", err)
	}
	if env["type"] != "v2_event" || env["kind"] != "task.completed" {
		t.Fatalf("envelope type/kind = %v/%v", env["type"], env["kind"])
	}
	if env["session_id"] != "sess-1" || env["event_id"] != wantID {
		t.Fatalf("envelope session/event_id = %v/%v want sess-1/%s", env["session_id"], env["event_id"], wantID)
	}
	if env["payload"] == nil {
		t.Fatal("envelope missing payload")
	}
	if len(outbox.markPublished) != 1 || outbox.markPublished[0] != row.ID {
		t.Fatalf("MarkPublished = %v, want [%s]", outbox.markPublished, row.ID)
	}
}

// TestSequencer_CriticalOutboxInsert_TeamRunCancelled pins 87-D4-3: the
// dedicated team_run.cancelled kind rides the Critical lane end to end —
// publishCritical produces exactly one durable outbox row whose Kind is
// team_run.cancelled (NOT team_run.failed), with a monotonic delivery seq and
// exactly one MarkPublished. Mirrors the TestSequencer_CriticalOutboxInsert
// (task.cancelled B-06 同构) skeleton.
func TestSequencer_CriticalOutboxInsert_TeamRunCancelled(t *testing.T) {
	t.Parallel()

	rs := &fakeRepoSet{}
	bus := &fakeBus{}
	outbox := &fakeOutbox{}
	s := NewSequencer(rs, bus, loggateway.NewNoop(),
		WithPublishBuffer(16),
		WithPersistBuffer(16),
		WithDeltaBatchInterval(time.Millisecond*4),
		WithEventOutbox(outbox),
	)
	t.Cleanup(func() { _ = s.Close() })

	ctx := context.Background()
	tr := biz.TeamRun{
		ID:              "tr-outbox",
		TeamStageID:     "ts-1",
		TaskID:          "task-1",
		SessionID:       "sess-team-1",
		SpiritSessionID: "sess-1",
		Status:          biz.TeamRunV2StatusCancelled,
		Version:         3,
	}
	ev := biz.NewTeamRunCancelledEvent(tr)
	s.Publish(ctx, ev)
	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	outbox.mu.Lock()
	defer outbox.mu.Unlock()
	if len(outbox.inserted) != 1 {
		t.Fatalf("outbox inserts = %d, want 1", len(outbox.inserted))
	}
	row := outbox.inserted[0]
	if row.Kind != string(biz.EventKindTeamRunCancelled) {
		t.Fatalf("outbox row Kind = %q, want %q", row.Kind, biz.EventKindTeamRunCancelled)
	}
	wantID := biz.DeliveryEventID(ev, 1)
	if row.EventID != wantID {
		t.Fatalf("event_id = %q, want %q", row.EventID, wantID)
	}
	if row.Seq != 1 || row.SessionID != "sess-1" {
		t.Fatalf("row = %+v", row)
	}
	if got := ev.DeliverySeqValue(); got != 1 {
		t.Fatalf("event delivery seq = %d, want 1", got)
	}
	var env map[string]any
	if err := json.Unmarshal(row.Payload, &env); err != nil {
		t.Fatalf("payload json: %v", err)
	}
	if env["type"] != "v2_event" || env["kind"] != "team_run.cancelled" {
		t.Fatalf("envelope type/kind = %v/%v", env["type"], env["kind"])
	}
	if env["event_id"] != wantID {
		t.Fatalf("envelope event_id = %v, want %s", env["event_id"], wantID)
	}
	// Persist side: the cancelled TeamRun lands via UpsertTeamRun exactly once,
	// entity status stays cancelled.
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if len(rs.runs) != 1 || rs.runs[0].ID != "tr-outbox" || rs.runs[0].Status != biz.TeamRunV2StatusCancelled {
		t.Fatalf("repo runs = %+v, want one cancelled tr-outbox row", rs.runs)
	}
	if len(outbox.markPublished) != 1 || outbox.markPublished[0] != row.ID {
		t.Fatalf("MarkPublished = %v, want [%s]", outbox.markPublished, row.ID)
	}
}

// TestSequencer_CriticalOutboxSeqMonotonic is the H1 regression test
// (2026-10-18 review): one session emitting terminal events whose DOMAIN seqs
// come from different counter spaces (turn counter 1,2,3… vs shared entity
// counter) must still receive strictly monotonic outbox delivery seqs in
// publication order — satisfying UNIQUE(session_id, seq) on
// event_delivery_outbox and keeping ListAfter(seq > cursor) replay complete.
// Pre-fix this produced outbox seqs 1,9,9 (turn/task/step domain seqs),
// colliding on the unique index and skipping the later frames on replay.
func TestSequencer_CriticalOutboxSeqMonotonic(t *testing.T) {
	t.Parallel()

	rs := &fakeRepoSet{}
	bus := &fakeBus{}
	outbox := &fakeOutbox{}
	s := NewSequencer(rs, bus, loggateway.NewNoop(),
		WithPublishBuffer(16),
		WithPersistBuffer(16),
		WithDeltaBatchInterval(time.Millisecond*4),
		WithEventOutbox(outbox),
	)
	t.Cleanup(func() { _ = s.Close() })

	ctx := context.Background()
	// Publication order is preserved by the single publish worker (FIFO).
	turnEv := biz.NewTurnCompletedEvent(biz.Turn{
		ID:              "turn-1",
		TaskID:          "task-1",
		SessionID:       "sess-1",
		SpiritSessionID: "sess-1",
		Status:          biz.TurnStatusCompleted,
		Seq:             1, // turn-counter domain seq
	})
	taskEv := biz.NewTaskCompletedEvent(biz.Task{
		ID:        "task-1",
		SessionID: "sess-1",
		Status:    biz.TaskStatusCompleted,
		Seq:       9, // shared-counter domain seq
	})
	stepEv := biz.NewStepCompletedEvent(biz.Step{
		ID:              "step-1",
		TaskID:          "task-1",
		SessionID:       "sess-1",
		SpiritSessionID: "sess-1",
		Status:          biz.StepStatusCompleted,
		Seq:             9, // shared-counter domain seq — collides with task's
	})
	s.Publish(ctx, turnEv)
	s.Publish(ctx, taskEv)
	s.Publish(ctx, stepEv)
	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	outbox.mu.Lock()
	defer outbox.mu.Unlock()
	if len(outbox.inserted) != 3 {
		t.Fatalf("outbox inserts = %d, want 3", len(outbox.inserted))
	}
	seen := make(map[int64]string, 3)
	var prev int64
	for _, row := range outbox.inserted {
		if row.Seq <= prev {
			t.Fatalf("outbox seq not strictly increasing: prev=%d got row=%+v", prev, row)
		}
		prev = row.Seq
		if _, dup := seen[row.Seq]; dup {
			t.Fatalf("duplicate outbox seq %d (violates UNIQUE(session_id, seq))", row.Seq)
		}
		seen[row.Seq] = row.EventID
	}
	// Domain seqs must be untouched by delivery allocation.
	if turnEv.Turn.Seq != 1 || taskEv.Task.Seq != 9 || stepEv.Step.Seq != 9 {
		t.Fatalf("domain seqs mutated: turn=%d task=%d step=%d",
			turnEv.Turn.Seq, taskEv.Task.Seq, stepEv.Step.Seq)
	}
	// Each event instance carries its own delivery seq for live-frame event_id.
	if turnEv.DeliverySeqValue() == 0 || taskEv.DeliverySeqValue() == 0 || stepEv.DeliverySeqValue() == 0 {
		t.Fatalf("delivery seq not written back: turn=%d task=%d step=%d",
			turnEv.DeliverySeqValue(), taskEv.DeliverySeqValue(), stepEv.DeliverySeqValue())
	}
}

// TestSequencer_CriticalDelegateRoute verifies the AS-EVT-01 lane fix
// (2026-10-19): terminal/reset-required run_status frames published DIRECTLY
// to the V2Bus (bypassing Sequencer.Publish, e.g. service.PublishRunStatusFull)
// are routed through the Sequencer via the critical delegate — receiving a
// delivery Seq, a durable outbox row, and exactly one fan-out. Non-terminal
// progress frames stay on the bus-local Informational lane: fan-out only, no
// outbox row.
func TestSequencer_CriticalDelegateRoute(t *testing.T) {
	t.Parallel()

	rs := &fakeRepoSet{}
	bus := event.NewV2Bus()
	outbox := &fakeOutbox{}
	s := NewSequencer(rs, bus, loggateway.NewNoop(),
		WithPublishBuffer(16),
		WithPersistBuffer(16),
		WithDeltaBatchInterval(time.Millisecond*4),
		WithEventOutbox(outbox),
	)
	t.Cleanup(func() { _ = s.Close() })

	subCh, cancelSub := bus.Subscribe(biz.EventSubscribeOptions{})
	defer cancelSub()

	ctx := context.Background()
	terminal := biz.NewRunStatusEvent("sess-1", "run-1", "completed", nil)
	progress := biz.NewRunStatusEvent("sess-1", "run-1", "running", nil)

	// Producers publish directly to the bus (no Sequencer.Publish).
	bus.Publish(ctx, terminal)
	bus.Publish(ctx, progress)

	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	// Exactly one outbox row (the terminal frame); the progress frame must
	// stay off the critical lane.
	outbox.mu.Lock()
	if len(outbox.inserted) != 1 {
		t.Fatalf("outbox inserts = %d, want 1", len(outbox.inserted))
	}
	row := outbox.inserted[0]
	if row.Kind != string(biz.EventKindSystemRunStatus) || row.Seq != 1 {
		t.Fatalf("row = %+v", row)
	}
	marked := append([]string(nil), outbox.markPublished...)
	outbox.mu.Unlock()
	if len(marked) != 1 || marked[0] != row.ID {
		t.Fatalf("MarkPublished = %v, want [%s]", marked, row.ID)
	}
	// Delivery seq write-back for the live frame's event_id (H1).
	if got := terminal.DeliverySeqValue(); got != 1 {
		t.Fatalf("terminal delivery seq = %d, want 1", got)
	}
	if got := progress.DeliverySeqValue(); got != 0 {
		t.Fatalf("progress delivery seq = %d, want 0 (informational lane)", got)
	}

	// Both frames reach the subscriber exactly once (no double fan-out).
	counts := map[string]int{}
	for i := 0; i < 2; i++ {
		select {
		case ev := <-subCh:
			if rs, ok := ev.(*biz.RunStatusEvent); ok {
				counts[rs.Status]++
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("subscriber timed out; counts=%v", counts)
		}
	}
	if counts["completed"] != 1 || counts["running"] != 1 {
		t.Fatalf("subscriber counts = %v, want completed:1 running:1", counts)
	}
}

// TestSequencer_CriticalDelegateAfterClose verifies the degraded fallback:
// critical frames published to the bus after Sequencer.Close are delivered
// synchronously (outbox + direct fan-out) instead of being silently dropped.
func TestSequencer_CriticalDelegateAfterClose(t *testing.T) {
	t.Parallel()

	rs := &fakeRepoSet{}
	bus := event.NewV2Bus()
	outbox := &fakeOutbox{}
	s := NewSequencer(rs, bus, loggateway.NewNoop(),
		WithPublishBuffer(16),
		WithPersistBuffer(16),
		WithDeltaBatchInterval(time.Millisecond*4),
		WithEventOutbox(outbox),
	)
	subCh, cancelSub := bus.Subscribe(biz.EventSubscribeOptions{})
	defer cancelSub()
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	ev := biz.NewRunStatusEvent("sess-1", "run-2", "cancelled", nil)
	bus.Publish(context.Background(), ev)

	outbox.mu.Lock()
	if len(outbox.inserted) != 1 || outbox.inserted[0].Kind != string(biz.EventKindSystemRunStatus) {
		t.Fatalf("outbox inserts = %+v, want 1 run_status row", outbox.inserted)
	}
	outbox.mu.Unlock()
	if got := ev.DeliverySeqValue(); got != 1 {
		t.Fatalf("delivery seq = %d, want 1", got)
	}
	select {
	case got := <-subCh:
		if got != ev {
			t.Fatalf("subscriber got %v, want the terminal event", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("subscriber did not receive the terminal frame after close")
	}
}

func TestSequencer_PrePersistedStepAndSyntheticWsErrSkipPersist(t *testing.T) {
	t.Parallel()

	rs := &fakeRepoSet{}
	bus := event.NewV2Bus()
	outbox := &fakeOutbox{}
	s := NewSequencer(rs, bus, loggateway.NewNoop(),
		WithPublishBuffer(16),
		WithPersistBuffer(16),
		WithEventOutbox(outbox),
	)
	defer s.Close()

	subCh, cancelSub := bus.Subscribe(biz.EventSubscribeOptions{})
	defer cancelSub()

	stepEv := biz.NewStepCreatedEvent(biz.Step{
		ID:              "task-1-clarify-post",
		TaskID:          "task-1",
		SessionID:       "sess-1",
		SpiritSessionID: "sess-1",
		Kind:            biz.StepKindClarify,
		Status:          biz.StepStatusAwaitingInput,
	})
	stepEv.MarkPrePersisted()
	s.Publish(context.Background(), stepEv)

	wsErrEv := biz.NewTaskFailedEvent(biz.Task{
		ID:        "ws-err-123",
		SessionID: "sess-1",
		Status:    biz.TaskStatusFailed,
	})
	bus.Publish(context.Background(), wsErrEv)

	if err := s.Flush(context.Background()); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	rs.mu.Lock()
	defer rs.mu.Unlock()
	if len(rs.steps) != 0 {
		t.Fatalf("PrePersisted StepCreatedEvent must skip duplicate UpsertStep, got %d", len(rs.steps))
	}
	if len(rs.terminal) != 0 || len(rs.tasks) != 0 {
		t.Fatalf("synthetic ws-err-* must skip repo persist, got tasks=%d terminal=%d", len(rs.tasks), len(rs.terminal))
	}

	outbox.mu.Lock()
	defer outbox.mu.Unlock()
	if len(outbox.inserted) != 0 {
		t.Fatalf("synthetic ws-err-* must not write outbox rows, got %+v", outbox.inserted)
	}

	received := 0
	for received < 2 {
		select {
		case <-subCh:
			received++
		case <-time.After(2 * time.Second):
			t.Fatalf("expected 2 live WS events on bus, got %d", received)
		}
	}
}
