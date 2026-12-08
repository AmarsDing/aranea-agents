package v2

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// EnvSeqAllocator is the feature flag selecting the critical-event outbox
// delivery-seq allocator (D7-1, P0-6 阶段 2). Registered in
// docs/development/feature-flags-registry.md (F1 先行登记).
const EnvSeqAllocator = "ARANEA_SEQ_ALLOCATOR"

// Seq allocator modes for EnvSeqAllocator.
const (
	// SeqAllocatorModeOff (default/illegal fallback) = process-local Go
	// counter (defaultSeqAssigner) — byte-level legacy behaviour.
	SeqAllocatorModeOff = "off"
	// SeqAllocatorModePG = allocate inside the outbox INSERT transaction via
	// the session_seq_counters UPSERT ... RETURNING row (migration
	// 20261303), so concurrent replicas serialize on the counter row lock
	// and visibility order == seq order for last_event_id replay.
	SeqAllocatorModePG = "pg"
)

// ResolveSeqAllocatorMode parses EnvSeqAllocator. off 缺省/非法值回落
// （大小写/空白容忍；"true"/"1" 等布尔习惯值回落 off——三档枚举不接受
// 布尔真值，与 ARANEA_EXECUTOR_WAITER 解析同律）。
func ResolveSeqAllocatorMode(getenv func(string) string) string {
	if getenv == nil {
		return SeqAllocatorModeOff
	}
	switch strings.ToLower(strings.TrimSpace(getenv(EnvSeqAllocator))) {
	case SeqAllocatorModePG:
		return SeqAllocatorModePG
	default:
		return SeqAllocatorModeOff
	}
}

// defaultSeqAssigner is a v2-local SeqAssigner implementation that maintains a
// per-spirit-session atomic counter. It is functionally equivalent to
// internal/agent.SeqAssigner but lives in the v2 package to break the circular
// import that would otherwise arise when internal/agent imports v2 (for the
// dual-path stream consumer) while v2/sequencer.go previously imported
// internal/agent for *agent.SeqAssigner.
//
// The v1 agent.SeqAssigner remains the canonical implementation for v1 paths;
// v2 has its own independent counter space so the two paths do not interfere.
//
// sync.Map is used (1 per struct) consistent with AS-COG-01; this struct is the
// single-responsibility Seq allocator, not a business struct, so the
// sync.Map extraction rule does not apply.
type defaultSeqAssigner struct {
	counters sync.Map // sessionID → *atomic.Int64
	// R4-Q3: turns_v2.seq must be a per-session TURN counter (1,2,3… per
	// conversation turn), not shared with task/step/team entity allocation.
	// turnCounters is an independent counter space so steps no longer inflate
	// the turn sequence (observed: turn seqs 1→23→428 within one session).
	turnCounters sync.Map // sessionID → *atomic.Int64
	// watermark 让计数器自己从持久层恢复水位（对话页检查报告 §7.5 第三步）。
	// 此前恢复靠每个入口先调 restoreV2SeqIfNeeded，漏一处（12-07 澄清门）重启后
	// 就从 1 发号，任务被排到会话最上面。
	watermark seqWatermark
}

// SeqWatermarkLoader reads a session's persisted seq high-water marks: the
// shared entity counter (steps / tasks / outbox) and the turn counter.
type SeqWatermarkLoader func(ctx context.Context, spiritSessionID string) (shared, turn int64, err error)

// SeqWatermarkAware is implemented by assigners that restore their own
// counters from persisted high-water marks on first use per session.
type SeqWatermarkAware interface {
	SetWatermarkLoader(loader SeqWatermarkLoader)
}

// seqWatermarkRetryAfter 读水位失败后多久再试：期间照常发号（可能撞号，outbox 有
// 冲突重取兜底），不让每次取号都卡在一次数据库超时上。
const (
	seqWatermarkRetryAfter = 5 * time.Second
	seqWatermarkTimeout    = 2 * time.Second
)

type seqWatermark struct {
	loader atomic.Pointer[SeqWatermarkLoader]
	cells  sync.Map // sessionID → *seqWatermarkCell
}

type seqWatermarkCell struct {
	mu          sync.Mutex
	done        bool
	lastAttempt time.Time
}

// SetWatermarkLoader installs the persisted-watermark loader. Sessions whose
// counters were already touched before the loader was installed are restored
// on their next allocation as well (cells are only marked done by a load).
func (s *defaultSeqAssigner) SetWatermarkLoader(loader SeqWatermarkLoader) {
	if loader == nil {
		s.watermark.loader.Store(nil)
		return
	}
	s.watermark.loader.Store(&loader)
}

// needsRestore reports, without blocking, whether a loader is installed and the
// session has not been restored yet (a load may be in flight).
func (s *defaultSeqAssigner) needsRestore(spiritSessionID string) bool {
	if spiritSessionID == "_default_" || s.watermark.loader.Load() == nil {
		return false
	}
	v, ok := s.watermark.cells.Load(spiritSessionID)
	if !ok {
		return true
	}
	cell := v.(*seqWatermarkCell)
	if !cell.mu.TryLock() {
		return false // 正在恢复
	}
	defer cell.mu.Unlock()
	return !cell.done
}

