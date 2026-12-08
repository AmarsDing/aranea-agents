package v2

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// 对话页检查报告 §7.5 第三步：发号器首次为会话取号前自己读持久水位，任何入口
// 都不会在重启后从 1 发号（12-07 澄清门漏调恢复，任务 seq=2 排到会话最上面）。

func TestSeqAssigner_RestoresFromWatermarkOnFirstUse(t *testing.T) {
	asg := NewDefaultSeqAssigner().(*defaultSeqAssigner)
	var calls atomic.Int32
	asg.SetWatermarkLoader(func(_ context.Context, sid string) (int64, int64, error) {
		calls.Add(1)
		if sid != "sess-1" {
			t.Errorf("loader sid=%q", sid)
		}
		return 418, 25, nil
	})

	if got := asg.NextSeq("sess-1"); got != 419 {
		t.Fatalf("first NextSeq=%d, want 419 (persisted 418 + 1)", got)
	}
	if got := asg.NextTurnSeq("sess-1"); got != 26 {
		t.Fatalf("first NextTurnSeq=%d, want 26", got)
	}
	if got := asg.NextSeq("sess-1"); got != 420 {
		t.Fatalf("second NextSeq=%d, want 420", got)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("loader calls=%d, want 1 per session", n)
	}
}

func TestSeqAssigner_ConcurrentFirstUseLoadsOnce(t *testing.T) {
	asg := NewDefaultSeqAssigner().(*defaultSeqAssigner)
	var calls atomic.Int32
	asg.SetWatermarkLoader(func(context.Context, string) (int64, int64, error) {
		calls.Add(1)
		time.Sleep(10 * time.Millisecond)
		return 100, 0, nil
	})
	var wg sync.WaitGroup
	seen := make(chan int64, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			seen <- asg.NextSeq("sess-c")
		}()
	}
	wg.Wait()
	close(seen)
	for v := range seen {
		if v <= 100 {
			t.Fatalf("got seq %d at or below persisted watermark 100", v)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("loader calls=%d, want 1", n)
	}
}

func TestSeqAssigner_LoaderFailureRetriesLater(t *testing.T) {
	asg := NewDefaultSeqAssigner().(*defaultSeqAssigner)
	var calls atomic.Int32
	fail := atomic.Bool{}
	fail.Store(true)
	asg.SetWatermarkLoader(func(context.Context, string) (int64, int64, error) {
		calls.Add(1)
		if fail.Load() {
			return 0, 0, errors.New("db down")
		}
		return 50, 0, nil
	})

	asg.NextSeq("sess-f") // 读失败：照常发号，不标记完成
	asg.NextSeq("sess-f") // 冷却期内不重读
	if n := calls.Load(); n != 1 {
		t.Fatalf("loader calls during backoff=%d, want 1", n)
	}

	// 冷却期过后重读成功，后续号在水位之上
	fail.Store(false)
	v, _ := asg.watermark.cells.Load("sess-f")
	cell := v.(*seqWatermarkCell)
	cell.mu.Lock()
	cell.lastAttempt = time.Now().Add(-2 * seqWatermarkRetryAfter)
	cell.mu.Unlock()
	if got := asg.NextSeq("sess-f"); got != 51 {
		t.Fatalf("NextSeq after successful retry=%d, want 51", got)
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("loader calls=%d, want 2", n)
	}
}

func TestSeqAssigner_NoLoaderKeepsLegacyBehaviour(t *testing.T) {
	asg := NewDefaultSeqAssigner()
	if got := asg.NextSeq("sess-x"); got != 1 {
		t.Fatalf("NextSeq without loader=%d, want 1", got)
	}
}

func TestSeqAssigner_DefaultBucketSkipsLoader(t *testing.T) {
	asg := NewDefaultSeqAssigner().(*defaultSeqAssigner)
	asg.SetWatermarkLoader(func(context.Context, string) (int64, int64, error) {
		t.Fatal("loader must not run for the _default_ bucket")
		return 0, 0, nil
	})
	asg.NextSeq("")
}

func TestProjectorFactory_SetSeqWatermarkLoaderReachesSharedAssigner(t *testing.T) {
	asg := NewDefaultSeqAssigner()
	f := &ProjectorFactory{seqAsg: asg}
	f.SetSeqWatermarkLoader(func(context.Context, string) (int64, int64, error) { return 7, 0, nil })
	if got := f.AllocateNextSeq("sess-p"); got != 8 {
		t.Fatalf("AllocateNextSeq=%d, want 8", got)
	}
}

func TestSeqAssigner_DeltaSeqDoesNotBlockOnWatermark(t *testing.T) {
	asg := NewDefaultSeqAssigner().(*defaultSeqAssigner)
	release := make(chan struct{})
	defer close(release)
	asg.SetWatermarkLoader(func(context.Context, string) (int64, int64, error) {
		<-release // 模拟慢查询
		return 0, 0, nil
	})
	done := make(chan int64, 1)
	go func() { done <- asg.NextDeltaSeq("sess-d") }()
	select {
	case got := <-done:
		if got != 1 {
			t.Fatalf("NextDeltaSeq=%d, want 1", got)
		}
	case <-time.After(time.Second):
		t.Fatal("NextDeltaSeq blocked on the watermark load")
	}
}

func TestSeqAssigner_DeltaSeqTriggersBackgroundRestore(t *testing.T) {
	asg := NewDefaultSeqAssigner().(*defaultSeqAssigner)
	loaded := make(chan struct{})
	asg.SetWatermarkLoader(func(context.Context, string) (int64, int64, error) {
		defer close(loaded)
		return 500, 0, nil
	})
	asg.NextDeltaSeq("sess-bg")
	select {
	case <-loaded:
	case <-time.After(2 * time.Second):
		t.Fatal("NextDeltaSeq did not trigger a background watermark load")
	}
	// 后台恢复完成后，实体取号在水位之上
	deadline := time.Now().Add(2 * time.Second)
	for asg.needsRestore("sess-bg") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := asg.NextSeq("sess-bg"); got <= 500 {
		t.Fatalf("NextSeq after background restore=%d, want > 500", got)
	}
}
