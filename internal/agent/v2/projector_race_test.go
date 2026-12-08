package v2

import (
	"context"
	"sync"
	"testing"

	"aranea-agents/internal/biz"
)

type syncCapturingSequencer struct {
	mu     sync.Mutex
	events []biz.Event
}

func (c *syncCapturingSequencer) Publish(_ context.Context, e biz.Event) {
	c.mu.Lock()
	c.events = append(c.events, e)
	c.mu.Unlock()
}

func TestActivityProjector_ConcurrentMetaAndConfirmRaceFree(t *testing.T) {
	seq := &syncCapturingSequencer{}
	p := NewActivityProjector(seq, nil, nil)
	meta := ProjectMeta{
		TaskID:          "task-race",
		TurnID:          "turn-race",
		SessionID:       "sess-race",
		SpiritSessionID: "spirit-race",
		AgentKey:        "agent-race",
	}
	p.Configure(meta)

	var wg sync.WaitGroup
	ctx := context.Background()

	// Goroutine 1: repeated OnTurnStart / Configure (writes p.meta)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			m := meta
			if i%2 == 0 {
				m.ParentTaskID = "parent-task-race"
			}
			p.OnTurnStart(ctx, m)
			p.Configure(meta)
		}
	}()

	// Goroutine 2: concurrent EmitNotice (reads p.meta)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			_ = p.EmitNotice(ctx, "notice", "test")
		}
	}()

	// Goroutine 3: concurrent EmitConfirmRequest + EmitConfirmResult (reads p.meta & mutates step)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			stepID, err := p.EmitConfirmRequest(ctx, biz.ActivityConfirmParams{
				ToolName:      "exec",
				ToolArguments: `{"cmd":"ls"}`,
				Content:       "confirm?",
				ToolCallID:    "tc-1",
			})
			if err == nil && stepID != "" {
				_ = p.EmitConfirmResult(ctx, stepID, true)
			}
		}
	}()

	wg.Wait()
}
