package knowledge

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

// ExtractTaskKind 表示后台抽取任务类型（B3/B6）。
type ExtractTaskKind string

const (
	ExtractTaskEntity   ExtractTaskKind = "entity"
	ExtractTaskRelation ExtractTaskKind = "relation"
	ExtractTaskSummary  ExtractTaskKind = "summary"
)

// ExtractTask 一条待执行的甲档后台抽取任务（B3）。
type ExtractTask struct {
	Kind         ExtractTaskKind
	CollectionID string
	DocID        string
	RootPath     string
	RelPath      string
	Priority     int // 越大越优先（如按最近访问热度）
	EnqueuedAt   time.Time
}

// ExtractQueueStats 暴露给观测与设置页的队列状态与当日用量（B3 验收项）。
type ExtractQueueStats struct {
	Pending       int `json:"pending"`
	InFlight      int `json:"in_flight"`
	MaxConcurrent int `json:"max_concurrent"`
	DailyBudget   int `json:"daily_budget"` // <=0 表示不限金额/次数预算（仅限并发，按 D5 拍板）
	DailyUsed     int `json:"daily_used"`
	TotalDone     int `json:"total_done"`
	TotalFailed   int `json:"total_failed"`
}

// ExtractQueueConfig 队列运行参数。
type ExtractQueueConfig struct {
	MaxConcurrent int // 并发上限（默认 2，保护本机 35B 模型）
	DailyBudget   int // 每日任务数上限，<=0 表示不设每日次数上限
	MaxQueueSize  int // 队列容量上限（默认 10000）
}

// ExtractQueue B3 有界并发 + 优先级 + 去重 + 每日预算的后台抽取队列。
// 取代原先每篇文档直接起 goroutine 调大模型的无闸门模式（P1-7）。
type ExtractQueue struct {
	cfg     ExtractQueueConfig
	lg      loggateway.Logger
	handler func(ctx context.Context, task ExtractTask) error

	mu          sync.Mutex
	pending     []ExtractTask
	dedup       map[string]struct{}
	inFlight    int
	dailyDay    string
	dailyUsed   int
	totalDone   int
	totalFailed int
	notifyCh    chan struct{}
	started     bool
}

// NewExtractQueue 构造抽取队列。
func NewExtractQueue(cfg ExtractQueueConfig, handler func(ctx context.Context, task ExtractTask) error, lg loggateway.Logger) *ExtractQueue {
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = 2
	}
	if cfg.MaxQueueSize <= 0 {
		cfg.MaxQueueSize = 10000
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &ExtractQueue{
		cfg:      cfg,
		lg:       lg.With(loggateway.Domain("knowledge")),
		handler:  handler,
		dedup:    make(map[string]struct{}),
		dailyDay: time.Now().UTC().Format("2006-01-02"),
		notifyCh: make(chan struct{}, 1),
	}
}

func taskKey(t ExtractTask) string {
	if t.DocID != "" {
		return string(t.Kind) + ":" + t.CollectionID + ":" + t.DocID
	}
	return string(t.Kind) + ":" + t.RootPath + ":" + t.RelPath
}

// Enqueue 将任务加入优先级队列；相同任务自动去重，队列满时丢弃最低优先级项。
func (q *ExtractQueue) Enqueue(t ExtractTask) bool {
	if q == nil || q.handler == nil {
		return false
	}
	if t.EnqueuedAt.IsZero() {
		t.EnqueuedAt = time.Now().UTC()
	}
	key := taskKey(t)

	q.mu.Lock()
	if _, exists := q.dedup[key]; exists {
		q.mu.Unlock()
		return false
	}
	if len(q.pending) >= q.cfg.MaxQueueSize {
		// 队列已满：淘汰尾部最低优先级任务
		evicted := q.pending[len(q.pending)-1]
		delete(q.dedup, taskKey(evicted))
		q.pending = q.pending[:len(q.pending)-1]
	}
	q.dedup[key] = struct{}{}
	q.pending = append(q.pending, t)
	sort.SliceStable(q.pending, func(i, j int) bool {
		if q.pending[i].Priority != q.pending[j].Priority {
			return q.pending[i].Priority > q.pending[j].Priority
		}
		return q.pending[i].EnqueuedAt.Before(q.pending[j].EnqueuedAt)
	})
	q.mu.Unlock()

	select {
	case q.notifyCh <- struct{}{}:
	default:
	}
	return true
}

// Start 启动固定数量的后台工作协程（幂等）。
func (q *ExtractQueue) Start(ctx context.Context) {
	if q == nil {
		return
	}
	q.mu.Lock()
	if q.started {
		q.mu.Unlock()
		return
	}
	q.started = true
	q.mu.Unlock()

	for i := 0; i < q.cfg.MaxConcurrent; i++ {
		safego.Go(ctx, "knowledge.extract_queue.worker", func() {
			q.workerLoop(ctx)
		})
	}
}

