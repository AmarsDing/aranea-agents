// Package jobs provides cron-style background workers that run alongside the
// main Aranea service.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"aranea-agents/internal/biz"
	artifactbiz "aranea-agents/internal/biz/artifact"
	"aranea-agents/internal/compress"
	"aranea-agents/internal/conf"
	"aranea-agents/internal/event"
	"aranea-agents/internal/event/contract"
	memtrpc "aranea-agents/internal/memory/trpc"
	servmetrics "aranea-agents/internal/metrics"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"

	"github.com/google/uuid"
)

// AutoMemoryWorker drains the global auto-memory queue every interval and runs
// memory consolidation for each pending session.
//
// Retry schedule: 30 s / 2 m / 10 m exponential back-off.
// Jobs that exceed maxRetries are marked dead and discarded.
const (
	// autoMemoryRetryConcurrency caps concurrent background retry chains (P1-3).
	autoMemoryRetryConcurrency = 4
)

var (
	// autoMemoryRetryBackoff is the production backoff schedule (30s/2m/10m).
	autoMemoryRetryBackoff = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute}
)

type AutoMemoryWorker struct {
	interval     time.Duration
	sessions     *biz.SessionUsecase
	agents       *biz.AgentUsecase
	writer       biz.MemoryConsolidationWriter
	indexSync    biz.MemoryFactIndexSyncer
	episodeSync  biz.EpisodeIndexSyncer
	l4           biz.L4GraphWriter
	consolidator biz.MemoryConsolidator
	feedback     biz.MemoryConsolidator
	queue        memtrpc.AutoMemoryQueue
	deadLetter   biz.MemoryDeadLetterSink
	factPipeline *biz.FactWritePipeline
	memConf      conf.RuntimeAutoMemoryConfig
	stats        *biz.MemoryWorkerStats
	monitorBus   contract.MonitorBus
	// retrySlots 是异步重试链的并发上限（P1-3，2026-10-18 审计）：退避重试
	// 移出 worker 主循环后，持续失败的任务在后台链上重试；槽满时降级同步
	// 执行（宁可排队也不丢任务）。
	retrySlots chan struct{}
	// retryBackoff 是重试退避序列（30s/2m/10m）。设为字段以便测试注入毫秒
	// 级退避，生产固定取 autoMemoryRetryBackoff。
	retryBackoff []time.Duration
	// P3 M2: Agent Case 经验提取（用户记忆主流程之后的增强分支）。
	caseExtractor biz.AgentCaseExtractor
	caseReader    biz.AgentCaseReader
	caseWriter    biz.AgentCaseWriter
	writeBack     biz.KnowledgeWriteBack
	reviewQueue   biz.KnowledgeWriteBackReview
	// writeBackOutbox G-10：写回失败批次的持久化重试队列（nil 退回 Warn-only
	// 旧行为——装配期必须注入，否则 AS-EVT-01 Important 分级失守）。
	writeBackOutbox  biz.KnowledgeWriteBackOutboxRepo
	memoryProj       biz.KnowledgeAgentMemoryProjector
	hooksMu          sync.RWMutex
	multimodalBridge *biz.MultimodalMemoryBridge
	crossModalUC     *biz.CrossModalRecallUsecase
	entityBridge     biz.EntityFactBridgeStore
	gateFactLister   biz.MemoryPreferenceLister
	gateRecaller     biz.MemoryL3Recaller
	evidence         *biz.EvidenceUsecase
	artifactLoader   func(ctx context.Context, id string, version int) (artifactbiz.Artifact, []byte, error)
	lg               loggateway.Logger
}

// SetEvidenceIndexer wires the verbatim evidence layer. Every processed batch
// of messages is stored verbatim (redacted) whether or not LLM extraction
// runs, so details the extractor drops stay retrievable.
func (w *AutoMemoryWorker) SetEvidenceIndexer(ev *biz.EvidenceUsecase) {
	if w == nil {
		return
	}
	w.hooksMu.Lock()
	w.evidence = ev
	w.hooksMu.Unlock()
}

// indexMediaEvidence puts each attachment's description into the evidence
// layer right next to the message it arrived with, so a question about an
// image finds the description and, through neighbour expansion, what was said
// around it. Captions are indexed as text (caption-first retrieval beats raw
// media indexing, OmniMemBench arXiv 2611.41580); the original image is
// re-attached at read time from the fact's artifact metadata.
func (w *AutoMemoryWorker) indexMediaEvidence(ctx context.Context, userID, agentID, sessionID string, msgs []biz.ChatMessage, cands []biz.FactWriteCandidate) {
	if len(cands) == 0 {
		return
	}
	order := make(map[string]biz.ChatMessage, len(msgs))
	for _, m := range msgs {
		order[m.ID] = m
	}
	var media []biz.ChatMessage
	for i, c := range cands {
		src, ok := order[c.SourceMessageID]
		if !ok || strings.TrimSpace(c.Statement) == "" {
			continue
		}
		label := "[附件]"
		if env := biz.ParseFactMetadataEnvelope(c.MetadataJSON); len(env.Media) > 0 {
			short := env.Media[0].ArtifactID
			if len(short) > 8 {
				short = short[:8]
			}
			kind := "附件"
			if env.Media[0].Type == "image" {
				kind = "图片"
			}
			label = "[" + kind + " #" + short + "]"
		}
		media = append(media, biz.ChatMessage{
			ID:              src.ID + "#media" + strconv.Itoa(i),
			Role:            "user",
			ContentMarkdown: label + " " + c.Statement,
			TurnNumber:      src.TurnNumber,
			SeqInTurn:       src.SeqInTurn,
			CreatedAt:       src.CreatedAt,
		})
	}
	w.indexEvidence(ctx, userID, agentID, sessionID, media)
}

// evidenceIndexTimeout bounds evidence indexing inside one memory job.
const evidenceIndexTimeout = 30 * time.Second

func (w *AutoMemoryWorker) indexEvidence(ctx context.Context, userID, agentID, sessionID string, msgs []biz.ChatMessage) {
	w.hooksMu.RLock()
	ev := w.evidence
	w.hooksMu.RUnlock()
	if ev == nil || len(msgs) == 0 {
		return
	}
	in := make([]biz.EvidenceMessage, 0, len(msgs))
	for _, m := range msgs {
		in = append(in, biz.EvidenceMessage{
			ID:        m.ID,
			Role:      m.Role,
			Content:   m.ContentMarkdown,
			TurnOrder: m.TurnNumber*1000 + m.SeqInTurn,
			CreatedAt: m.CreatedAt,
		})
	}
	ictx, cancel := context.WithTimeout(ctx, evidenceIndexTimeout)
	defer cancel()
	if _, err := ev.IndexMessages(ictx, userID, agentID, sessionID, in); err != nil {
		w.lg.With(loggateway.SessionID(sessionID)).Warn("verbatim evidence indexing failed", loggateway.Err(err))
	}
}

// SetPredictionGateRecaller wires an L3 recaller so the prediction-error gate
// compares an incoming turn against the memories recalled FOR THAT TURN. The
// active-fact lister alone returns an arbitrary first page of preferences,
// which says nothing about whether this particular turn is already known.
func (w *AutoMemoryWorker) SetPredictionGateRecaller(r biz.MemoryL3Recaller) {
	if w == nil {
		return
	}
	w.hooksMu.Lock()
	w.gateRecaller = r
	w.hooksMu.Unlock()
}

