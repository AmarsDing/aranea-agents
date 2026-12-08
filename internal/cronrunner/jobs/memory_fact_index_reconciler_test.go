package jobs

import (
	"context"
	"sync"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
)

type stubMaintainer struct {
	rows     [][]byte
	disabled []string
}

func (s *stubMaintainer) ListStaleIndexFacts(_ context.Context, _, _ int) ([][]byte, error) {
	return s.rows, nil
}

func (s *stubMaintainer) MarkFactIndexDisabled(_ context.Context, factID string) error {
	s.disabled = append(s.disabled, factID)
	return nil
}

type stubReconcileBatchSyncer struct {
	mu          sync.Mutex
	batchSizes  []int
	singleCalls int
	done        chan struct{}
}

func (s *stubReconcileBatchSyncer) SyncFactIndex(_ context.Context, _, _, _, _ string) error {
	return nil
}

func (s *stubReconcileBatchSyncer) SyncFactIndexFromRow(_ context.Context, _ []byte) error {
	s.mu.Lock()
	s.singleCalls++
	s.mu.Unlock()
	return nil
}

func (s *stubReconcileBatchSyncer) SyncFactIndexBatchFromRows(_ context.Context, raws [][]byte) (int, error) {
	s.mu.Lock()
	s.batchSizes = append(s.batchSizes, len(raws))
	total := 0
	for _, n := range s.batchSizes {
		total += n
	}
	s.mu.Unlock()
	if total >= 65 {
		select {
		case <-s.done:
		default:
			close(s.done)
		}
	}
	return len(raws), nil
}

func TestMemoryFactIndexReconciler_UsesBatchSyncFastPath(t *testing.T) {
	rows := make([][]byte, 65)
	for i := range rows {
		rows[i] = []byte(`{"id":"f","agent_id":"a","statement":"s"}`)
	}
	maint := &stubMaintainer{rows: rows}
	syncer := &stubReconcileBatchSyncer{done: make(chan struct{})}
	rec := NewMemoryFactIndexReconciler(time.Minute, maint, syncer, loggateway.NewNoop())

	rec.runOnce(context.Background())

	select {
	case <-syncer.done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for batch reconcile")
	}

	syncer.mu.Lock()
	defer syncer.mu.Unlock()
	if syncer.singleCalls != 0 {
		t.Fatalf("expected 0 per-row calls when batcher available, got %d", syncer.singleCalls)
	}
	if len(syncer.batchSizes) != 2 || syncer.batchSizes[0] != 50 || syncer.batchSizes[1] != 15 {
		t.Fatalf("expected chunks [50, 15], got %v", syncer.batchSizes)
	}
}

func TestChatMessageAttachments_ParsesOptionsJSON(t *testing.T) {
	msg := biz.ChatMessage{
		ID:          "m-1",
		Role:        "user",
		OptionsJSON: `{"dialog_mode":"chat","attachments":[{"id":"art-1","name":"error.png","mime_type":"image/png","size":2048,"sha256":"abcd","caption":"502 error screen"}]}`,
	}
	atts := chatMessageAttachments(msg)
	if len(atts) != 1 {
		t.Fatalf("want 1 attachment, got %d", len(atts))
	}
	if atts[0].ArtifactID != "art-1" || atts[0].MimeType != "image/png" || atts[0].Caption != "502 error screen" {
		t.Fatalf("unexpected attachment parsed: %+v", atts[0])
	}

	// Verify it bridges cleanly through MultimodalMemoryBridge into valid FactWriteCandidate.
	bridge := biz.NewMultimodalMemoryBridge(nil, nil)
	cands := bridge.BuildWriteCandidates(context.Background(), biz.MultimodalIngestInput{
		UserID: "u-1",
		Messages: []biz.ConsolidateMessage{{
			Role:        msg.Role,
			MessageID:   msg.ID,
			Attachments: atts,
		}},
	})
	if len(cands) != 1 || cands[0].FactKind != biz.FactKindVisualObs {
		t.Fatalf("unexpected multimodal candidates: %+v", cands)
	}
}

func TestMemoryFactIndexReconciler_EpochDriftSkipsImmediateDisable(t *testing.T) {
	t.Setenv("ARANEA_EMBEDDER_EPOCH", "spark:bge-m3:1024:v1")
	maint := &stubMaintainer{}
	w := NewMemoryFactIndexReconciler(time.Minute, maint, nil, nil)

	// Old-epoch row with index_attempts=5 must NOT be re-disabled on first new-epoch failure.
	driftedRow := []byte(`{"id":"f-drifted","index_attempts":5,"embedder_epoch":""}`)
	if w.disableIfExhausted(context.Background(), driftedRow) {
		t.Fatal("expected epoch-drifted row to keep fresh retry budget instead of immediate disable")
	}
	if len(maint.disabled) != 0 {
		t.Fatalf("expected 0 disabled calls for drifted row, got %v", maint.disabled)
	}

	// Same-epoch row at maxAttempts-1 MUST be disabled.
	sameEpochRow := []byte(`{"id":"f-same","index_attempts":4,"embedder_epoch":"spark:bge-m3:1024:v1"}`)
	if !w.disableIfExhausted(context.Background(), sameEpochRow) {
		t.Fatal("expected same-epoch exhausted row to be disabled")
	}
	if len(maint.disabled) != 1 || maint.disabled[0] != "f-same" {
		t.Fatalf("expected f-same disabled, got %v", maint.disabled)
	}
}
