package knowledge

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"aranea-agents/pkg/apierror"
)

// DefaultCollectionGuide D1：新建或未配置库说明时的默认规约模板（Karpathy 三层结构）。
func DefaultCollectionGuide(collectionName string) string {
	if strings.TrimSpace(collectionName) == "" {
		collectionName = "本知识库"
	}
	return fmt.Sprintf(`# %s · 知识库规约

## 1. 收录范围
- 甲档（知识）：方案、架构设计、评审报告、操作指南等长期资产。
- 乙档（参考）：代码仓库 README、AGENTS.md 等说明文档（仅词法索引）。
- 丙档（原料）：其余符合规则的原始资料（按需由 Agent 直接读取）。

## 2. 页面类型与命名
- plan / design / review / research / guide / reference / note
- 日期敏感文档使用 YYYY-MM-DD-标题.md，长期演进文档不带日期。

## 3. 收录与更新约定
- 收录新来源时，先生成来源摘要页，再更新相关实体页与综述页。
- 涉及事实冲突或高风险修改的变更必须进入审核队列，由人工确认。

## 4. 写作约定
- 关键结论须附带原文引用与更新日期；不得省略关键数字、阈值与前提条件。
`, collectionName)
}

// CatalogItem D2：目录页单条记录（每页一行摘要，按类型分组）。
type CatalogItem struct {
	DocID     string `json:"doc_id"`
	RelPath   string `json:"rel_path"`
	Title     string `json:"title"`
	DocType   string `json:"doc_type"`
	IndexTier string `json:"index_tier"`
	Summary   string `json:"summary"`
	UpdatedAt string `json:"updated_at"`
}

// CollectionCatalog D2：库级目录页结构。
type CollectionCatalog struct {
	CollectionID string                   `json:"collection_id"`
	TotalDocs    int                      `json:"total_docs"`
	Groups       map[string][]CatalogItem `json:"groups"`
	Markdown     string                   `json:"markdown"`
}

// WikiLogEntry D2 流水页 + D7 版本署名记录。
type WikiLogEntry struct {
	ID             int64    `json:"id"`
	CollectionID   string   `json:"collection_id"`
	Action         string   `json:"action"` // ingest / compile / save_answer / lint_batch / edit
	SourceRef      string   `json:"source_ref"`
	AffectedDocIDs []string `json:"affected_doc_ids"`
	ActorType      string   `json:"actor_type"` // human / agent / system
	ActorID        string   `json:"actor_id"`
	Summary        string   `json:"summary"`
	CheckPassRate  float64  `json:"check_pass_rate,omitempty"`
	CreatedAt      string   `json:"created_at"`
}

// CompilationCheckResult D4 编译丢失检查结果（2605.07068 WiCER）。
type CompilationCheckResult struct {
	TotalChecks  int      `json:"total_checks"`
	PassedChecks int      `json:"passed_checks"`
	PassRate     float64  `json:"pass_rate"`
	MissingFacts []string `json:"missing_facts,omitempty"`
}

var (
	headingRe     = regexp.MustCompile(`(?m)^#{1,3}\s+(.+)$`)
	metricTokenRe = regexp.MustCompile(`\b\d+(?:\.\d+)?(?:%|ms|s|GB|MB|KB|px|万|亿|次|条|篇)?\b`)
)

// VerifyCompilationCompleteness D4：从原文抽取关键结构锚点（标题与核心量化指标），
// 核对编译后的摘要/综述是否遗漏关键事实，输出通过率与待补回事实清单。
func VerifyCompilationCompleteness(sourceBody, compiledText string) CompilationCheckResult {
	anchors := extractFactAnchors(sourceBody)
	if len(anchors) == 0 {
		return CompilationCheckResult{TotalChecks: 0, PassedChecks: 0, PassRate: 1.0}
	}
	lowerCompiled := strings.ToLower(compiledText)
	passed := 0
	var missing []string
	for _, a := range anchors {
		if strings.Contains(lowerCompiled, strings.ToLower(a)) {
			passed++
		} else {
			missing = append(missing, a)
		}
	}
	return CompilationCheckResult{
		TotalChecks:  len(anchors),
		PassedChecks: passed,
		PassRate:     float64(passed) / float64(len(anchors)),
		MissingFacts: missing,
	}
}

