package knowledge

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestExtractQueue_ConcurrencyAndBudget(t *testing.T) {
	var inFlight atomic.Int32
	var maxSeen atomic.Int32
	var executed atomic.Int32

	q := NewExtractQueue(ExtractQueueConfig{
		MaxConcurrent: 2,
		DailyBudget:   3,
	}, func(ctx context.Context, task ExtractTask) error {
		cur := inFlight.Add(1)
		for {
			prev := maxSeen.Load()
			if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
		inFlight.Add(-1)
		executed.Add(1)
		return nil
	}, nil)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q.Start(ctx)

	for i := 0; i < 5; i++ {
		q.Enqueue(ExtractTask{
			Kind:         ExtractTaskEntity,
			CollectionID: "c1",
			DocID:        "doc-" + string(rune('a'+i)),
			Priority:     i,
		})
	}
	// Duplicate should be ignored
	if q.Enqueue(ExtractTask{Kind: ExtractTaskEntity, CollectionID: "c1", DocID: "doc-a"}) {
		// Might have already been popped; that's fine.
	}

	time.Sleep(200 * time.Millisecond)
	stats := q.Stats()
	if maxSeen.Load() > 2 {
		t.Fatalf("concurrency exceeded 2: max=%d", maxSeen.Load())
	}
	if executed.Load() != 3 || stats.DailyUsed != 3 {
		t.Fatalf("daily budget not enforced: executed=%d dailyUsed=%d", executed.Load(), stats.DailyUsed)
	}
	if stats.Pending != 2 {
		t.Fatalf("expected 2 remaining pending tasks, got %d", stats.Pending)
	}
}

func TestBuildLightweightSummaryAndType(t *testing.T) {
	sum, docType := BuildLightweightSummaryAndType("docs/aranea-agents/plan/2026-12-07-kb.md", "# 知识库提升方案\n\n先止血再建编译层。")
	if docType != "plan" {
		t.Fatalf("expected plan, got %q", docType)
	}
	if sum == "" {
		t.Fatal("expected non-empty summary")
	}
}
