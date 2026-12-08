package jobs

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

const (
	// memoryIndexReconcileDefaultInterval was 6h (legacy per-row path). With
	// batch embedding (MemoryFactIndexBatchSyncer) it defaults to 5m so stale
	// production vectors recover rapidly, overridable via MEMORY_INDEX_RECONCILE_INTERVAL.
	memoryIndexReconcileDefaultInterval = 5 * time.Minute
	memoryIndexReconcileMaxAttempts     = 5
	memoryIndexReconcileBatchSize       = 200
	memoryIndexReconcileEmbedChunk      = 50
)

type MemoryFactIndexReconciler struct {
	interval   time.Duration
	maintainer biz.MemoryFactIndexMaintainer
	indexSync  biz.MemoryFactIndexSyncer
	lg         loggateway.Logger
	inFlight   atomic.Bool
}

func NewMemoryFactIndexReconciler(interval time.Duration, maintainer biz.MemoryFactIndexMaintainer, indexSync biz.MemoryFactIndexSyncer, lg loggateway.Logger) *MemoryFactIndexReconciler {
	if interval <= 0 {
		interval = memoryIndexReconcileDefaultInterval
		if raw := strings.TrimSpace(os.Getenv("MEMORY_INDEX_RECONCILE_INTERVAL")); raw != "" {
			if d, err := time.ParseDuration(raw); err == nil && d > 0 {
				interval = d
			}
		}
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &MemoryFactIndexReconciler{
		interval:   interval,
		maintainer: maintainer,
		indexSync:  indexSync,
		lg:         lg,
	}
}

func (w *MemoryFactIndexReconciler) Start(ctx context.Context) {
	if w == nil || w.maintainer == nil || w.indexSync == nil {
		return
	}
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	w.runOnce(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.runOnce(ctx)
		}
	}
}

func (w *MemoryFactIndexReconciler) runOnce(ctx context.Context) {
	if !w.inFlight.CompareAndSwap(false, true) {
		return
	}
	safego.Go(ctx, "memory.index_reconcile", func() {
		defer w.inFlight.Store(false)
		rows, err := w.maintainer.ListStaleIndexFacts(ctx, memoryIndexReconcileMaxAttempts, memoryIndexReconcileBatchSize)
		if err != nil {
			w.lg.Warn("list stale facts failed", loggateway.Err(err))
			return
		}
		if len(rows) == 0 {
			return
		}
		var synced, failed, disabled int
		if batcher, ok := w.indexSync.(biz.MemoryFactIndexBatchSyncer); ok {
			// Batch fast-path (parity with MemoryFactIndexSweeper): process in
			// chunks of 50 so one EmbedBatch roundtrip covers the whole chunk.
			for start := 0; start < len(rows); start += memoryIndexReconcileEmbedChunk {
				end := start + memoryIndexReconcileEmbedChunk
				if end > len(rows) {
					end = len(rows)
				}
				chunk := rows[start:end]
				n, berr := batcher.SyncFactIndexBatchFromRows(ctx, chunk)
				synced += n
				if berr != nil {
					if n == 0 {
						// Whole chunk failed (e.g. embed batch failure): check exhaustion for chunk.
						failed += len(chunk)
						for _, raw := range chunk {
							if w.disableIfExhausted(ctx, raw) {
								disabled++
							}
						}
					} else {
						// Partial chunk failure: do not disable already-synced rows;
						// count failed rows and let the next tick reconcile only remaining stale rows.
						failed += len(chunk) - n
					}
				} else if n < len(chunk) {
					failed += len(chunk) - n
				}
			}
		} else {
			for _, raw := range rows {
				if err := w.indexSync.SyncFactIndexFromRow(ctx, raw); err != nil {
					failed++
					if w.disableIfExhausted(ctx, raw) {
						disabled++
					}
					continue
				}
				synced++
			}
		}
		w.lg.Info("memory index reconcile completed", loggateway.Int("synced", synced), loggateway.Int("failed", failed), loggateway.Int("disabled", disabled), loggateway.Int("total", len(rows)))
	})
}

func (w *MemoryFactIndexReconciler) disableIfExhausted(ctx context.Context, raw []byte) bool {
	factID := extractFactIDFromRow(raw)
	if factID == "" {
		return false
	}
	var row struct {
		IndexAttempts int    `json:"index_attempts"`
		EmbedderEpoch string `json:"embedder_epoch"`
	}
	if jsonErr := json.Unmarshal(raw, &row); jsonErr == nil {
		// Epoch-drift recovery guard: when ARANEA_EMBEDDER_EPOCH changed,
		// raw still carries the old epoch's index_attempts snapshot while
		// markFactIndexStale has just reset the DB row to attempt=1 under the
		// new epoch. Do not prematurely re-disable on the first transient error.
		if activeEpoch := strings.TrimSpace(os.Getenv("ARANEA_EMBEDDER_EPOCH")); activeEpoch != "" && strings.TrimSpace(row.EmbedderEpoch) != activeEpoch {
			return false
		}
		if row.IndexAttempts >= memoryIndexReconcileMaxAttempts-1 {
			if disableErr := w.maintainer.MarkFactIndexDisabled(ctx, factID); disableErr == nil {
				w.lg.Warn("fact index permanently disabled after max attempts", loggateway.Str("fact_id", factID), loggateway.Int("attempts", row.IndexAttempts))
				return true
			}
		}
	}
	return false
}

func extractFactIDFromRow(raw []byte) string {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	if id, ok := m["id"].(string); ok {
		return id
	}
	return ""
}

func MemoryIndexReconcileDisabled() bool {
	raw := strings.TrimSpace(strings.ToLower(os.Getenv("MEMORY_INDEX_RECONCILE_DISABLED")))
	return raw == "1" || raw == "true" || raw == "yes"
}