func extractFactAnchors(body string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if len([]rune(s)) < 2 {
			return
		}
		k := strings.ToLower(s)
		if _, ok := seen[k]; ok {
			return
		}
		seen[k] = struct{}{}
		out = append(out, s)
	}
	for _, m := range headingRe.FindAllStringSubmatch(body, 8) {
		if len(m) > 1 {
			title := strings.TrimSpace(m[1])
			// 去掉章节编号前缀（如 "1.2 "）
			if idx := strings.Index(title, " "); idx > 0 && idx <= 5 {
				title = strings.TrimSpace(title[idx+1:])
			}
			add(title)
		}
	}
	for _, tok := range metricTokenRe.FindAllString(body, 8) {
		if len(tok) >= 2 {
			add(tok)
		}
	}
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}

// CompileChangeItem D3 收录来源变更集里的单页变更项。
type CompileChangeItem struct {
	TargetDocID string `json:"target_doc_id,omitempty"`
	TargetPath  string `json:"target_path"`
	ChangeKind  string `json:"change_kind"` // create_summary / update_entity / update_overview
	RiskLevel   string `json:"risk_level"`  // low / high
	Summary     string `json:"summary"`
	DiffPreview string `json:"diff_preview"`
}

// CompileChangeSet D3 收录一份来源生成的结构化变更集。
type CompileChangeSet struct {
	CollectionID string                 `json:"collection_id"`
	SourceDocID  string                 `json:"source_doc_id"`
	SourcePath   string                 `json:"source_path"`
	Items        []CompileChangeItem    `json:"items"`
	CheckResult  CompilationCheckResult `json:"check_result"`
}

// SaveAnswerRequest D5 对话答案存回知识库请求。
type SaveAnswerRequest struct {
	CollectionID   string   `json:"collection_id"`
	Title          string   `json:"title"`
	AnswerMarkdown string   `json:"answer_markdown"`
	SessionID      string   `json:"session_id"`
	Citations      []string `json:"citations,omitempty"`
	ActorID        string   `json:"actor_id,omitempty"`
}

// LintIssueItem D6 体检报告页中的单条异常项。
type LintIssueItem struct {
	Kind      string `json:"kind"` // conflict / stale / orphan / missing_summary / error / pending_vision / oversize
	DocID     string `json:"doc_id,omitempty"`
	RelPath   string `json:"rel_path,omitempty"`
	Message   string `json:"message"`
	Action    string `json:"action,omitempty"` // retry / exclude_dir / configure_vision / generate_summary / review
	UpdatedAt string `json:"updated_at,omitempty"`
}

// CollectionLintReport D6 体检报告与 E2 告警清单的统一数据结构。
type CollectionLintReport struct {
	CollectionID        string          `json:"collection_id"`
	SyncState           string          `json:"sync_state"`
	SyncError           string          `json:"sync_error"`
	LastSyncAt          string          `json:"last_sync_at"`
	TierCounts          TierCounts      `json:"tier_counts"`
	TotalDocs           int             `json:"total_docs"`
	IndexedDocs         int             `json:"indexed_docs"`
	ErrorDocs           int             `json:"error_docs"`
	PendingVisionDocs   int             `json:"pending_vision_docs"`
	StaleDocs           int             `json:"stale_docs"`
	OrphanDocs          int             `json:"orphan_docs"`
	MissingSummaryAlpha int             `json:"missing_summary_alpha"`
	PendingProposals    int             `json:"pending_proposals"`
	Issues              []LintIssueItem `json:"issues"`
	// VisionQueue 图片识别后台队列（进程级）；CompileJob 本库最近一次知识编译进度（服务层填充）。
	VisionQueue *QueueInfo `json:"vision_queue,omitempty"`
	CompileJob  any        `json:"compile_job,omitempty"`
}