// predictionGateRecallLimit bounds the per-scope recall the gate compares with.
const predictionGateRecallLimit = 20

// predictionGateStatements returns the existing memory statements the gate
// should compare userText with: facts recalled for userText from the user and
// agent scopes when a recaller is wired, otherwise the active-fact listing.
func (w *AutoMemoryWorker) predictionGateStatements(ctx context.Context, appName, userID, userText string) []string {
	w.hooksMu.RLock()
	recaller := w.gateRecaller
	lister := w.gateFactLister
	w.hooksMu.RUnlock()

	statements := func(rows [][]byte, into []string, seen map[string]struct{}) []string {
		for _, raw := range rows {
			var fr struct {
				Statement string `json:"statement"`
			}
			if json.Unmarshal(raw, &fr) != nil {
				continue
			}
			s := strings.TrimSpace(fr.Statement)
			if s == "" {
				continue
			}
			if _, dup := seen[s]; dup {
				continue
			}
			seen[s] = struct{}{}
			into = append(into, s)
		}
		return into
	}
	seen := map[string]struct{}{}
	var out []string
	query := []rune(strings.TrimSpace(userText))
	if len(query) > 500 {
		query = query[:500]
	}
	if recaller != nil && userID != "" && len(query) > 0 {
		recalledOK := false
		for _, scope := range [][2]string{{"user", userID}, {"agent", appName}} {
			if strings.TrimSpace(scope[1]) == "" {
				continue
			}
			rows, err := recaller.RecallFacts(ctx, biz.L3RecallQuery{
				ScopeType: scope[0],
				ScopeID:   scope[1],
				UserID:    userID,
				Query:     string(query),
				Limit:     predictionGateRecallLimit,
			})
			if err != nil {
				continue
			}
			recalledOK = true
			out = statements(rows, out, seen)
		}
		if recalledOK {
			return out
		}
	}
	if lister != nil && userID != "" {
		gateKinds := []string{"user_identity", "profile", "preference", "goal", "constraint", "decision", "relationship", "note"}
		if rows, err := lister.ListActivePreferenceFacts(ctx, appName, userID, gateKinds, 30); err == nil {
			out = statements(rows, out, seen)
		}
	}
	return out
}

// SetPredictionGateFactLister wires an active-fact lister so the Nemori
// prediction-error gate compares incoming turns against real persisted user
// memory statements rather than running with an empty baseline.
func (w *AutoMemoryWorker) SetPredictionGateFactLister(lister biz.MemoryPreferenceLister) {
	if w == nil {
		return
	}
	w.hooksMu.Lock()
	w.gateFactLister = lister
	w.hooksMu.Unlock()
}

// SetEntityFactBridge wires the L3 <-> L4 memory_entity_facts bridge so V3
// co-extracted triples populate HippoRAG 2 bipartite edges on auto-memory turns.
func (w *AutoMemoryWorker) SetEntityFactBridge(bridge biz.EntityFactBridgeStore) {
	if w == nil {
		return
	}
	w.hooksMu.Lock()
	w.entityBridge = bridge
	w.hooksMu.Unlock()
}

// SetMultimodalBridge replaces the multimodal attachment bridge at runtime
// (composition-root hook wiring ArtifactMediaCaptioner + MediaCaptionCacheRepo).
func (w *AutoMemoryWorker) SetMultimodalBridge(bridge *biz.MultimodalMemoryBridge) {
	if w == nil || bridge == nil {
		return
	}
	w.hooksMu.Lock()
	w.multimodalBridge = bridge
	w.hooksMu.Unlock()
}

// SetCrossModalIndexer wires Phase-4 visual vector indexing so newly persisted
// visual_observation facts with artifact_id are also embedded into the shared
// SigLIP2/VL cross-modal vector space asynchronously.
func (w *AutoMemoryWorker) SetCrossModalIndexer(
	uc *biz.CrossModalRecallUsecase,
	loader func(ctx context.Context, id string, version int) (artifactbiz.Artifact, []byte, error),
) {
	if w == nil {
		return
	}
	w.hooksMu.Lock()
	w.crossModalUC = uc
	w.artifactLoader = loader
	w.hooksMu.Unlock()
}

func (w *AutoMemoryWorker) snapshotRuntimeHooks() (
	gateLister biz.MemoryPreferenceLister,
	mmBridge *biz.MultimodalMemoryBridge,
	entBridge biz.EntityFactBridgeStore,
	cmUC *biz.CrossModalRecallUsecase,
	artLoader func(ctx context.Context, id string, version int) (artifactbiz.Artifact, []byte, error),
) {
	if w == nil {
		return
	}
	w.hooksMu.RLock()
	gateLister = w.gateFactLister
	mmBridge = w.multimodalBridge
	entBridge = w.entityBridge
	cmUC = w.crossModalUC
	artLoader = w.artifactLoader
	w.hooksMu.RUnlock()
	return
}

// AutoMemoryWorkerConfig holds all dependencies for AutoMemoryWorker.
// Using a config struct instead of positional parameters improves readability
// and makes future additions non-breaking.
type AutoMemoryWorkerConfig struct {
	RuntimeConf  *conf.Runtime
	Interval     time.Duration
	Sessions     *biz.SessionUsecase
	Agents       *biz.AgentUsecase
	Writer       biz.MemoryConsolidationWriter
	IndexSync    biz.MemoryFactIndexSyncer
	EpisodeSync  biz.EpisodeIndexSyncer
	L4           biz.L4GraphWriter
	Consolidator biz.MemoryConsolidator
	Queue        memtrpc.AutoMemoryQueue
	// DeadLetterSink receives jobs that exhausted all retries (P2-03).
	// When nil, retry-exhausted jobs are only logged/metered (legacy behavior).
	DeadLetterSink biz.MemoryDeadLetterSink
	// FactPipeline is the P1-3 unified write pipeline: gates → neighbor
	// recall → LLM adjudication → bi-temporal writes. It replaces the old
	// inline conflict governance. When nil, fact (and dependent episode)
	// writes are skipped.
	FactPipeline *biz.FactWritePipeline
	Stats        *biz.MemoryWorkerStats
	// MonitorBus enables flow-log emission (memory.auto.extract / system.auto_memory.*).
	// When nil, flow-log emission is skipped.
	MonitorBus contract.MonitorBus
	// CaseExtractor/CaseReader/CaseWriter wire the P3 M2 Agent Case pipeline.
	// All three nil → case branch skipped entirely (legacy behavior).
	CaseExtractor biz.AgentCaseExtractor
	CaseReader    biz.AgentCaseReader
	CaseWriter    biz.AgentCaseWriter
	// WriteBack 将过验证门的 L3 事实沉淀到团队知识库（SP7 G2；nil 跳过）。
	WriteBack biz.KnowledgeWriteBack
	// ReviewQueue 低置信白名单事实进入 pending（US-44；nil 跳过）。
	ReviewQueue biz.KnowledgeWriteBackReview
	// WriteBackOutbox G-10：写回失败时落持久化重试队列，由
	// KnowledgeWriteBackSweeperWorker 周期重放（nil 退回 Warn-only 旧行为）。
	WriteBackOutbox biz.KnowledgeWriteBackOutboxRepo
	// MemoryProjector L3 → agents/{id}.md 只读投影（SP7 G1；nil 跳过）。
	MemoryProjector biz.KnowledgeAgentMemoryProjector
	// MultimodalBridge bridges chat message attachments (images/docs/audio) into
	// unified FactWriteCandidates (defaults to caption-passthrough bridge when nil).
	MultimodalBridge *biz.MultimodalMemoryBridge
	Logger           loggateway.Logger
}

