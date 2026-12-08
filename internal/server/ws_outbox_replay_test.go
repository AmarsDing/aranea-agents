package server

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/conf"
	"aranea-agents/pkg/loggateway"
)

type fakeOutboxRepo struct {
	mu   sync.Mutex
	rows []biz.EventDeliveryOutboxRow
}

func (f *fakeOutboxRepo) Insert(_ context.Context, row biz.EventDeliveryOutboxRow) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows = append(f.rows, row)
	return nil
}

func (f *fakeOutboxRepo) MarkPublished(context.Context, string, time.Time) error { return nil }

func (f *fakeOutboxRepo) MarkPublishedBatch(context.Context, []string, time.Time) error { return nil }

func (f *fakeOutboxRepo) ListPending(context.Context, time.Time, int) ([]biz.EventDeliveryOutboxRow, error) {
	return nil, nil
}

func (f *fakeOutboxRepo) ListAfter(_ context.Context, sessionID, afterEventID string, afterSeq int64, limit int) ([]biz.EventDeliveryOutboxRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cursor := afterSeq
	if afterEventID != "" {
		found := false
		for _, r := range f.rows {
			if r.SessionID == sessionID && r.EventID == afterEventID {
				cursor = r.Seq
				found = true
				break
			}
		}
		if !found {
			return nil, nil
		}
	}
	if limit <= 0 {
		limit = 100
	}
	var out []biz.EventDeliveryOutboxRow
	for _, r := range f.rows {
		if r.SessionID != sessionID || r.Seq <= cursor {
			continue
		}
		out = append(out, r)
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (f *fakeOutboxRepo) ReplayAfter(ctx context.Context, sessionID, afterEventID string, afterSeq int64, limit int) ([]biz.EventDeliveryOutboxRow, biz.EventOutboxReplayMetadata, error) {
	rows, err := f.ListAfter(ctx, sessionID, afterEventID, afterSeq, limit+1)
	meta := biz.EventOutboxReplayMetadata{CursorFound: true, HasMore: len(rows) > limit}
	if meta.HasMore {
		rows = rows[1:]
	}
	if len(rows) > 0 {
		meta.OldestSeq = rows[0].Seq
		meta.NewestSeq = rows[len(rows)-1].Seq
	}
	meta.SnapshotRequired = meta.HasMore
	return rows, meta, err
}

func TestWSServer_ReplayOutbox_FiltersByLastEventID(t *testing.T) {
	t.Parallel()
	repo := &fakeOutboxRepo{rows: []biz.EventDeliveryOutboxRow{
		{SessionID: "sess-1", Seq: 1, EventID: "evt-1", Payload: []byte(`{"event_id":"evt-1"}`)},
		{SessionID: "sess-1", Seq: 2, EventID: "evt-2", Payload: []byte(`{"event_id":"evt-2"}`)},
		{SessionID: "sess-1", Seq: 3, EventID: "evt-3", Payload: []byte(`{"event_id":"evt-3"}`)},
		{SessionID: "sess-other", Seq: 9, EventID: "evt-x", Payload: []byte(`{"event_id":"evt-x"}`)},
	}}

	srv := &WSServer{
		outboxSweep: outboxSweepRuntime{repo: repo},
		runtimeConf: &conf.Runtime{},
		lg:          loggateway.NewNoop(),
	}
	wcCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := srv.wsConfig()
	wc := &wsConn{
		sessionID:  "sess-1",
		queues:     newConnQueues(cfg),
		connCtx:    wcCtx,
		connCancel: cancel,
	}

	srv.replayOutbox(wc, "sess-1", "evt-1")

	var got [][]byte
	for {
		frame, ok, _ := wc.queues.drainReplay()
		if !ok {
			break
		}
		got = append(got, frame.payload)
	}
	if len(got) != 3 {
		t.Fatalf("replay queued %d frames, want 2 events + metadata", len(got))
	}
	if string(got[0]) != `{"event_id":"evt-2"}` || string(got[1]) != `{"event_id":"evt-3"}` {
		t.Fatalf("replay payloads = %s / %s", got[0], got[1])
	}
	if !strings.Contains(string(got[2]), `"type":"replay_complete"`) || !strings.Contains(string(got[2]), `"newest_seq":3`) {
		t.Fatalf("replay metadata = %s", got[2])
	}
}

func TestWSServer_ReplayOutbox_ReportsTruncationAndSnapshotGap(t *testing.T) {
	t.Parallel()
	rows := make([]biz.EventDeliveryOutboxRow, 0, 105)
	for seq := int64(1); seq <= 105; seq++ {
		rows = append(rows, biz.EventDeliveryOutboxRow{SessionID: "sess-1", Seq: seq, EventID: fmt.Sprintf("evt-%d", seq), Payload: []byte(`{}`)})
	}
	repo := &fakeOutboxRepo{rows: rows}
	srv := &WSServer{outboxSweep: outboxSweepRuntime{repo: repo}, runtimeConf: &conf.Runtime{}, lg: loggateway.NewNoop()}
	wc := &wsConn{sessionID: "sess-1", queues: newConnQueues(srv.wsConfig())}
	srv.replayOutbox(wc, "sess-1", "evt-1")
	var metadata []byte
	count := 0
	for {
		frame, ok, _ := wc.queues.drainReplay()
		if !ok {
			break
		}
		count++
		if strings.Contains(string(frame.payload), `"type":"replay_complete"`) {
			metadata = frame.payload
		}
	}
	if count != defaultOutboxReplayLimit+1 {
		t.Fatalf("replay staged %d frames, want %d events + metadata", count, defaultOutboxReplayLimit)
	}
	if !strings.Contains(string(metadata), `"truncated":true`) || !strings.Contains(string(metadata), `"snapshot_required":true`) || !strings.Contains(string(metadata), `"oldest_seq":6`) {
		t.Fatalf("metadata = %s", metadata)
	}
}

func TestWSConn_ReplayBuffersLiveUntilBarrier(t *testing.T) {
	t.Parallel()
	cfg := conf.RuntimeWSConfig{}
	wc := &wsConn{queues: newConnQueues(cfg)}
	wc.beginReplay()
	wc.queues.stageReplay(wsPriorityHigh, []byte("replay"))
	wc.queues.stageReplay(wsPriorityHigh, []byte("barrier"))
	if !wc.enqueueReplayAware(cfg, wsPriorityHigh, []byte("live")) {
		t.Fatal("live enqueue failed")
	}
	if len(wc.queues.high) != 0 {
		t.Fatal("live frame overtook replay barrier")
	}
	wc.finishReplay()
	if got, _, _ := wc.queues.drainSelect(); string(got) != "replay" {
		t.Fatalf("first frame = %s", got)
	}
	if got, _, _ := wc.queues.drainSelect(); string(got) != "barrier" {
		t.Fatalf("second frame = %s", got)
	}
	if got, _, _ := wc.queues.drainSelect(); string(got) != "live" {
		t.Fatalf("third frame = %s", got)
	}
}

func TestWSServer_ReplayOutbox_SkipsGlobalAndEmpty(t *testing.T) {
	t.Parallel()
	repo := &fakeOutboxRepo{rows: []biz.EventDeliveryOutboxRow{
		{SessionID: "sess-1", Seq: 1, EventID: "evt-1", Payload: []byte(`x`)},
	}}
	srv := &WSServer{outboxSweep: outboxSweepRuntime{repo: repo}, runtimeConf: &conf.Runtime{}, lg: loggateway.NewNoop()}
	cfg := srv.wsConfig()
	wc := &wsConn{sessionID: "*", queues: newConnQueues(cfg)}

	srv.replayOutbox(wc, "*", "evt-1")
	if _, ok, _ := wc.queues.drainReplay(); ok {
		t.Fatal("global session must not replay")
	}

	srv.replayOutbox(wc, "sess-1", "")
	frame, ok, _ := wc.queues.drainReplay()
	if !ok || !strings.Contains(string(frame.payload), `"type":"replay_complete"`) || !strings.Contains(string(frame.payload), `"snapshot_required":true`) {
		t.Fatalf("empty cursor must require snapshot, got %s", frame.payload)
	}
}

func TestWSConn_ReplayLiveDoesNotPrecedeOrCrowdOutStagedReplay(t *testing.T) {
	t.Parallel()
	cfg := conf.RuntimeWSConfig{}
	wc := &wsConn{queues: newConnQueues(cfg)}
	wc.beginReplay()

	// Simulate >100 live frames arriving BEFORE replayOutbox stages outbox rows
	// (e.g. during an active streaming turn while the outbox DB query runs).
	for i := 0; i < 150; i++ {
		if !wc.enqueueReplayAware(cfg, wsPriorityNormal, []byte(fmt.Sprintf("live-%d", i))) {
			t.Fatalf("live frame %d rejected under wsReplayLiveLimit", i)
		}
	}
	// While replaying, live frames must not drain ahead of staged replay.
	if got, _, ok := wc.queues.drainSelect(); ok {
		t.Fatalf("drainSelect returned %q before replay staged/finished", got)
	}

	// Outbox rows + replay_complete still have their full dedicated budget.
	if !wc.queues.stageReplay(wsPriorityHigh, []byte("outbox-1")) {
		t.Fatal("stageReplay outbox-1 failed")
	}
	if !wc.queues.stageReplay(wsPriorityHigh, []byte("replay_complete")) {
		t.Fatal("stageReplay replay_complete failed")
	}
	wc.finishReplay()

	if got, _, ok := wc.queues.drainSelect(); !ok || string(got) != "outbox-1" {
		t.Fatalf("frame 0 = %q (ok=%v), want outbox-1", got, ok)
	}
	if got, _, ok := wc.queues.drainSelect(); !ok || string(got) != "replay_complete" {
		t.Fatalf("frame 1 = %q (ok=%v), want replay_complete", got, ok)
	}
	if got, _, ok := wc.queues.drainSelect(); !ok || string(got) != "live-0" {
		t.Fatalf("frame 2 = %q (ok=%v), want live-0", got, ok)
	}
}