// QueueInfo 后台队列状态。
type QueueInfo struct {
	Pending  int `json:"pending"`
	InFlight int `json:"in_flight"`
	Done     int `json:"done"`
	Failed   int `json:"failed"`
}

// DocumentChunkView E3 文档分段检查器单块视图。
type DocumentChunkView struct {
	ID         string `json:"id"`
	ChunkIndex int    `json:"chunk_index"`
	Content    string `json:"content"`
	CharCount  int    `json:"char_count"`
	HasVector  bool   `json:"has_vector"`
	CitedCount int    `json:"cited_count"`
	ChunkRole  string `json:"chunk_role"`
}

// HitTestCase E5 服务端金标问题与坏例记录。
type HitTestCase struct {
	ID             string   `json:"id"`
	CollectionID   string   `json:"collection_id"`
	Query          string   `json:"query"`
	ExpectedDocIDs []string `json:"expected_doc_ids"`
	ExpectedChunks []string `json:"expected_chunks,omitempty"`
	Kind           string   `json:"kind"` // gold / bad_case
	Note           string   `json:"note,omitempty"`
	LastHitRate    float64  `json:"last_hit_rate,omitempty"`
	LastRunAt      string   `json:"last_run_at,omitempty"`
	CreatedAt      string   `json:"created_at,omitempty"`
}

// CompilationRepo 6.D 编译层 + E2/E3/E5 扩展仓储端口。
type CompilationRepo interface {
	GetCollectionGuide(ctx context.Context, collectionID string) (string, error)
	UpdateCollectionGuide(ctx context.Context, collectionID, guideMarkdown string) error
	BuildCollectionCatalog(ctx context.Context, collectionID string, limit int) (CollectionCatalog, error)
	AppendWikiLog(ctx context.Context, entry WikiLogEntry) (WikiLogEntry, error)
	ListWikiLogs(ctx context.Context, collectionID string, limit int) ([]WikiLogEntry, error)
	GetCollectionLintReport(ctx context.Context, collectionID string, issueLimit int) (CollectionLintReport, error)
	ListDocumentChunkViews(ctx context.Context, docID string, limit int) ([]DocumentChunkView, error)
	ListHitTestCases(ctx context.Context, collectionID string) ([]HitTestCase, error)
	UpsertHitTestCase(ctx context.Context, c HitTestCase) (HitTestCase, error)
	DeleteHitTestCase(ctx context.Context, id string) error
	// GetHitTestCaseCollection 返回用例所属库（删除前做库级写权限校验用）。
	GetHitTestCaseCollection(ctx context.Context, id string) (string, error)
}

// GetCollectionGuide D1：读取库说明（为空时返回默认规约模板）。
func (u *Usecase) GetCollectionGuide(ctx context.Context, collectionID string) (string, error) {
	col, err := u.GetCollection(ctx, collectionID)
	if err != nil {
		return "", err
	}
	if u.compilation != nil {
		if g, err := u.compilation.GetCollectionGuide(ctx, collectionID); err == nil && strings.TrimSpace(g) != "" {
			return g, nil
		}
	}
	return DefaultCollectionGuide(col.Name), nil
}

// UpdateCollectionGuide D1：保存库说明并记录流水署名（D7）。
func (u *Usecase) UpdateCollectionGuide(ctx context.Context, collectionID, guideMarkdown, actorID string) error {
	if u.compilation == nil {
		return nil
	}
	if err := u.compilation.UpdateCollectionGuide(ctx, collectionID, guideMarkdown); err != nil {
		return err
	}
	_, _ = u.compilation.AppendWikiLog(ctx, WikiLogEntry{
		CollectionID: collectionID,
		Action:       "edit_guide",
		ActorType:    "human",
		ActorID:      actorID,
		Summary:      "更新知识库规约说明",
	})
	return nil
}

