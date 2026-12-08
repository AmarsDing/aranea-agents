package knowledge

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

// 知识编译（D3/D4 真正落地，12-08）：把原始资料逐篇编成「来源摘要页」，写进与源库配对的
// 团队库「<源库名> · 知识编译」，原始资料不改动。每页带一句话摘要、要点、关键事实、涉及对象，
// 并做事实丢失检查（WiCER 思路：抽出原文里的数字、日期、版本、标识，核对编译稿是否保留；
// 保留率低于阈值时把漏掉的事实交给模型补一轮）。手动发起、后台执行、进度可查。

const (
	compileTargetSuffix   = " · 知识编译"
	compileSourceMaxRunes = 20000 // 单篇送入模型的正文上限（约 1.3 万 token）
	compileRepairBelow    = 0.7   // 事实保留率低于此值时补一轮
	compileMaxMissing     = 20    // 补漏时最多列出的遗漏事实
	compileCallTimeout    = 4 * time.Minute
	compileRecentErrors   = 8
)

// CompileRequest 发起一次编译：整库、某个目录前缀或指定文档；Limit 限制篇数；Force 忽略「已是最新」跳过。
type CompileRequest struct {
	CollectionID string   `json:"collection_id"`
	PathPrefix   string   `json:"path_prefix,omitempty"`
	DocIDs       []string `json:"doc_ids,omitempty"`
	Limit        int      `json:"limit,omitempty"`
	Force        bool     `json:"force,omitempty"`
}

// CompileJobView 编译任务进度（接口直接返回）。
type CompileJobView struct {
	ID                 string   `json:"id"`
	CollectionID       string   `json:"collection_id"`
	TargetCollectionID string   `json:"target_collection_id"`
	TargetName         string   `json:"target_name"`
	Scope              string   `json:"scope"`
	Status             string   `json:"status"` // running / done / cancelled / failed
	Total              int      `json:"total"`
	Done               int      `json:"done"`
	Skipped            int      `json:"skipped"`
	Failed             int      `json:"failed"`
	Current            string   `json:"current,omitempty"`
	AvgPassRate        float64  `json:"avg_pass_rate"`
	Repaired           int      `json:"repaired"`
	StartedAt          string   `json:"started_at"`
	UpdatedAt          string   `json:"updated_at"`
	FinishedAt         string   `json:"finished_at,omitempty"`
	EtaSeconds         int      `json:"eta_seconds,omitempty"`
	Message            string   `json:"message,omitempty"`
	RecentErrors       []string `json:"recent_errors,omitempty"`
}

type compileJob struct {
	view     CompileJobView
	cancel   context.CancelFunc
	started  time.Time
	passSum  float64
	passN    int
	spentSec float64
}

// CompileRunner 管理各库的编译任务（每个源库同时只跑一个）。
type CompileRunner struct {
	uc      *bizknowledge.Usecase
	llm     biz.LLMCaller
	sys     RefineLLMSettingsGetter
	catalog LLMCatalogLister
	lg      loggateway.Logger

	mu   sync.Mutex
	jobs map[string]*compileJob // 源库 ID → 最近一次任务
}

// NewCompileRunner 构造编译器；llm 为 nil 时 Start 返回 Unavailable。
func NewCompileRunner(uc *bizknowledge.Usecase, llm biz.LLMCaller, sys RefineLLMSettingsGetter, catalog LLMCatalogLister, lg loggateway.Logger) *CompileRunner {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &CompileRunner{uc: uc, llm: llm, sys: sys, catalog: catalog, lg: lg.With(loggateway.Domain("knowledge")), jobs: map[string]*compileJob{}}
}