// NewAutoMemoryWorker creates an AutoMemoryWorker. // WIRE: needs *conf.Runtime
func NewAutoMemoryWorker(cfg AutoMemoryWorkerConfig) (*AutoMemoryWorker, error) {
	if cfg.Queue == nil {
		return nil, errors.New("jobs: auto memory queue is required")
	}
	// P3-1（2026-08-16）：sessions/writer 无默认实现，nil 意味着提取任务
	// 永远静默跳过（原运行时分支只 Debug 日志 + return nil 假成功）。装配
	// 事故必须在启动期爆炸，而非运行时无声丢记忆。
	if cfg.Sessions == nil {
		return nil, errors.New("jobs: auto memory sessions usecase is required")
	}
	if cfg.Writer == nil {
		return nil, errors.New("jobs: auto memory consolidation writer is required")
	}
	interval := cfg.Interval
	if interval <= 0 {
		interval = 10 * time.Second
	}
	consolidator := cfg.Consolidator
	if consolidator == nil {
		consolidator = biz.DefaultMemoryConsolidator(nil)
	}
	mmBridge := cfg.MultimodalBridge
	if mmBridge == nil {
		mmBridge = biz.NewMultimodalMemoryBridge(nil, nil)
	}
	return &AutoMemoryWorker{
		interval:         interval,
		sessions:         cfg.Sessions,
		agents:           cfg.Agents,
		writer:           cfg.Writer,
		indexSync:        cfg.IndexSync,
		episodeSync:      cfg.EpisodeSync,
		l4:               cfg.L4,
		consolidator:     consolidator,
		feedback:         biz.NewFeedbackConsolidator(),
		queue:            cfg.Queue,
		deadLetter:       cfg.DeadLetterSink,
		factPipeline:     cfg.FactPipeline,
		memConf:          cfg.RuntimeConf.AutoMemoryConfig(),
		stats:            cfg.Stats,
		monitorBus:       cfg.MonitorBus,
		retrySlots:       make(chan struct{}, autoMemoryRetryConcurrency),
		retryBackoff:     autoMemoryRetryBackoff,
		caseExtractor:    cfg.CaseExtractor,
		caseReader:       cfg.CaseReader,
		caseWriter:       cfg.CaseWriter,
		writeBack:        cfg.WriteBack,
		reviewQueue:      cfg.ReviewQueue,
		writeBackOutbox:  cfg.WriteBackOutbox,
		memoryProj:       cfg.MemoryProjector,
		multimodalBridge: mmBridge,
		lg:               cfg.Logger,
	}, nil
}

// flowEmitter builds a session-scoped flow-log emitter for auto-memory events.
// Returns nil when the monitor bus is not wired (emission skipped).
func (w *AutoMemoryWorker) flowEmitter(ctx context.Context, sessionID string) *event.TraceEmitter {
	if w == nil || w.monitorBus == nil {
		return nil
	}
	return event.NewTraceEmitterForRun(event.TraceEmitterOpts{
		Ctx:       ctx,
		SessionID: sessionID,
		Domain:    event.TraceDomainSystem,
		LG:        w.lg,
		Infra:     event.NewInfraFromBus(w.monitorBus),
	})
}

func (w *AutoMemoryWorker) Start(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			w.lg.Error("AutoMemoryWorker panic recovered, worker stopped",
				loggateway.Err(fmt.Errorf("%v", r)))
		}
	}()
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.drain(ctx)
		}
	}
}

func (w *AutoMemoryWorker) drain(ctx context.Context) {
	q := w.queue
	if q == nil {
		return
	}
	for i := 0; i < int(w.memConf.DrainBatchSize); i++ {
		select {
		case req := <-q.Chan():
			// AckDone 单一所有权（合并契约）：handleDequeued 统一入口——
			// ctx 取消即时释放、panic 兜底释放；正常完成由重试链终点
			// （成功/耗尽/关停放弃，含 P1-3 异步后台链）释放一次。
			w.handleDequeued(ctx, req)
		default:
			return
		}
	}
}

// handleDequeued 是每个出队任务的统一入口（两侧契约的合并）：
//   - ctx 已取消：在此 AckDone 释放租户配额（C-02）后直接丢弃；
//   - 处理过程 panic：AckDone 后原样向上传播——正常路径的配额由重试链
//     终点释放，panic 未经任何终点，必须在此兜底（AckDone 测试契约；
//     panic 再由 Start 的 recover 收口，与既有 worker 语义一致）；
//   - 正常完成：配额由 processWithRetry/retryRemaining 的终点各释放一次，
//     本函数不能 defer 释放——P1-3 异步退避链在 processWithRetry 返回后
//     仍在后台运行，提前 AckDone 会让同租户新任务越过配额上限并导致
//     终点二次释放。
func (w *AutoMemoryWorker) handleDequeued(ctx context.Context, req memtrpc.AutoMemoryJobRequest) {
	if ctx.Err() != nil {
		w.queue.AckDone(req)
		return
	}
	defer func() {
		if r := recover(); r != nil {
			w.queue.AckDone(req)
			panic(r)
		}
	}()
	w.processWithRetry(ctx, req)
}

func (w *AutoMemoryWorker) processWithRetry(ctx context.Context, req memtrpc.AutoMemoryJobRequest) {
	flow := w.flowEmitter(ctx, req.SessionID)
	if flow != nil {
		flow.LogStart("memory.auto.extract", "自动记忆提取",
			event.P("session_id", req.SessionID))
	}
	// P1-2（2026-10-18 审计）：episodeID 随 job 生成一次并贯穿全部 attempt。
	// 此前 extract 在每次 attempt 内重建 id——attempt N 写出的 facts 已携带
	// id_N，episode 写失败重试时 id 变更，旧 facts 的 source_episode_id 悬空。
	episodeID := uuid.NewString()

	// 首次 attempt 在主循环同步执行（正常路径零延迟）。
	duration, err := w.runExtractAttempt(ctx, req, episodeID)
	if err == nil {
		w.queue.AckDone(req)
		if flow != nil {
			flow.LogDone("memory.auto.extract", "自动记忆提取完成",
				event.P("session_id", req.SessionID),
				event.P("duration_ms", int64(duration*1000)),
				event.P("attempt", 1))
		}
		return
	}
	w.logExtractFail(req, flow, 1, err)

	if int(w.memConf.MaxRetries) <= 1 {
		w.finishExhausted(req, flow, err)
		return
	}
	// P1-3（2026-10-18 审计）：退避重试移出 worker 主循环——旧实现在单
	// goroutine 里 sleep 30s/2m/10m，一个持续失败的任务把后续所有任务
	// （含高优先级反馈）堵在队头，队列 3 档优先级语义失效。后台链带并发
	// 上限；槽位耗尽降级同步（宁可阻塞也不可静默丢任务）。
	if slots := w.retrySlots; slots != nil {
		select {
		case slots <- struct{}{}:
			safego.Go(ctx, "auto_memory.retry", func() {
				completed := false
				defer func() {
					if !completed {
						w.queue.AckDone(req)
					}
					<-slots
				}()
				w.retryRemaining(ctx, req, episodeID, flow, 1)
				completed = true
			})
			return
		default:
		}
	}
	w.retryRemaining(ctx, req, episodeID, flow, 1)
}