// ensureRestored loads the session's persisted watermarks once per process
// (retrying after seqWatermarkRetryAfter on failure) before any allocation.
func (s *defaultSeqAssigner) ensureRestored(spiritSessionID string) {
	if spiritSessionID == "_default_" {
		return
	}
	lp := s.watermark.loader.Load()
	if lp == nil {
		return
	}
	v, _ := s.watermark.cells.LoadOrStore(spiritSessionID, &seqWatermarkCell{})
	cell := v.(*seqWatermarkCell)
	cell.mu.Lock()
	defer cell.mu.Unlock()
	if cell.done {
		return
	}
	now := time.Now()
	if !cell.lastAttempt.IsZero() && now.Sub(cell.lastAttempt) < seqWatermarkRetryAfter {
		return
	}
	cell.lastAttempt = now
	ctx, cancel := context.WithTimeout(context.Background(), seqWatermarkTimeout)
	defer cancel()
	shared, turn, err := (*lp)(ctx, spiritSessionID)
	if err != nil {
		return
	}
	s.restoreShared(spiritSessionID, shared)
	s.restoreTurn(spiritSessionID, turn)
	cell.done = true
}

// deltaSeqAllocator 为流式增量取号且不触发水位读取（增量序号不落库，只做去重）。
type deltaSeqAllocator interface {
	NextDeltaSeq(spiritSessionID string) int64
}

// NextDeltaSeq allocates from the shared counter without loading the persisted
// watermark, so the single-goroutine publish loop never blocks on the DB.
func (s *defaultSeqAssigner) NextDeltaSeq(spiritSessionID string) int64 {
	if spiritSessionID == "" {
		spiritSessionID = "_default_"
	}
	// 会话还没恢复水位时在后台补一次（不阻塞发布循环），后续实体取号就在水位之上
	if s.needsRestore(spiritSessionID) {
		go s.ensureRestored(spiritSessionID)
	}
	v, _ := s.counters.LoadOrStore(spiritSessionID, &atomic.Int64{})
	return v.(*atomic.Int64).Add(1)
}

// NewDefaultSeqAssigner constructs a v2-local defaultSeqAssigner.
func NewDefaultSeqAssigner() SeqAssigner {
	return &defaultSeqAssigner{}
}

// NextSeq returns the next monotonic Seq for the given spirit session (from 1).
// An empty spiritSessionID falls back to a "_default_" bucket to avoid
// polluting a single global counter.
func (s *defaultSeqAssigner) NextSeq(spiritSessionID string) int64 {
	if spiritSessionID == "" {
		spiritSessionID = "_default_"
	}
	s.ensureRestored(spiritSessionID)
	v, _ := s.counters.LoadOrStore(spiritSessionID, &atomic.Int64{})
	return v.(*atomic.Int64).Add(1)
}

// RestoreAtLeast ensures the next NextSeq for spiritSessionID is strictly
// greater than minSeq. No-op when minSeq <= 0 or the counter is already ahead.
// B-06: call with MAX(seq) from persisted v2 entities after process restart.
func (s *defaultSeqAssigner) RestoreAtLeast(spiritSessionID string, minSeq int64) {
	if minSeq <= 0 {
		return
	}
	if spiritSessionID == "" {
		spiritSessionID = "_default_"
	}
	v, _ := s.counters.LoadOrStore(spiritSessionID, &atomic.Int64{})
	counter := v.(*atomic.Int64)
	for {
		cur := counter.Load()
		if cur >= minSeq {
			return
		}
		if counter.CompareAndSwap(cur, minSeq) {
			return
		}
	}
}

// NextTurnSeq returns the next per-session TURN seq (from 1), independent of
// the shared entity counter consumed by steps (R4-Q3).
func (s *defaultSeqAssigner) NextTurnSeq(spiritSessionID string) int64 {
	if spiritSessionID == "" {
		spiritSessionID = "_default_"
	}
	s.ensureRestored(spiritSessionID)
	v, _ := s.turnCounters.LoadOrStore(spiritSessionID, &atomic.Int64{})
	return v.(*atomic.Int64).Add(1)
}

// RestoreTurnSeqAtLeast raises the turn counter so the next NextTurnSeq is
// strictly greater than minSeq. Call with MAX(seq) from turns_v2 after
// process restart (mirrors RestoreAtLeast for the shared counter).
func (s *defaultSeqAssigner) RestoreTurnSeqAtLeast(spiritSessionID string, minSeq int64) {
	if minSeq <= 0 {
		return
	}
	if spiritSessionID == "" {
		spiritSessionID = "_default_"
	}
	v, _ := s.turnCounters.LoadOrStore(spiritSessionID, &atomic.Int64{})
	counter := v.(*atomic.Int64)
	for {
		cur := counter.Load()
		if cur >= minSeq {
			return
		}
		if counter.CompareAndSwap(cur, minSeq) {
			return
		}
	}
}

func (s *defaultSeqAssigner) restoreShared(spiritSessionID string, minSeq int64) {
	s.RestoreAtLeast(spiritSessionID, minSeq)
}

func (s *defaultSeqAssigner) restoreTurn(spiritSessionID string, minSeq int64) {
	s.RestoreTurnSeqAtLeast(spiritSessionID, minSeq)
}