func (q *ExtractQueue) workerLoop(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		task, ok := q.popNext()
		if ok {
			err := q.handler(ctx, task)
			q.mu.Lock()
			q.inFlight--
			if err != nil {
				q.totalFailed++
				q.lg.Warn("knowledge extract queue task failed",
					loggateway.Str("kind", string(task.Kind)),
					loggateway.Str("collection_id", task.CollectionID),
					loggateway.Str("doc_id", task.DocID),
					loggateway.Err(err),
				)
			} else {
				q.totalDone++
			}
			q.mu.Unlock()
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-q.notifyCh:
		case <-ticker.C:
		}
	}
}

func (q *ExtractQueue) popNext() (ExtractTask, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	today := time.Now().UTC().Format("2006-01-02")
	if q.dailyDay != today {
		q.dailyDay = today
		q.dailyUsed = 0
	}
	if len(q.pending) == 0 {
		return ExtractTask{}, false
	}
	if q.cfg.DailyBudget > 0 && q.dailyUsed >= q.cfg.DailyBudget {
		return ExtractTask{}, false
	}
	task := q.pending[0]
	q.pending = q.pending[1:]
	delete(q.dedup, taskKey(task))
	q.inFlight++
	q.dailyUsed++
	return task, true
}

// Stats 返回当前队列长度与当日用量（B3）。
func (q *ExtractQueue) Stats() ExtractQueueStats {
	if q == nil {
		return ExtractQueueStats{}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return ExtractQueueStats{
		Pending:       len(q.pending),
		InFlight:      q.inFlight,
		MaxConcurrent: q.cfg.MaxConcurrent,
		DailyBudget:   q.cfg.DailyBudget,
		DailyUsed:     q.dailyUsed,
		TotalDone:     q.totalDone,
		TotalFailed:   q.totalFailed,
	}
}

// BuildLightweightSummaryAndType B6：从文档路径与正文生成一行摘要与文档类型（零模型依赖兜底，
// 保证甲档文档 90%+ 具备摘要卡与文档类型，便于目录页与按类型分组）。
func BuildLightweightSummaryAndType(relPath, body string) (summary, docType string) {
	docType = inferDocTypeFromPath(relPath)
	summary = extractOneLineSummary(body)
	return summary, docType
}

func inferDocTypeFromPath(relPath string) string {
	lower := strings.ToLower(filepath.ToSlash(relPath))
	switch {
	case strings.Contains(lower, "/plan/") || strings.Contains(lower, "方案") || strings.Contains(lower, "roadmap"):
		return "plan"
	case strings.Contains(lower, "/design/") || strings.Contains(lower, "设计") || strings.Contains(lower, "adr"):
		return "design"
	case strings.Contains(lower, "/review/") || strings.Contains(lower, "评审") || strings.Contains(lower, "复盘"):
		return "review"
	case strings.Contains(lower, "/research/") || strings.Contains(lower, "调研") || strings.Contains(lower, "poc"):
		return "research"
	case strings.Contains(lower, "/guide/") || strings.Contains(lower, "手册") || strings.Contains(lower, "指南") || strings.HasSuffix(lower, "readme.md"):
		return "guide"
	case strings.Contains(lower, "/reference/") || strings.Contains(lower, "参考"):
		return "reference"
	default:
		return "note"
	}
}

func extractOneLineSummary(body string) string {
	lines := strings.Split(body, "\n")
	var title, firstPara string
	inFence := false
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "```") {
			inFence = !inFence
			continue
		}
		if inFence || line == "" || line == "---" || strings.HasPrefix(line, "|") {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if title == "" {
				title = strings.TrimSpace(strings.TrimLeft(line, "#"))
			}
			continue
		}
		cleaned := strings.TrimSpace(strings.TrimPrefix(line, ">"))
		if cleaned != "" {
			firstPara = cleaned
			break
		}
	}
	out := firstPara
	if title != "" && firstPara != "" && !strings.Contains(firstPara, title) {
		out = title + "：" + firstPara
	} else if out == "" {
		out = title
	}
	runes := []rune(out)
	if len(runes) > 160 {
		out = string(runes[:160]) + "…"
	}
	return out
}

// RefreshDocSummaryIfStale B6：为甲档文档生成并回写一行摘要与 doc_type（若摘要已最新则跳过）。
func RefreshDocSummaryIfStale(ctx context.Context, uc *bizknowledge.Usecase, collectionID, docID string) error {
	if uc == nil || docID == "" {
		return nil
	}
	doc, err := uc.GetDocument(ctx, docID)
	if err != nil {
		return err
	}
	if !bizknowledge.SummaryStale(doc.ContentText, doc.SummaryHash) && doc.Summary != "" && doc.DocType != "" {
		return nil
	}
	summary, docType := BuildLightweightSummaryAndType(doc.RelPath, doc.ContentText)
	if summary == "" && docType == "" {
		return nil
	}
	if doc.DocType != "" {
		docType = doc.DocType
	}
	return uc.UpdateDocumentSyncMeta(ctx, doc.ID, bizknowledge.DocumentSyncMeta{
		ContentHash: doc.ContentHash,
		Summary:     summary,
		SummaryHash: bizknowledge.HashContent(doc.ContentText),
		Tags:        doc.Tags,
		DocType:     docType,
	})
}