// BuildCollectionCatalog D2：生成库级目录页（每页一行摘要，按类型分组）。
func (u *Usecase) BuildCollectionCatalog(ctx context.Context, collectionID string, limit int) (CollectionCatalog, error) {
	if u.compilation == nil {
		return CollectionCatalog{CollectionID: collectionID}, nil
	}
	return u.compilation.BuildCollectionCatalog(ctx, collectionID, limit)
}

// AppendWikiLog / ListWikiLogs D2 + D7：写入/查询知识库流水页与版本署名。
func (u *Usecase) AppendWikiLog(ctx context.Context, entry WikiLogEntry) (WikiLogEntry, error) {
	if u.compilation == nil {
		return entry, nil
	}
	return u.compilation.AppendWikiLog(ctx, entry)
}

func (u *Usecase) ListWikiLogs(ctx context.Context, collectionID string, limit int) ([]WikiLogEntry, error) {
	if u.compilation == nil {
		return nil, nil
	}
	return u.compilation.ListWikiLogs(ctx, collectionID, limit)
}

// BuildCompileChangeSet D3 + D4：基于指定来源文档构建编译变更集，并执行 WiCER 事实丢失检查。
func (u *Usecase) BuildCompileChangeSet(ctx context.Context, collectionID, sourceDocID, actorType, actorID string) (CompileChangeSet, error) {
	doc, err := u.GetDocument(ctx, sourceDocID)
	if err != nil {
		return CompileChangeSet{}, err
	}
	srcPath := doc.RelPath
	if srcPath == "" {
		srcPath = doc.Source
	}
	summaryBody := doc.Summary
	if strings.TrimSpace(summaryBody) == "" {
		summaryBody = doc.ContentText
		if runes := []rune(summaryBody); len(runes) > 600 {
			summaryBody = string(runes[:600])
		}
	}
	check := VerifyCompilationCompleteness(doc.ContentText, summaryBody)
	risk := "low"
	if check.PassRate < 0.7 {
		risk = "high"
	}
	cs := CompileChangeSet{
		CollectionID: collectionID,
		SourceDocID:  doc.ID,
		SourcePath:   srcPath,
		CheckResult:  check,
		Items: []CompileChangeItem{
			{
				TargetDocID: doc.ID,
				TargetPath:  "wiki/summaries/" + srcPath,
				ChangeKind:  "create_summary",
				RiskLevel:   risk,
				Summary:     fmt.Sprintf("为 %s 生成来源摘要页（事实核对通过率 %.0f%%）", srcPath, check.PassRate*100),
				DiffPreview: summaryBody,
			},
		},
	}
	if u.compilation != nil {
		if actorType == "" {
			actorType = "agent"
		}
		_, _ = u.compilation.AppendWikiLog(ctx, WikiLogEntry{
			CollectionID:   collectionID,
			Action:         "compile",
			SourceRef:      srcPath,
			AffectedDocIDs: []string{doc.ID},
			ActorType:      actorType,
			ActorID:        actorID,
			Summary:        fmt.Sprintf("编译来源 %s：核对通过率 %.0f%%（缺失 %d 项）", srcPath, check.PassRate*100, len(check.MissingFacts)),
			CheckPassRate:  check.PassRate,
		})
	}
	return cs, nil
}