// retryRemaining 执行 attempts [startAttempt, MaxRetries)（含退避），全部失败
// 后进入死信收尾。AckDone（C-02 租户配额释放）只在 job 真正结束时调用——
// 成功、耗尽或关停放弃，绝不在交接后台链时提前释放。
func (w *AutoMemoryWorker) retryRemaining(ctx context.Context, req memtrpc.AutoMemoryJobRequest, episodeID string, flow *event.TraceEmitter, startAttempt int) {
	backoff := w.retryBackoff
	if len(backoff) == 0 {
		backoff = autoMemoryRetryBackoff
	}
	var lastErr error
	for attempt := startAttempt; attempt < int(w.memConf.MaxRetries); attempt++ {
		bo := backoff[len(backoff)-1]
		if attempt-1 < len(backoff) {
			bo = backoff[attempt-1]
		}
		select {
		case <-ctx.Done():
			w.queue.AckDone(req)
			return
		case <-time.After(bo):
		}
		duration, err := w.runExtractAttempt(ctx, req, episodeID)
		if err == nil {
			w.queue.AckDone(req)
			if flow != nil {
				flow.LogDone("memory.auto.extract", "自动记忆提取完成",
					event.P("session_id", req.SessionID),
					event.P("duration_ms", int64(duration*1000)),
					event.P("attempt", attempt+1))
			}
			return
		}
		lastErr = err
		w.logExtractFail(req, flow, attempt+1, err)
	}
	w.finishExhausted(req, flow, lastErr)
}

// runExtractAttempt 执行一次 extract（携带 job 级 episodeID）并记录成功
// 指标；失败时仅返回 error，由调用方决定退避/死信。duration 单位为秒，
// 仅成功路径有意义。
func (w *AutoMemoryWorker) runExtractAttempt(ctx context.Context, req memtrpc.AutoMemoryJobRequest, episodeID string) (duration float64, err error) {
	t0 := time.Now()
	err = w.extractWithEpisode(ctx, req, episodeID)
	duration = time.Since(t0).Seconds()
	if err == nil {
		servmetrics.AutoMemoryJobTotal.WithLabelValues("done").Inc()
		servmetrics.AutoMemoryExtractionDuration.Observe(duration)
		w.stats.RecordJobDone(int64(duration * 1000))
	}
	return duration, err
}

// logExtractFail 记录一次 attempt 失败（结构化日志 + 流程日志）。
func (w *AutoMemoryWorker) logExtractFail(req memtrpc.AutoMemoryJobRequest, flow *event.TraceEmitter, attempt int, err error) {
	w.lg.With(loggateway.SessionID(req.SessionID)).Warn("自动记忆提取失败",
		loggateway.Int("attempt", attempt), loggateway.Err(err))
	if flow != nil {
		flow.LogWarn("system.auto_memory.extract_fail", "自动记忆提取失败", "",
			event.P("session_id", req.SessionID),
			event.P("attempt", attempt),
			event.P("error", err.Error()))
	}
}

// finishExhausted 死信收尾：释放租户配额、落死信、记指标与流程日志。
func (w *AutoMemoryWorker) finishExhausted(req memtrpc.AutoMemoryJobRequest, flow *event.TraceEmitter, lastErr error) {
	w.queue.AckDone(req)
	servmetrics.AutoMemoryJobTotal.WithLabelValues("dead").Inc()
	w.stats.RecordJobDead()
	// P2-03: persist the exhausted job to the dead-letter store so the user
	// can see what failed and optionally replay it. Without this, the job is
	// permanently lost with only a log entry.
	if w.deadLetter != nil {
		w.deadLetter.WriteMemoryDeadLetter(biz.MemoryDeadLetterRequest{
			SessionID:         req.SessionID,
			AppName:           req.AppName,
			UserID:            req.UserID,
			FeedbackMessageID: req.FeedbackMessageID,
			FeedbackRating:    req.FeedbackRating,
			FeedbackComment:   req.FeedbackComment,
			Priority:          req.Priority,
			TenantID:          req.TenantID,
		}, biz.MemoryDeadLetterReasonRetryExhausted, errString(lastErr))
	}
	w.lg.With(loggateway.SessionID(req.SessionID)).Warn("自动记忆提取重试耗尽", loggateway.Err(lastErr))
	if flow != nil {
		flow.LogError("system.auto_memory.extract_max_retry", "自动记忆提取重试耗尽",
			event.P("session_id", req.SessionID),
			event.P("max_retries", int(w.memConf.MaxRetries)),
			event.P("error", errString(lastErr)))
	}
}

// extract 单次执行的便捷入口（一次性调用：测试/工具直接用；episodeID 每次
// 现场生成，与旧行为一致）。生产重试链请走 extractWithEpisode，让 episodeID
// 贯穿全部 attempt（P1-2）。
func (w *AutoMemoryWorker) extract(ctx context.Context, req memtrpc.AutoMemoryJobRequest) error {
	return w.extractWithEpisode(ctx, req, uuid.NewString())
}

