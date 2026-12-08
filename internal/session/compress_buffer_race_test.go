package session

import (
	"sync"
	"testing"

	"aranea-agents/internal/biz"
)

func TestCompressBufferManager_ConcurrentAdaptiveRatioAndStopGC(t *testing.T) {
	mgr := newCompressBufferManager()
	mgr.startGC()

	ag := biz.Agent{
		Settings: &biz.AgentRuntimeSettings{
			CompressionBufferAdaptive: true,
			CompressionBufferRatio:    0.15,
		},
	}

	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				used := 10000 + worker*500 + i*200
				ratio := mgr.getAdaptiveBufferRatio("sess-race", ag, used, 64000, i*3, i+1)
				if ratio < adaptiveBufferMinRatio || ratio > adaptiveBufferMaxRatio {
					t.Errorf("ratio out of bounds: %v", ratio)
				}
			}
		}(g)
	}
	wg.Wait()

	// Concurrent/repeated stopGC must never panic on double-close.
	var stopWG sync.WaitGroup
	for i := 0; i < 8; i++ {
		stopWG.Add(1)
		go func() {
			defer stopWG.Done()
			mgr.stopGC()
		}()
	}
	stopWG.Wait()
}