// SaveAnswerAsPage D5 + D7：将对话里的知识库答案存回为带来源与引用署名的文档页。
//
// 只存回团队库（数据库为准）：走 CreateTeamDocument + UpdateTeamDocumentContent，与工作台新建笔记
// 同一路径（CAS 写入 + 块索引 + 检索索引重放），存回后立即可检索。本地文件夹库不直接插文档行——
// 磁盘上没有对应文件，下一轮同步会把它当成外部删除；测试阶段本地库为只读挂载。
func (u *Usecase) SaveAnswerAsPage(ctx context.Context, req SaveAnswerRequest) (Document, error) {
	col, err := u.GetCollection(ctx, req.CollectionID)
	if err != nil {
		return Document{}, err
	}
	if strings.TrimSpace(col.RootPath) != "" {
		return Document{}, apierror.BadRequest(apierror.DomainKnowledge,
			"answers can only be saved to a team library; local folder libraries are read-only here")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "问答沉淀"
	}
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("type: note\n")
	if req.SessionID != "" {
		b.WriteString("source_session: " + sanitizeFrontmatterValue(req.SessionID) + "\n")
	}
	if req.ActorID != "" {
		b.WriteString("author: " + sanitizeFrontmatterValue(req.ActorID) + "\n")
	}
	b.WriteString("---\n\n# " + strings.ReplaceAll(title, "\n", " ") + "\n\n")
	b.WriteString(strings.TrimSpace(req.AnswerMarkdown))
	if len(req.Citations) > 0 {
		b.WriteString("\n\n## 参考来源\n")
		for _, c := range req.Citations {
			b.WriteString("- " + strings.ReplaceAll(c, "\n", " ") + "\n")
		}
	}
	body := b.String()

	base := "wiki/answers/" + time.Now().Format("2006-01-02") + "-" + answerFileSlug(title)
	var doc Document
	for attempt := 0; attempt < 3; attempt++ {
		rel := base + ".md"
		if attempt > 0 {
			rel = fmt.Sprintf("%s-%d.md", base, attempt+1)
		}
		doc, err = u.CreateTeamDocument(ctx, col.ID, rel)
		if err == nil || !apierror.IsCode(err, apierror.CodeConflict) {
			break
		}
	}
	if err != nil {
		return Document{}, err
	}
	saved, conflicted, err := u.UpdateTeamDocumentContent(ctx, doc.ID, body, doc.ContentHash)
	if err != nil {
		return Document{}, err
	}
	if conflicted {
		return Document{}, apierror.Conflict(apierror.DomainKnowledge, "answer page changed while saving")
	}
	if u.compilation != nil {
		_, _ = u.compilation.AppendWikiLog(ctx, WikiLogEntry{
			CollectionID:   req.CollectionID,
			Action:         "save_answer",
			SourceRef:      req.SessionID,
			AffectedDocIDs: []string{saved.ID},
			ActorType:      "human",
			ActorID:        req.ActorID,
			Summary:        "从对话存回知识页：" + title,
		})
	}
	return saved, nil
}

// answerFileSlug 把答案标题变成安全的文件名片段：路径分隔符与保留字符换成连字符，
// 去掉控制字符，限长 60 字。
func answerFileSlug(title string) string {
	var b strings.Builder
	n := 0
	for _, r := range title {
		if n >= 60 {
			break
		}
		switch {
		case strings.ContainsRune(`/\:*?"<>| `+"\t", r):
			b.WriteRune('-')
		case r < 0x20 || r == 0x7f:
			continue
		default:
			b.WriteRune(r)
		}
		n++
	}
	out := strings.Trim(b.String(), ".-")
	if out == "" {
		return "answer"
	}
	return out
}

// sanitizeFrontmatterValue 保证写入 frontmatter 的值是单行、不含文档分隔符。
func sanitizeFrontmatterValue(v string) string {
	v = strings.NewReplacer("\n", " ", "\r", " ", "---", "-").Replace(v)
	return strings.TrimSpace(v)
}

// GetCollectionLintReport D6 + E2：获取库级健康体检报告与告警清单。
func (u *Usecase) GetCollectionLintReport(ctx context.Context, collectionID string, issueLimit int) (CollectionLintReport, error) {
	if u.compilation == nil {
		return CollectionLintReport{CollectionID: collectionID}, nil
	}
	return u.compilation.GetCollectionLintReport(ctx, collectionID, issueLimit)
}