func (w *AutoMemoryWorker) extractWithEpisode(ctx context.Context, req memtrpc.AutoMemoryJobRequest, episodeID string) error {
	if strings.TrimSpace(req.FeedbackMessageID) != "" {
		return w.extractFeedback(ctx, req)
	}
	sid := strings.TrimSpace(req.SessionID)
	if sid == "" {
		return nil
	}
	// P3-1：构造器已保证 sessions/writer/consolidator 非 nil；此分支仅防御
	// 未来绕过构造器的重构。返回 error 走既有 重试→死信 链路（可见、可重放），
	// 不再 Debug 日志 + return nil 假成功。
	if w.sessions == nil || w.writer == nil || w.consolidator == nil {
		return fmt.Errorf("jobs: auto memory worker missing core deps (sessions=%v writer=%v consolidator=%v)",
			w.sessions != nil, w.writer != nil, w.consolidator != nil)
	}

	sess, err := w.sessions.Get(ctx, sid)
	if err != nil {
		return err
	}
	agentID := strings.TrimSpace(sess.AgentID)
	var memoryPolicy biz.MemoryRuntimePolicy
	if w.agents != nil && agentID != "" {
		ag, gerr := w.agents.Get(ctx, agentID)
		if gerr != nil {
			if ae, ok := apierror.From(gerr); !ok || ae.Code != apierror.CodeNotFound {
				return gerr
			}
		} else if ag.Settings != nil {
			memoryPolicy = biz.ResolveMemoryRuntimePolicy(ag.Settings)
		}
	}
	if !memoryPolicy.AnyWrite() {
		return nil
	}

	msgs, err := w.sessions.ListMessagesRecent(ctx, sid, int(w.memConf.MaxMessages))
	if err != nil {
		return err
	}

	appName := strings.TrimSpace(agentID)
	if appName == "" {
		appName = strings.TrimSpace(req.AppName)
	}
	userID := strings.TrimSpace(req.UserID)
	if userID == "" {
		userID = strings.TrimSpace(sess.UserID)
	}

	w.indexEvidence(ctx, userID, appName, sid, msgs)

	in := biz.ConsolidateInput{
		SessionID: sid,
		AgentID:   agentID,
		UserID:    userID,
		AppName:   appName,
	}
	for _, msg := range msgs {
		in.Messages = append(in.Messages, biz.ConsolidateMessage{
			Role:        msg.Role,
			Content:     msg.ContentMarkdown,
			MessageID:   msg.ID,
			ToolName:    chatMessageToolName(msg),
			Attachments: chatMessageAttachments(msg),
			CreatedAt:   msg.CreatedAt,
		})
	}

	// Nemori / SimpleMem prediction-error gate: if this turn has no media
	// attachments and all user utterances are empty or pure low-salience filler
	// already covered by existing memory, skip the redundant LLM extraction call.
	hasAttachments := false
	var userTextBuilder strings.Builder
	for _, m := range in.Messages {
		if len(m.Attachments) > 0 {
			hasAttachments = true
		}
		if strings.EqualFold(m.Role, "user") && strings.TrimSpace(m.Content) != "" {
			userTextBuilder.WriteString(m.Content)
			userTextBuilder.WriteByte('\n')
		}
	}
	var proposals []biz.MemoryProposal
	skipLLMExtract := false
	if !hasAttachments {
		existingStmts := w.predictionGateStatements(ctx, appName, userID, userTextBuilder.String())
		if gate := biz.EvaluatePredictionErrorGate(userTextBuilder.String(), existingStmts, 0.35); !gate.ShouldExtract {
			skipLLMExtract = true
		}
	}
	if !skipLLMExtract {
		proposals, err = biz.ExtractWithFallbackHook(w.consolidator, ctx, in, func(primaryErr error) {
			servmetrics.AutoMemoryLLMFallbackTotal.Inc()
			w.stats.RecordLLMFallback()
			if primaryErr != nil && !errors.Is(primaryErr, biz.ErrLLMExtractorUnavailable) {
				w.lg.With(loggateway.SessionID(sid)).Warn("LLM 记忆提取失败，已降级启发式", loggateway.Err(primaryErr))
			}
		})
		if err != nil {
			return err
		}
	}

	lastUserMsgID := lastUserMessageID(msgs)
	// episodeID 由 job（重试链入口，P1-2）生成并传入，保证 facts 引用的
	// source_episode_id 与最终事件行一致。
	var candidates []biz.FactWriteCandidate
	if memoryPolicy.WriteL3Facts {
		for _, p := range proposals {
			stmt := strings.TrimSpace(p.Statement)
			if stmt == "" {
				continue
			}
			msgID := strings.TrimSpace(p.SourceMessageID)
			if msgID == "" {
				msgID = lastUserMsgID
			}
			scopeType, scopeID := resolveFactScope(p.Scope, userID, appName)
			confidence := p.Confidence
			if confidence <= 0 {
				confidence = 0.85
			}
			var slotMeta string
			if slot := biz.NormalizeFactSlotKey(p.SlotKey); slot != "" {
				slotMeta = biz.MergeFactMetadataJSON("", biz.FactMetadataEnvelope{SlotKey: slot})
			}
			candidates = append(candidates, biz.FactWriteCandidate{
				Statement:       stmt,
				MetadataJSON:    slotMeta,
				FactKind:        biz.CanonicalizeFactKind(biz.FactKindForSubjectType(p.SubjectType), stmt),
				Confidence:      confidence,
				Importance:      0.6,
				TagsJSON:        topicsJSON(p.Topics),
				ScopeType:       scopeType,
				ScopeID:         scopeID,
				UserID:          userID,
				AgentID:         appName,
				SourceKind:      "auto_memory",
				SourceEpisodeID: episodeID,
				SourceSessionID: sid,
				SourceMessageID: msgID,
			})
		}
		// Unified multimodal memory bridge: ingest chat attachments (images,
		// documents, audio) as independent aligned visual_observation /
		// media_transcript candidates through the same FactWritePipeline.
		if _, mmBridge, _, _, _ := w.snapshotRuntimeHooks(); mmBridge != nil {
			mmScopeType, mmScopeID := resolveFactScope("user", userID, appName)
			mmCandidates := mmBridge.BuildWriteCandidates(ctx, biz.MultimodalIngestInput{
				Messages:        in.Messages,
				ScopeType:       mmScopeType,
				ScopeID:         mmScopeID,
				UserID:          userID,
				AgentID:         appName,
				SourceSessionID: sid,
				SourceEpisodeID: episodeID,
			})
			candidates = append(candidates, mmCandidates...)
			w.indexMediaEvidence(ctx, userID, appName, sid, msgs, mmCandidates)
		}
	}

	// Unified write pipeline (P1-3): gates → neighbor recall → adjudication →
	// bi-temporal writes. Replaces the old inline conflict-governance block.
	var writeRes biz.FactWriteBatchResult
	if len(candidates) > 0 {
		if w.factPipeline == nil {
			// P3-1：LLM 已产出的候选事实被丢弃——legacy 跳过语义保留，
			// 但候选丢失必须在生产日志级别可见（原 Debug 等于无声）。
			w.lg.Warn("自动记忆跳过事实写入：未注入 fact pipeline，候选事实已丢弃",
				loggateway.Str("session_id", sid),
				loggateway.Int("candidates_dropped", len(candidates)))
		} else {
			writeRes = w.factPipeline.Apply(ctx, candidates)
		}
	}
	factsWritten := writeRes.Added + writeRes.Updated

	var ep *biz.EpisodeWrite
	if memoryPolicy.WriteL2Episode && factsWritten > 0 {
		// Use structured episode extraction (unified pipeline with L1 archive path)
		structured := biz.ExtractStructuredEpisodeFromMessages(in.Messages)
		title := structured.Title
		if title == "" {
			title = "Auto-memory consolidation"
			if factsWritten == 1 {
				title = previewText(candidates[0].Statement, 120)
			}
		}
		summary := structured.OutcomeSummary
		if summary == "" {
			summary = previewText(buildEpisodeSummary(proposals, factsWritten), 500)
		}
		decisionsJSON, _ := json.Marshal(structured.KeyDecisions)
		artifactsJSON, _ := json.Marshal(structured.KeyArtifacts)
		ep = &biz.EpisodeWrite{
			ID:                  episodeID,
			SessionID:           sid,
			AgentID:             agentID,
			UserID:              userID,
			Title:               title,
			Goal:                structured.Goal,
			Outcome:             structured.Outcome,
			OutcomeSummary:      summary,
			KeyDecisionsJSON:    string(decisionsJSON),
			KeyArtifactsJSON:    string(artifactsJSON),
			EpisodeKind:         structured.EpisodeKind,
			Importance:          structured.Importance,
			Confidence:          structured.Confidence,
			MessageCount:        len(msgs),
			ConsolidatedL3:      factsWritten,
			ConsolidationStatus: "consolidated",
			MetadataJSON:        `{"source":"auto_memory"}`,
		}
	}

	// Episode-only write: facts were already persisted by the pipeline.
	var episodeRow []byte
	if ep != nil {
		epRes, err := w.writer.UpsertFactsAndEpisodeBatch(ctx, nil, ep)
		if err != nil {
			w.lg.With(loggateway.SessionID(sid)).Warn("自动记忆 episode 写入失败", loggateway.Err(err))
			return err
		}
		if epRes != nil {
			episodeRow = epRes.EpisodeRow
		}
	}
	added := factsWritten
	var linkedFacts []LinkedFactSummary
	for _, raw := range writeRes.FactRows {
		if w.indexSync != nil {
			if serr := w.indexSync.SyncFactIndexFromRow(ctx, raw); serr != nil {
				w.lg.Warn("auto_memory index sync failed", loggateway.Err(serr))
			}
		}
		w.maybeIndexCrossModalFact(ctx, raw, userID, appName)
		var frow struct {
			ID        string `json:"id"`
			Statement string `json:"statement"`
		}
		if json.Unmarshal(raw, &frow) == nil && strings.TrimSpace(frow.ID) != "" {
			linkedFacts = append(linkedFacts, LinkedFactSummary{ID: frow.ID, Statement: frow.Statement})
		}
	}
	// Persist V3 co-extracted entity-relation triples into L4 + memory_entity_facts
	// when WriteL4Graph is enabled and PathBL4Writer is available so HippoRAG 2
	// bipartite PPR stays populated.
	if memoryPolicy.WriteL4Graph && w.l4 != nil && len(linkedFacts) > 0 {
		if pathB, ok := w.l4.(biz.PathBL4Writer); ok {
			var triples []compress.ExtractedMemoryTriple
			for _, p := range proposals {
				for _, t := range p.Triples {
					triples = append(triples, compress.ExtractedMemoryTriple{
						Subject:     t.Subject,
						Relation:    t.Relation,
						Object:      t.Object,
						ValidFrom:   t.ValidFrom,
						Confidence:  t.Confidence,
						FactIndices: t.FactIndices,
					})
				}
			}
			if len(triples) > 0 {
				_, _, entBridge, _, _ := w.snapshotRuntimeHooks()
				PersistExtractedTriplesWithFacts(ctx, appName, userID, triples, linkedFacts, pathB, entBridge, w.lg)
			}
		}
	}
	if w.episodeSync != nil && len(episodeRow) > 0 {
		var epRow map[string]any
		if json.Unmarshal(episodeRow, &epRow) == nil {
			epID, _ := epRow["id"].(string)
			title, _ := epRow["title"].(string)
			summary, _ := epRow["outcome_summary"].(string)
			if epID != "" {
				if serr := w.episodeSync.SyncEpisodeIndex(ctx, agentID, epID, title, summary); serr != nil {
					w.lg.Warn("auto_memory episode index sync failed", loggateway.Err(serr))
				}
			}
		}
	}

	w.maybeWriteBack(ctx, sess, candidates, writeRes)
	w.maybeEnqueueReview(ctx, sess, candidates, writeRes)
	w.maybeProjectMemory(ctx, sess)

	var l4Written int
	if memoryPolicy.WriteL4Graph && w.l4 != nil && agentID != "" {
		l4Flow := w.flowEmitter(ctx, sid)
		for _, msg := range msgs {
			if msg.Role != "user" {
				continue
			}
			text := strings.TrimSpace(msg.ContentMarkdown)
			if text == "" {
				continue
			}
			n, err := w.l4.WriteFromUserText(ctx, agentID, userID, text)
			if err != nil {
				w.lg.With(loggateway.SessionID(sid)).Warn("L4 图谱写入失败", loggateway.Err(err))
				if l4Flow != nil {
					l4Flow.LogWarn("system.auto_memory.l4_fail", "L4 图谱写入失败", "",
						event.P("session_id", sid),
						event.P("agent_id", agentID),
						event.P("error", err.Error()))
				}
			} else {
				l4Written += n
			}
		}
		if l4Written > 0 {
			cfg := biz.MergeDecayOverrides(biz.DefaultL4DecayConfig(), memoryPolicy.L4DecayOverridesJSON)
			w.l4.RunDecayWithConfig(ctx, agentID, cfg)
		}
	}

	// P3 M2: Agent Case 经验提取（增强分支，失败只 Warn 不阻断主流程/不重试）。
	if memoryPolicy.WriteL2Episode {
		w.extractAgentCase(ctx, sid, agentID, userID, in)
	}

	w.lg.With(loggateway.SessionID(sid)).Info("自动记忆提取完成",
		loggateway.Int("messages_scanned", len(msgs)),
		loggateway.Int("facts_added", added),
		loggateway.Int("l4_entities", l4Written),
	)
	return nil
}