// Current 返回该库最近一次任务的进度。
func (r *CompileRunner) Current(collectionID string) (CompileJobView, bool) {
	if r == nil {
		return CompileJobView{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[collectionID]
	if !ok {
		return CompileJobView{}, false
	}
	return j.snapshot(), true
}

// Cancel 取消该库正在跑的任务；已在调用中的那一篇会等模型返回后停下。
func (r *CompileRunner) Cancel(collectionID string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[collectionID]
	if !ok || j.view.Status != "running" {
		return false
	}
	j.cancel()
	j.view.Message = "正在取消（等当前这篇结束）"
	return true
}

// Start 发起编译。ctx 需带调用方身份与工作区（页面署名、可见性都按调用方算）；
// 后台执行脱离请求的取消信号，但保留这些上下文值。
func (r *CompileRunner) Start(ctx context.Context, req CompileRequest) (CompileJobView, error) {
	if r == nil || r.uc == nil || r.llm == nil {
		return CompileJobView{}, apierror.Unavailable(apierror.DomainKnowledge, "knowledge compiler not configured (no LLM)")
	}
	src, err := r.uc.GetCollection(ctx, req.CollectionID)
	if err != nil {
		return CompileJobView{}, err
	}
	if strings.HasSuffix(src.Name, compileTargetSuffix) {
		return CompileJobView{}, apierror.BadRequest(apierror.DomainKnowledge, "compile target library cannot be compiled again")
	}
	if _, _, err := ResolveLLM(ctx, r.sys, r.catalog, "knowledge compile", r.lg); err != nil {
		return CompileJobView{}, err
	}
	docs, err := r.selectDocs(ctx, req)
	if err != nil {
		return CompileJobView{}, err
	}
	if len(docs) == 0 {
		return CompileJobView{}, apierror.BadRequest(apierror.DomainKnowledge, "no indexed documents in scope")
	}

	r.mu.Lock()
	if j, ok := r.jobs[src.ID]; ok && j.view.Status == "running" {
		view := j.snapshot()
		r.mu.Unlock()
		return view, apierror.Conflict(apierror.DomainKnowledge, "a compile job is already running for this library")
	}
	r.mu.Unlock()

	target, err := r.ensureTarget(ctx, src)
	if err != nil {
		return CompileJobView{}, err
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	now := time.Now()
	j := &compileJob{
		cancel:  cancel,
		started: now,
		view: CompileJobView{
			ID:                 newCompileJobID(),
			CollectionID:       src.ID,
			TargetCollectionID: target.ID,
			TargetName:         target.Name,
			Scope:              describeCompileScope(req),
			Status:             "running",
			Total:              len(docs),
			StartedAt:          now.UTC().Format(time.RFC3339),
			UpdatedAt:          now.UTC().Format(time.RFC3339),
		},
	}
	r.mu.Lock()
	r.jobs[src.ID] = j
	view := j.snapshot()
	r.mu.Unlock()

	safego.Go(runCtx, "knowledge.compile_job", func() {
		r.run(runCtx, j, src, target, docs, req.Force)
	})
	return view, nil
}

func (j *compileJob) snapshot() CompileJobView {
	v := j.view
	v.RecentErrors = append([]string(nil), j.view.RecentErrors...)
	if j.passN > 0 {
		v.AvgPassRate = j.passSum / float64(j.passN)
	}
	processed := v.Done + v.Skipped + v.Failed
	if v.Status == "running" && processed > 0 && v.Done > 0 {
		per := j.spentSec / float64(v.Done)
		v.EtaSeconds = int(per * float64(v.Total-processed))
	}
	return v
}

func (r *CompileRunner) update(j *compileJob, fn func(*compileJob)) {
	r.mu.Lock()
	fn(j)
	j.view.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	r.mu.Unlock()
}

func (r *CompileRunner) run(ctx context.Context, j *compileJob, src, target bizknowledge.Collection, docs []bizknowledge.Document, force bool) {
	r.lg.Info("knowledge compile job started",
		loggateway.StepID("knowledge.compile.start"),
		loggateway.Str("collection_id", src.ID),
		loggateway.Int("docs", len(docs)))
	for _, d := range docs {
		if ctx.Err() != nil {
			break
		}
		rel := docDisplayPath(d)
		r.update(j, func(j *compileJob) { j.view.Current = rel })
		t0 := time.Now()
		outcome, pass, repaired, err := r.compileOne(ctx, src, target, d, force)
		elapsed := time.Since(t0).Seconds()
		r.update(j, func(j *compileJob) {
			switch {
			case err != nil:
				j.view.Failed++
				msg := fmt.Sprintf("%s：%v", rel, err)
				j.view.RecentErrors = append(j.view.RecentErrors, truncateRunes(msg, 300))
				if len(j.view.RecentErrors) > compileRecentErrors {
					j.view.RecentErrors = j.view.RecentErrors[len(j.view.RecentErrors)-compileRecentErrors:]
				}
			case outcome == "skipped":
				j.view.Skipped++
			default:
				j.view.Done++
				j.spentSec += elapsed
				j.passSum += pass
				j.passN++
				if repaired {
					j.view.Repaired++
				}
			}
		})
		if err != nil {
			r.lg.Warn("knowledge compile doc failed",
				loggateway.Str("collection_id", src.ID),
				loggateway.Str("rel_path", rel),
				loggateway.Err(err))
		}
	}
	// 目录页（index.md）：确定性生成，不调模型。
	if err := r.writeCatalog(context.WithoutCancel(ctx), src, target); err != nil {
		r.lg.Warn("knowledge compile catalog failed", loggateway.Str("collection_id", src.ID), loggateway.Err(err))
	}
	r.update(j, func(j *compileJob) {
		j.view.Current = ""
		j.view.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		if ctx.Err() != nil {
			j.view.Status = "cancelled"
			j.view.Message = "已取消；已完成的页面保留"
		} else {
			j.view.Status = "done"
			j.view.Message = ""
		}
	})
	view, _ := r.Current(src.ID)
	_, _ = r.uc.AppendWikiLog(context.WithoutCancel(ctx), bizknowledge.WikiLogEntry{
		CollectionID:  target.ID,
		Action:        "compile",
		SourceRef:     src.Name + "：" + view.Scope,
		ActorType:     "human",
		ActorID:       viewerIDString(ctx),
		Summary:       fmt.Sprintf("编译 %d 篇：完成 %d、跳过 %d、失败 %d，平均事实保留率 %.0f%%，补漏 %d 篇", view.Total, view.Done, view.Skipped, view.Failed, view.AvgPassRate*100, view.Repaired),
		CheckPassRate: view.AvgPassRate,
	})
	r.lg.Info("knowledge compile job finished",
		loggateway.StepID("knowledge.compile.done"),
		loggateway.Str("collection_id", src.ID),
		loggateway.Int("done", view.Done),
		loggateway.Int("skipped", view.Skipped),
		loggateway.Int("failed", view.Failed))
}

// selectDocs 选出要编译的文档：已索引、甲档、调用方可见；按路径排序便于观察进度。
func (r *CompileRunner) selectDocs(ctx context.Context, req CompileRequest) ([]bizknowledge.Document, error) {
	prefix := strings.Trim(strings.ReplaceAll(strings.TrimSpace(req.PathPrefix), `\`, "/"), "/")
	want := map[string]bool{}
	for _, id := range req.DocIDs {
		if id = strings.TrimSpace(id); id != "" {
			want[id] = true
		}
	}
	var out []bizknowledge.Document
	const page = 2000
	for offset := 0; ; offset += page {
		docs, _, err := r.uc.ListDocuments(ctx, req.CollectionID, page, offset)
		if err != nil {
			return nil, err
		}
		for _, d := range docs {
			if d.Status != string(bizknowledge.DocumentStateIndexed) {
				continue
			}
			if bizknowledge.NormalizeIndexTier(d.IndexTier) != bizknowledge.IndexTierAlpha {
				continue
			}
			if len(want) > 0 && !want[d.ID] {
				continue
			}
			p := docDisplayPath(d)
			if prefix != "" && p != prefix && !strings.HasPrefix(p, prefix+"/") {
				continue
			}
			out = append(out, d)
		}
		if len(docs) < page {
			break
		}
	}
	sort.Slice(out, func(i, k int) bool { return docDisplayPath(out[i]) < docDisplayPath(out[k]) })
	if req.Limit > 0 && len(out) > req.Limit {
		out = out[:req.Limit]
	}
	return out, nil
}

// ensureTarget 找到或创建与源库配对的团队库（同工作区、同空间）。
func (r *CompileRunner) ensureTarget(ctx context.Context, src bizknowledge.Collection) (bizknowledge.Collection, error) {
	name := src.Name + compileTargetSuffix
	cols, _, err := r.uc.ListCollections(ctx, src.Workspace, 1000, 0)
	if err != nil {
		return bizknowledge.Collection{}, err
	}
	for _, c := range cols {
		if c.Name == name && c.VaultBackend == bizknowledge.VaultBackendTeam {
			return c, nil
		}
	}
	return r.uc.CreateVault(ctx, bizknowledge.Collection{
		Name:         name,
		Description:  "由「" + src.Name + "」编译生成的来源摘要页与目录（原始资料不改动）",
		VaultBackend: bizknowledge.VaultBackendTeam,
		Workspace:    src.Workspace,
		Space:        src.Space,
	})
}

// compileOne 编译一篇：已是最新则跳过；否则调模型写摘要页，做事实丢失检查，必要时补一轮，
// 写入配对团队库，并把一句话摘要回写到源文档（源文档摘要为空或已过期时）。
func (r *CompileRunner) compileOne(ctx context.Context, src, target bizknowledge.Collection, d bizknowledge.Document, force bool) (outcome string, pass float64, repaired bool, err error) {
	full, err := r.uc.GetDocument(ctx, d.ID)
	if err != nil {
		return "", 0, false, err
	}
	body := strings.TrimSpace(full.ContentText)
	if body == "" {
		return "skipped", 0, false, nil
	}
	srcHash := bizknowledge.HashContent(full.ContentText)
	pageRel := compilePagePath(docDisplayPath(full))
	existing, getErr := r.uc.GetDocumentByRelPath(ctx, target.ID, pageRel)
	hasPage := getErr == nil
	if getErr != nil && !apierror.IsCode(getErr, apierror.CodeNotFound) {
		return "", 0, false, getErr
	}
	if hasPage && !force && strings.Contains(existing.ContentText, "source_hash: "+srcHash) {
		return "skipped", 0, false, nil
	}

	provider, model, err := ResolveLLM(ctx, r.sys, r.catalog, "knowledge compile", r.lg)
	if err != nil {
		return "", 0, false, err
	}
	input := truncateRunes(body, compileSourceMaxRunes)
	page, err := r.callCompile(ctx, provider, model, full, input, nil)
	if err != nil {
		return "", 0, false, err
	}
	check := compileFactCheck(input, page)
	if check.PassRate < compileRepairBelow && len(check.MissingFacts) > 0 {
		missing := check.MissingFacts
		if len(missing) > compileMaxMissing {
			missing = missing[:compileMaxMissing]
		}
		if fixed, ferr := r.callCompile(ctx, provider, model, full, input, missing); ferr == nil {
			if c2 := compileFactCheck(input, fixed); c2.PassRate >= check.PassRate {
				page, check, repaired = fixed, c2, true
			}
		}
	}

	content := renderCompiledPage(full, src, srcHash, check, page)
	if hasPage {
		_, conflict, err := r.uc.UpdateTeamDocumentContent(ctx, existing.ID, content, existing.ContentHash)
		if err != nil {
			return "", 0, false, err
		}
		if conflict {
			return "", 0, false, apierror.Conflict(apierror.DomainKnowledge, "compiled page changed concurrently")
		}
	} else {
		created, err := r.uc.CreateTeamDocument(ctx, target.ID, pageRel)
		if err != nil {
			return "", 0, false, err
		}
		if _, conflict, err := r.uc.UpdateTeamDocumentContent(ctx, created.ID, content, created.ContentHash); err != nil {
			return "", 0, false, err
		} else if conflict {
			return "", 0, false, apierror.Conflict(apierror.DomainKnowledge, "compiled page changed concurrently")
		}
	}
	// 一句话摘要回写源文档（目录页、悬停摘要卡都用它）；源文档自带摘要且未过期时不覆盖。
	if one := extractSection(page, "一句话摘要"); one != "" &&
		(full.Summary == "" || bizknowledge.SummaryStale(full.ContentText, full.SummaryHash)) {
		_ = r.uc.UpdateDocumentSyncMeta(ctx, full.ID, bizknowledge.DocumentSyncMeta{
			ContentHash: full.ContentHash,
			Summary:     truncateRunes(strings.Join(strings.Fields(one), " "), 120),
			SummaryHash: srcHash,
			Tags:        full.Tags,
			DocType:     full.DocType,
		})
	}
	return "compiled", check.PassRate, repaired, nil
}

func (r *CompileRunner) callCompile(ctx context.Context, provider, model string, d bizknowledge.Document, body string, missing []string) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, compileCallTimeout)
	defer cancel()
	user := fmt.Sprintf("文档路径：%s\n更新时间：%s\n\n<原文>\n%s\n</原文>", docDisplayPath(d), d.UpdatedAt, body)
	if len(missing) > 0 {
		user += "\n\n上一版漏掉了下面这些原文里的数值（日期、版本、端口、比例等）。请回原文找到它们各自说的是什么，" +
			"重要的在「关键事实」里补成「事项：值」一行（值原样照抄），不要只写裸值；其余部分保持完整，输出整页：\n- " +
			strings.Join(missing, "\n- ")
	}
	resp, _, err := r.llm.Call(callCtx, biz.LLMCallRequest{
		Provider: provider,
		Model:    model,
		System: `你是知识库编译助手，把一篇原始资料编成一页「来源摘要页」，供人和智能体快速了解这篇资料讲了什么、有哪些可以直接引用的事实。
只依据原文，不推测、不补充原文没有的信息。用中文输出 Markdown，严格按下面四个二级标题，不要其他前后缀，不要代码块包裹：
## 一句话摘要
（一句话，60 字以内，说清这篇资料是什么、结论是什么）
## 要点
（3 到 8 条，每条一句）
## 关键事实
（挑对理解和引用最有用的 5 到 15 条：日期、版本号、阈值、端口、路径、命令、人名、决定。每条一行，写成「事项：值」，
值原样照抄，例如「后端端口：8810」「定稿日期：2026-11-08」；不要只写裸值或罗列标题；没有就写「无」）
## 涉及对象
（项目、模块、系统、工具、人物等名称，逗号分隔）`,
		User:           user,
		ThinkingEffort: "off",
	})
	if err != nil {
		return "", err
	}
	out := strings.TrimSpace(stripCodeFence(resp))
	if out == "" {
		return "", fmt.Errorf("empty compile response")
	}
	return out, nil
}

// compileFactRe 摘要页事实核对抽取的「可核对值」：日期、版本号、百分比、三位以上数字（端口、计数、金额）。
// 交替顺序即优先级：同一位置先认日期/版本，再认裸数字。
var compileFactRe = regexp.MustCompile(`\d{4}-\d{1,2}-\d{1,2}|\bv?\d+\.\d+(?:\.\d+)+\b|\d+(?:\.\d+)?%|\b\d{3,}\b`)

const compileFactMax = 15

// compileFactCheck 核对摘要页是否保留了原文的关键数值（12-08）。
// 通用的 VerifyCompilationCompleteness 以前 8 个章节标题为主，摘要页本就不该照抄标题，
// 补漏时模型会把标题当裸值堆进「关键事实」。这里只核对数值：标题里出现的优先，其次出现
// 两次以上的按频次，最后按出现顺序补足，最多 15 个。
func compileFactCheck(source, page string) bizknowledge.CompilationCheckResult {
	type cand struct {
		val     string
		freq    int
		first   int
		heading bool
	}
	byKey := map[string]*cand{}
	var order []*cand
	for i, line := range strings.Split(source, "\n") {
		isHeading := strings.HasPrefix(strings.TrimSpace(line), "#")
		for _, m := range compileFactRe.FindAllString(line, -1) {
			k := strings.ToLower(m)
			c, ok := byKey[k]
			if !ok {
				c = &cand{val: m, first: i}
				byKey[k] = c
				order = append(order, c)
			}
			c.freq++
			c.heading = c.heading || isHeading
		}
	}
	if len(order) == 0 {
		return bizknowledge.CompilationCheckResult{PassRate: 1}
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if a.heading != b.heading {
			return a.heading
		}
		sa, sb := a.freq >= 2, b.freq >= 2
		if sa != sb {
			return sa
		}
		if sa && a.freq != b.freq {
			return a.freq > b.freq
		}
		return a.first < b.first
	})
	if len(order) > compileFactMax {
		order = order[:compileFactMax]
	}
	lowerPage := strings.ToLower(page)
	res := bizknowledge.CompilationCheckResult{TotalChecks: len(order)}
	for _, c := range order {
		if strings.Contains(lowerPage, strings.ToLower(c.val)) {
			res.PassedChecks++
		} else {
			res.MissingFacts = append(res.MissingFacts, c.val)
		}
	}
	res.PassRate = float64(res.PassedChecks) / float64(res.TotalChecks)
	return res
}

// renderCompiledPage 组装最终页面：frontmatter（来源、哈希、核对结果）+ 标题 + 模型输出。
func renderCompiledPage(d bizknowledge.Document, src bizknowledge.Collection, srcHash string, check bizknowledge.CompilationCheckResult, page string) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("type: summary\n")
	b.WriteString("source_library: " + oneLine(src.Name) + "\n")
	b.WriteString("source_doc_id: " + d.ID + "\n")
	b.WriteString("source_path: " + oneLine(docDisplayPath(d)) + "\n")
	b.WriteString("source_hash: " + srcHash + "\n")
	b.WriteString(fmt.Sprintf("fact_check: %d/%d\n", check.PassedChecks, check.TotalChecks))
	b.WriteString("compiled_at: " + time.Now().UTC().Format(time.RFC3339) + "\n")
	b.WriteString("---\n\n")
	b.WriteString("# " + oneLine(path.Base(docDisplayPath(d))) + "\n\n")
	b.WriteString("> 来源：" + oneLine(src.Name) + " / `" + oneLine(docDisplayPath(d)) + "`")
	if d.UpdatedAt != "" {
		b.WriteString("（更新于 " + d.UpdatedAt + "）")
	}
	b.WriteString("\n\n")
	b.WriteString(strings.TrimSpace(page))
	b.WriteString("\n")
	if len(check.MissingFacts) > 0 {
		b.WriteString("\n## 核对说明\n\n原文中以下数值未出现在本页，需要时请回看原文：\n")
		missing := check.MissingFacts
		if len(missing) > compileMaxMissing {
			missing = missing[:compileMaxMissing]
		}
		for _, m := range missing {
			b.WriteString("- " + oneLine(m) + "\n")
		}
	}
	return b.String()
}

// writeCatalog 重写配对库的目录页 index.md：按顶层目录分组，每篇一行摘要（取自摘要页）。
func (r *CompileRunner) writeCatalog(ctx context.Context, src, target bizknowledge.Collection) error {
	type item struct{ src, one string }
	groups := map[string][]item{}
	total := 0
	const page = 2000
	for offset := 0; ; offset += page {
		docs, _, err := r.uc.ListDocuments(ctx, target.ID, page, offset)
		if err != nil {
			return err
		}
		for _, d := range docs {
			if !strings.HasPrefix(d.RelPath, "summaries/") {
				continue
			}
			full, err := r.uc.GetDocument(ctx, d.ID)
			if err != nil {
				continue
			}
			srcPath := frontmatterValue(full.ContentText, "source_path")
			if srcPath == "" {
				srcPath = strings.TrimSuffix(strings.TrimPrefix(d.RelPath, "summaries/"), ".md")
			}
			top := TopDirOf(srcPath)
			groups[top] = append(groups[top], item{src: srcPath, one: extractSection(full.ContentText, "一句话摘要")})
			total++
		}
		if len(docs) < page {
			break
		}
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("---\ntype: index\nsource_library: " + oneLine(src.Name) + "\n---\n\n")
	b.WriteString(fmt.Sprintf("# %s · 目录\n\n共 %d 篇来源摘要；每行是一篇原始资料的一句话摘要。\n\n", oneLine(src.Name), total))
	for _, k := range keys {
		items := groups[k]
		sort.Slice(items, func(i, j int) bool { return items[i].src < items[j].src })
		b.WriteString(fmt.Sprintf("## %s（%d）\n\n", k, len(items)))
		for _, it := range items {
			line := "- [[" + strings.TrimSuffix(compilePagePath(it.src), ".md") + "|" + path.Base(it.src) + "]]"
			if it.one != "" {
				line += " — " + oneLine(truncateRunes(it.one, 120))
			}
			b.WriteString(line + "\n")
		}
		b.WriteString("\n")
	}
	content := b.String()
	existing, err := r.uc.GetDocumentByRelPath(ctx, target.ID, "index.md")
	if err == nil {
		_, _, err = r.uc.UpdateTeamDocumentContent(ctx, existing.ID, content, existing.ContentHash)
		return err
	}
	if !apierror.IsCode(err, apierror.CodeNotFound) {
		return err
	}
	created, err := r.uc.CreateTeamDocument(ctx, target.ID, "index.md")
	if err != nil {
		return err
	}
	_, _, err = r.uc.UpdateTeamDocumentContent(ctx, created.ID, content, created.ContentHash)
	return err
}

// ── 小工具 ──────────────────────────────────────────────────────────────

func compilePagePath(srcPath string) string {
	p := "summaries/" + strings.TrimPrefix(strings.ReplaceAll(srcPath, `\`, "/"), "/")
	if !strings.HasSuffix(strings.ToLower(p), ".md") {
		p += ".md"
	}
	return p
}

func docDisplayPath(d bizknowledge.Document) string {
	if p := strings.TrimSpace(d.RelPath); p != "" {
		return strings.ReplaceAll(p, `\`, "/")
	}
	return strings.TrimSpace(d.Source)
}

// TopDirOf 相对路径的顶层目录名（根目录文件记为「根目录」）。
func TopDirOf(p string) string {
	p = strings.Trim(strings.ReplaceAll(p, `\`, "/"), "/")
	if i := strings.Index(p, "/"); i > 0 {
		return p[:i]
	}
	return "根目录"
}

// extractSection 取 Markdown 里某个二级标题下的正文（到下一个二级标题为止）。
func extractSection(md, heading string) string {
	lines := strings.Split(md, "\n")
	var out []string
	in := false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "## ") {
			if in {
				break
			}
			in = strings.TrimSpace(strings.TrimPrefix(t, "## ")) == heading
			continue
		}
		if in {
			out = append(out, l)
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func frontmatterValue(md, key string) string {
	if !strings.HasPrefix(md, "---\n") {
		return ""
	}
	end := strings.Index(md[4:], "\n---")
	if end < 0 {
		return ""
	}
	for _, l := range strings.Split(md[4:4+end], "\n") {
		if strings.HasPrefix(l, key+":") {
			return strings.TrimSpace(strings.TrimPrefix(l, key+":"))
		}
	}
	return ""
}

func oneLine(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\n", " ", "\r", " ").Replace(s))
}

func describeCompileScope(req CompileRequest) string {
	parts := []string{}
	if p := strings.Trim(strings.TrimSpace(req.PathPrefix), "/"); p != "" {
		parts = append(parts, "目录 "+p)
	}
	if len(req.DocIDs) > 0 {
		parts = append(parts, fmt.Sprintf("指定 %d 篇", len(req.DocIDs)))
	}
	if len(parts) == 0 {
		parts = append(parts, "整库")
	}
	if req.Limit > 0 {
		parts = append(parts, fmt.Sprintf("最多 %d 篇", req.Limit))
	}
	if req.Force {
		parts = append(parts, "强制重编")
	}
	return strings.Join(parts, "，")
}

func newCompileJobID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "cj-" + hex.EncodeToString(b)
}

// viewerIDString 调用方用户 ID（流水署名用）；系统调用返回空串。
func viewerIDString(ctx context.Context) string {
	if a, ok := auth.FromContext(ctx); ok && a != nil && a.UserID > 0 {
		return strconv.FormatInt(a.UserID, 10)
	}
	return ""
}