// batchResolveMaxProposals 单次批量处置上限（防止误操作一次性处置海量提案）。
const batchResolveMaxProposals = 2000

// BatchResolvePendingProposals D6：批量处置待审治理提案（如 41 条主题聚合一键处理）。
// 逐条复用 ResolveGovernanceProposal：行锁、处置动作、终态与派生索引重放与单条二审同一路径，
// 批准（applied）会真实执行治理动作，驳回（rejected）不产生副作用。不直接改状态列。
func (u *Usecase) BatchResolvePendingProposals(ctx context.Context, collectionID, kind, decision, actorID string) (int, error) {
	if strings.TrimSpace(collectionID) == "" {
		return 0, ErrCollectionIDRequired
	}
	var target string
	switch strings.ToLower(strings.TrimSpace(decision)) {
	case "dismiss", "dismissed", "reject", "rejected":
		target = ProposalStatusRejected
	case "approve", "approved", "apply", "applied":
		target = ProposalStatusApplied
	default:
		return 0, apierror.BadRequest(apierror.DomainKnowledge, fmt.Sprintf("invalid batch decision %q", decision))
	}
	kind = strings.TrimSpace(kind)
	// 先收齐待处置 ID（处置会让提案离开 pending 集合，边翻页边处置会漏页）。
	var ids []int64
	for offset := 0; len(ids) < batchResolveMaxProposals; offset += 200 {
		views, _, err := u.ListGovernanceProposals(ctx, collectionID, ProposalStatusPending, 200, offset)
		if err != nil {
			return 0, err
		}
		for _, v := range views {
			if kind == "" || v.Kind == kind {
				ids = append(ids, v.ID)
			}
		}
		if len(views) < 200 {
			break
		}
	}
	n := 0
	var firstErr error
	for _, id := range ids {
		if err := u.ResolveGovernanceProposal(ctx, id, target); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		n++
	}
	if n == 0 && firstErr != nil {
		return 0, firstErr
	}
	if n > 0 && u.compilation != nil {
		_, _ = u.compilation.AppendWikiLog(ctx, WikiLogEntry{
			CollectionID: collectionID,
			Action:       "lint_batch",
			ActorType:    "human",
			ActorID:      actorID,
			Summary:      fmt.Sprintf("批量处置 %d 条待审提案（类型=%s，决定=%s）", n, kind, decision),
		})
	}
	return n, nil
}

// ListDocumentChunkViews E3：列出文档的分段检查器视图（字数、是否有向量、被引用次数）。
func (u *Usecase) ListDocumentChunkViews(ctx context.Context, docID string, limit int) ([]DocumentChunkView, error) {
	if u.compilation == nil {
		return nil, nil
	}
	return u.compilation.ListDocumentChunkViews(ctx, docID, limit)
}

// ListHitTestCases / UpsertHitTestCase / DeleteHitTestCase E5：服务端金标问题与坏例管理。
func (u *Usecase) ListHitTestCases(ctx context.Context, collectionID string) ([]HitTestCase, error) {
	if u.compilation == nil {
		return nil, nil
	}
	return u.compilation.ListHitTestCases(ctx, collectionID)
}

func (u *Usecase) UpsertHitTestCase(ctx context.Context, c HitTestCase) (HitTestCase, error) {
	if u.compilation == nil {
		return c, nil
	}
	return u.compilation.UpsertHitTestCase(ctx, c)
}

func (u *Usecase) DeleteHitTestCase(ctx context.Context, id string) error {
	if u.compilation == nil {
		return nil
	}
	return u.compilation.DeleteHitTestCase(ctx, id)
}

// GetHitTestCaseCollection 返回用例所属库 ID；未接线时返回 NotFound。
func (u *Usecase) GetHitTestCaseCollection(ctx context.Context, id string) (string, error) {
	if u.compilation == nil {
		return "", apierror.NotFound(apierror.DomainKnowledge, "hit test case not found")
	}
	return u.compilation.GetHitTestCaseCollection(ctx, id)
}