// extractAgentCase 是 P3 M2 的 Case 提取分支：LLM 优先、启发式保底、skip
// 信号整条跳过、(agent_id, source_session_id) 幂等。所有失败路径只记日志。
func (w *AutoMemoryWorker) extractAgentCase(ctx context.Context, sid, agentID, userID string, in biz.ConsolidateInput) {
	if w.caseWriter == nil || strings.TrimSpace(agentID) == "" {
		return
	}
	if !biz.ShouldExtractAgentCase(in.Messages) {
		return
	}
	if w.caseReader != nil {
		existing, err := w.caseReader.GetAgentCaseBySession(ctx, agentID, sid)
		if err != nil {
			w.lg.With(loggateway.SessionID(sid)).Warn("Agent Case 幂等检查失败，按未提取继续", loggateway.Err(err))
		} else if existing != nil {
			return
		}
	}
	var c *biz.AgentCase
	if w.caseExtractor != nil {
		cc, err := w.caseExtractor.ExtractCase(ctx, in)
		switch {
		case err == nil:
			c = cc
		case errors.Is(err, biz.ErrAgentCaseSkip):
			return
		default:
			w.lg.With(loggateway.SessionID(sid)).Warn("LLM Agent Case 提取失败，已降级启发式", loggateway.Err(err))
		}
	}
	if c == nil {
		c = biz.HeuristicAgentCase(in)
	}
	if c == nil {
		return
	}
	c.AgentID = agentID
	c.UserID = userID
	c.SourceSessionID = sid
	if err := w.caseWriter.UpsertAgentCase(ctx, *c); err != nil {
		w.lg.With(loggateway.SessionID(sid)).Warn("Agent Case 写入失败", loggateway.Err(err))
		return
	}
	if flow := w.flowEmitter(ctx, sid); flow != nil {
		flow.LogDone("memory.auto.case_extract", "Agent Case 经验提取",
			event.P("session_id", sid),
			event.P("agent_id", agentID),
			event.P("outcome", c.Outcome))
	}
	w.lg.With(loggateway.SessionID(sid)).Info("Agent Case 经验已沉淀",
		loggateway.Str("agent_id", agentID),
		loggateway.Str("outcome", c.Outcome),
		loggateway.Int("tools_used", len(c.ToolsUsed)),
	)
}

// chatMessageToolName 从 ChatMessage.OptionsJSON 解析工具名（role=tool 时由
// activity 适配器写入 {"tool_name":"..."}），供 Case 提取收集 tools_used。
func chatMessageToolName(msg biz.ChatMessage) string {
	if msg.Role != "tool" || strings.TrimSpace(msg.OptionsJSON) == "" {
		return ""
	}
	var opts struct {
		ToolName string `json:"tool_name"`
	}
	if json.Unmarshal([]byte(msg.OptionsJSON), &opts) != nil {
		return ""
	}
	return opts.ToolName
}

// chatMessageAttachments extracts multimodal attachment refs merged into
// ChatMessage.OptionsJSON by artifactbiz.MergeRefsIntoOptionsJSON.
func chatMessageAttachments(msg biz.ChatMessage) []biz.ConsolidateAttachment {
	if strings.TrimSpace(msg.OptionsJSON) == "" {
		return nil
	}
	var opts struct {
		Attachments []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			MimeType string `json:"mime_type"`
			Size     int    `json:"size"`
			SHA256   string `json:"sha256"`
			Caption  string `json:"caption"`
		} `json:"attachments"`
	}
	if json.Unmarshal([]byte(msg.OptionsJSON), &opts) != nil || len(opts.Attachments) == 0 {
		return nil
	}
	out := make([]biz.ConsolidateAttachment, 0, len(opts.Attachments))
	for _, a := range opts.Attachments {
		if strings.TrimSpace(a.ID) == "" && strings.TrimSpace(a.Caption) == "" {
			continue
		}
		out = append(out, biz.ConsolidateAttachment{
			ArtifactID: strings.TrimSpace(a.ID),
			Name:       strings.TrimSpace(a.Name),
			MimeType:   strings.TrimSpace(a.MimeType),
			ByteSize:   a.Size,
			SHA256:     strings.TrimSpace(a.SHA256),
			Caption:    strings.TrimSpace(a.Caption),
		})
	}
	return out
}

func (w *AutoMemoryWorker) extractFeedback(ctx context.Context, req memtrpc.AutoMemoryJobRequest) error {
	sid := strings.TrimSpace(req.SessionID)
	msgID := strings.TrimSpace(req.FeedbackMessageID)
	rating := strings.TrimSpace(req.FeedbackRating)
	comment := strings.TrimSpace(req.FeedbackComment)
	if sid == "" || msgID == "" || rating == "" {
		return nil
	}
	// P3-1：sessions/feedback 由构造器保证非 nil；factPipeline 为可选项。
	// 缺任一时反馈任务原路静默丢弃（Debug + return nil 假成功）——缺核心
	// 依赖返回 error 走重试/死信；仅缺 pipeline 时 Warn 可见地跳过。
	if w.sessions == nil || w.feedback == nil {
		return fmt.Errorf("jobs: auto memory worker missing core deps (sessions=%v feedback=%v)",
			w.sessions != nil, w.feedback != nil)
	}
	if w.factPipeline == nil {
		w.lg.Warn("反馈记忆跳过：未注入 fact pipeline，反馈任务已丢弃",
			loggateway.Str("session_id", sid),
			loggateway.Str("message_id", msgID))
		return nil
	}
	sess, err := w.sessions.Get(ctx, sid)
	if err != nil {
		return err
	}
	// Respect the same write policy as extract(): feedback must not bypass
	// WriteL3Facts / AnyWrite when the agent has L3 writes disabled.
	agentID := strings.TrimSpace(sess.AgentID)
	var memoryPolicy biz.MemoryRuntimePolicy
	if w.agents != nil && agentID != "" {
		ag, gerr := w.agents.Get(ctx, agentID)
		if gerr != nil {
			if ae, ok := apierror.From(gerr); !ok || ae.Code != apierror.CodeNotFound {
				return gerr
			}
		} else if ag.Settings != nil {
			memoryPolicy = biz.ResolveMemoryRuntimePolicy(ag.Settings)
		}
	}
	if !memoryPolicy.AnyWrite() || !memoryPolicy.WriteL3Facts {
		w.lg.Debug("反馈记忆跳过：L3 写入策略关闭", loggateway.Str("session_id", sid), loggateway.Str("agent_id", agentID))
		return nil
	}
	msgs, err := w.sessions.ListMessagesRecent(ctx, sid, int(w.memConf.MaxMessages))
	if err != nil {
		return err
	}
	var assistantPreview string
	for _, m := range msgs {
		if m.ID == msgID {
			assistantPreview = previewText(m.ContentMarkdown, 200)
			break
		}
	}
	statement := biz.BuildFeedbackStatement(rating, comment, assistantPreview)
	if statement == "" {
		return nil
	}
	appName := strings.TrimSpace(req.AppName)
	userID := strings.TrimSpace(req.UserID)
	if userID == "" {
		userID = strings.TrimSpace(sess.UserID)
	}
	if appName == "" {
		appName = strings.TrimSpace(sess.AgentID)
	}

	proposals, err := w.feedback.Extract(ctx, biz.ConsolidateInput{
		SessionID: sid,
		Messages:  []biz.ConsolidateMessage{{Role: "feedback", Content: statement, MessageID: msgID}},
	})
	if err != nil {
		return err
	}
	var candidates []biz.FactWriteCandidate
	for _, p := range proposals {
		stmt := strings.TrimSpace(p.Statement)
		if stmt == "" {
			continue
		}
		scopeType, scopeID := resolveFactScope(p.Scope, userID, appName)
		confidence := p.Confidence
		if confidence <= 0 {
			confidence = 0.85
		}
		candidates = append(candidates, biz.FactWriteCandidate{
			Statement:       stmt,
			FactKind:        biz.CanonicalizeFactKind(biz.FactKindForSubjectType(p.SubjectType), stmt),
			Confidence:      confidence,
			Importance:      0.6,
			TagsJSON:        topicsJSON(p.Topics),
			ScopeType:       scopeType,
			ScopeID:         scopeID,
			UserID:          userID,
			AgentID:         appName,
			SourceKind:      "auto_memory",
			SourceSessionID: sid,
			SourceMessageID: msgID,
		})
	}
	if len(candidates) == 0 {
		return nil
	}
	// Feedback facts flow through the same unified write pipeline (P1-3).
	writeRes := w.factPipeline.Apply(ctx, candidates)
	for _, raw := range writeRes.FactRows {
		if w.indexSync != nil {
			if serr := w.indexSync.SyncFactIndexFromRow(ctx, raw); serr != nil {
				w.lg.Warn("feedback_memory index sync failed", loggateway.Err(serr))
			}
		}
	}
	w.lg.With(loggateway.SessionID(sid)).Info("反馈偏好记忆已写入",
		loggateway.Str("message_id", msgID), loggateway.Str("rating", rating))
	return nil
}

// resolveFactScope maps the proposal scope vocabulary to the storage
// scope_type/scope_id pair. "user" scope requires a non-empty userID;
// otherwise it falls back to the agent scope to avoid writing orphan rows.
func resolveFactScope(scope, userID, appName string) (scopeType, scopeID string) {
	if strings.TrimSpace(scope) == "user" && strings.TrimSpace(userID) != "" {
		return "user", strings.TrimSpace(userID)
	}
	return "agent", appName
}

func lastUserMessageID(msgs []biz.ChatMessage) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" && strings.TrimSpace(msgs[i].ID) != "" {
			return msgs[i].ID
		}
	}
	return ""
}

func buildEpisodeSummary(proposals []biz.MemoryProposal, added int) string {
	parts := make([]string, 0, added)
	for _, p := range proposals {
		if s := strings.TrimSpace(p.Statement); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "; ")
}

func topicsJSON(topics []string) string {
	if len(topics) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(topics)
	return string(b)
}

func previewText(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	if max <= 0 {
		return s
	}
	return s[:max] + "…"
}

func (w *AutoMemoryWorker) maybeWriteBack(ctx context.Context, sess biz.Session, candidates []biz.FactWriteCandidate, writeRes biz.FactWriteBatchResult) {
	if w == nil || w.writeBack == nil {
		return
	}
	if writeRes.Added+writeRes.Updated == 0 {
		return
	}
	facts := writeBackFactsFromPipeline(candidates, writeRes.FactRows)
	in := biz.KnowledgeWriteBackInput{
		Workspace: sess.WorkspaceID,
		SessionID: sess.ID,
		AgentID:   sess.AgentID,
		UserID:    sess.UserID,
		Facts:     facts,
	}
	if _, err := w.writeBack.WriteBackSessionFacts(ctx, in); err != nil {
		w.lg.With(loggateway.SessionID(sess.ID)).Warn("知识库写回飞轮失败（记忆主流程不受影响）",
			loggateway.StepID("knowledge.writeback"),
			loggateway.Err(err),
		)
		// G-10：失败批次落持久化重试队列（AS-EVT-01 Important 分级——不再
		// Warn 即永久丢失）；batch_key 幂等，同批反复失败不堆行。入队本身再败
		// 才退回 Warn-only（dead letter，与 decision replay 同语义）。
		if w.writeBackOutbox != nil {
			key := biz.KnowledgeWriteBackBatchKey(sess.ID, facts)
			if qErr := w.writeBackOutbox.EnqueueWriteBackOutbox(ctx, key, in); qErr != nil {
				w.lg.With(loggateway.SessionID(sess.ID)).Error("知识库写回重试队列入队失败（dead letter）",
					loggateway.StepID("knowledge.writeback.outbox_dead_letter"),
					loggateway.Err(qErr),
				)
			}
		}
	}
}

func (w *AutoMemoryWorker) maybeEnqueueReview(ctx context.Context, sess biz.Session, candidates []biz.FactWriteCandidate, writeRes biz.FactWriteBatchResult) {
	if w == nil || w.reviewQueue == nil {
		return
	}
	if writeRes.Added+writeRes.Updated == 0 {
		return
	}
	facts := writeBackFactsFromPipeline(candidates, writeRes.FactRows)
	if _, err := w.reviewQueue.EnqueueWriteBackReview(ctx, biz.KnowledgeWriteBackInput{
		Workspace: sess.WorkspaceID,
		SessionID: sess.ID,
		AgentID:   sess.AgentID,
		UserID:    sess.UserID,
		Facts:     facts,
	}); err != nil {
		w.lg.With(loggateway.SessionID(sess.ID)).Warn("知识库待确认写回入队失败（记忆主流程不受影响）",
			loggateway.StepID("knowledge.writeback.pending"),
			loggateway.Err(err),
		)
	}
}

func (w *AutoMemoryWorker) maybeProjectMemory(ctx context.Context, sess biz.Session) {
	if w == nil || w.memoryProj == nil {
		return
	}
	if strings.TrimSpace(sess.AgentID) == "" {
		return
	}
	if err := w.memoryProj.ProjectAgentMemory(ctx, sess.WorkspaceID, sess.AgentID); err != nil {
		w.lg.With(loggateway.SessionID(sess.ID)).Warn("agent 记忆投影失败（记忆主流程不受影响）",
			loggateway.StepID("knowledge.memory.project"),
			loggateway.Err(err),
		)
	}
}

func writeBackFactsFromPipeline(candidates []biz.FactWriteCandidate, rows [][]byte) []biz.KnowledgeWriteBackFact {
	fromRows := writeBackFactsFromRows(rows)
	if len(fromRows) == 0 {
		out := make([]biz.KnowledgeWriteBackFact, 0, len(candidates))
		for _, c := range candidates {
			out = append(out, biz.KnowledgeWriteBackFact{
				Statement:  c.Statement,
				FactKind:   c.FactKind,
				Confidence: c.Confidence,
				SourceKind: c.SourceKind,
				Tags:       parseFactTagsJSON(c.TagsJSON),
			})
		}
		return out
	}
	byStmt := make(map[string]biz.FactWriteCandidate, len(candidates))
	for _, c := range candidates {
		byStmt[strings.ToLower(strings.TrimSpace(c.Statement))] = c
	}
	for i := range fromRows {
		c, ok := byStmt[strings.ToLower(strings.TrimSpace(fromRows[i].Statement))]
		if !ok {
			continue
		}
		if fromRows[i].FactKind == "" {
			fromRows[i].FactKind = c.FactKind
		}
		if fromRows[i].Confidence <= 0 {
			fromRows[i].Confidence = c.Confidence
		}
		if fromRows[i].SourceKind == "" {
			fromRows[i].SourceKind = c.SourceKind
		}
		if len(fromRows[i].Tags) == 0 {
			fromRows[i].Tags = parseFactTagsJSON(c.TagsJSON)
		}
	}
	return fromRows
}

func writeBackFactsFromRows(rows [][]byte) []biz.KnowledgeWriteBackFact {
	out := make([]biz.KnowledgeWriteBackFact, 0, len(rows))
	for _, raw := range rows {
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		stmt, _ := m["statement"].(string)
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		kind, _ := m["fact_kind"].(string)
		id, _ := m["id"].(string)
		src, _ := m["source_kind"].(string)
		conf := jsonNumber(m["confidence"])
		tagsJSON, _ := m["tags_json"].(string)
		out = append(out, biz.KnowledgeWriteBackFact{
			FactID:     id,
			Statement:  stmt,
			FactKind:   kind,
			Confidence: conf,
			SourceKind: src,
			Tags:       parseFactTagsJSON(tagsJSON),
		})
	}
	return out
}

// parseFactTagsJSON 解析 memory_facts.tags_json（JSON 数组字符串）为标签切片；
// 非法输入降级为空（词条定位回退日记流水）。
func parseFactTagsJSON(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var tags []string
	if err := json.Unmarshal([]byte(raw), &tags); err != nil {
		return nil
	}
	out := tags[:0]
	for _, t := range tags {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// maybeIndexCrossModalFact embeds newly persisted visual_observation facts into
// the shared cross-modal vector store (SigLIP2 / VL) when configured.
func (w *AutoMemoryWorker) maybeIndexCrossModalFact(ctx context.Context, raw []byte, userID, agentID string) {
	_, _, _, cmUC, artLoader := w.snapshotRuntimeHooks()
	if w == nil || cmUC == nil || artLoader == nil || len(raw) == 0 {
		return
	}
	var row struct {
		ID           string `json:"id"`
		FactKind     string `json:"fact_kind"`
		Statement    string `json:"statement"`
		MetadataJSON string `json:"metadata_json"`
	}
	if json.Unmarshal(raw, &row) != nil {
		return
	}
	if biz.MemoryDomainForFactKind(row.FactKind) != biz.MemoryDomainMultimodal || strings.TrimSpace(row.ID) == "" {
		return
	}
	env := biz.ParseFactMetadataEnvelope(row.MetadataJSON)
	if len(env.Media) == 0 {
		return
	}
	for _, m := range env.Media {
		if m.Type != "image" || strings.TrimSpace(m.ArtifactID) == "" {
			continue
		}
		art, imgBytes, err := artLoader(ctx, m.ArtifactID, 0)
		if err != nil || len(imgBytes) == 0 || len(imgBytes) > 8<<20 {
			continue
		}
		mime := strings.TrimSpace(m.Mime)
		if mime == "" {
			mime = strings.TrimSpace(art.MimeType)
		}
		if err := cmUC.IndexVisualFact(ctx, row.ID, userID, agentID, m.ArtifactID, row.Statement, imgBytes, mime); err != nil {
			w.lg.Warn("auto_memory cross-modal visual index failed",
				loggateway.Str("fact_id", row.ID), loggateway.Str("artifact_id", m.ArtifactID), loggateway.Err(err))
		}
		break
	}
}
