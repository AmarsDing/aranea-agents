package knowledge

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
	"trpc.group/trpc-go/trpc-agent-go/tool/function"
)

// NewExplorationTools 构造 C1 规划的四个知识库探索工具（open / find / links / list）。
// 权限沿用现有库授权（WithKnowledgeCollections）与文档可见性。
func NewExplorationTools(uc *biz.KnowledgeUsecase, lg loggateway.Logger) []trpctool.Tool {
	if uc == nil {
		return nil
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return []trpctool.Tool{
		NewOpenTool(uc, lg),
		NewFindTool(uc, lg),
		NewLinksTool(uc, lg),
		NewListTool(uc, lg),
	}
}

// ── 1. knowledge_open ────────────────────────────────────────────────────────

type openInput struct {
	DocID        string `json:"doc_id,omitempty" jsonschema:"description=Document ID returned by knowledge_search/find/list"`
	CollectionID string `json:"collection_id,omitempty" jsonschema:"description=Collection ID (required when opening by rel_path)"`
	RelPath      string `json:"rel_path,omitempty" jsonschema:"description=Relative path inside the collection"`
	LineStart    int    `json:"line_start,omitempty" jsonschema:"description=1-based start line (default 1)"`
	LineEnd      int    `json:"line_end,omitempty" jsonschema:"description=1-based end line inclusive (default line_start + 120)"`
	MaxChars     int    `json:"max_chars,omitempty" jsonschema:"description=Max characters to return (default 8000, max 24000)"`
}

type openOutput struct {
	DocID        string `json:"doc_id"`
	CollectionID string `json:"collection_id"`
	RelPath      string `json:"rel_path"`
	Title        string `json:"title"`
	UpdatedAt    string `json:"updated_at"`
	IndexTier    string `json:"index_tier"`
	Summary      string `json:"summary,omitempty"`
	TotalLines   int    `json:"total_lines"`
	LineStart    int    `json:"line_start"`
	LineEnd      int    `json:"line_end"`
	Truncated    bool   `json:"truncated"`
	Content      string `json:"content"`
}

// NewOpenTool 返回 knowledge_open 工具：读取文档完整段落及前后文（C1 + C2 + C6）。
func NewOpenTool(uc *biz.KnowledgeUsecase, lg loggateway.Logger) trpctool.CallableTool {
	execute := func(ctx context.Context, in openInput) (openOutput, error) {
		var doc biz.KnowledgeDocument
		var err error
		if strings.TrimSpace(in.DocID) != "" {
			doc, err = uc.GetDocument(ctx, strings.TrimSpace(in.DocID))
		} else if strings.TrimSpace(in.CollectionID) != "" && strings.TrimSpace(in.RelPath) != "" {
			doc, err = uc.GetDocumentByRelPath(ctx, strings.TrimSpace(in.CollectionID), strings.TrimSpace(in.RelPath))
		} else {
			return openOutput{}, apierror.BadRequest(apierror.DomainKnowledge, "knowledge_open: doc_id or (collection_id + rel_path) is required")
		}
		if err != nil {
			return openOutput{}, err
		}
		if err := ensureDocumentReadable(ctx, uc, doc); err != nil {
			return openOutput{}, err
		}

		body := doc.ContentText
		// 丙档文档（未入库正文）尝试直接从映射后的本地路径读取原件（B1 + 2605.05242）
		if strings.TrimSpace(body) == "" && doc.RelPath != "" {
			if col, cerr := uc.GetCollection(ctx, doc.CollectionID); cerr == nil && col.RootPath != "" {
				effectiveRoot, _ := bizknowledge.ResolveVaultRoot(col.RootPath)
				if rel, serr := bizknowledge.SanitizeRelPath(doc.RelPath); serr == nil {
					if raw, rerr := os.ReadFile(filepath.Join(effectiveRoot, filepath.FromSlash(rel))); rerr == nil {
						body = string(raw)
					}
				}
			}
		}

		lines := strings.Split(body, "\n")
		totalLines := len(lines)
		start := in.LineStart
		if start < 1 {
			start = 1
		}
		end := in.LineEnd
		if end <= 0 {
			end = start + 120
		}
		if end > totalLines {
			end = totalLines
		}
		if start > totalLines {
			start = totalLines
		}
		maxChars := in.MaxChars
		if maxChars <= 0 {
			maxChars = 8000
		}
		if maxChars > 24000 {
			maxChars = 24000
		}

		sliceText := ""
		if totalLines > 0 && start >= 1 && start <= end {
			sliceText = strings.Join(lines[start-1:end], "\n")
		}
		truncated := end < totalLines
		runes := []rune(sliceText)
		if len(runes) > maxChars {
			sliceText = string(runes[:maxChars]) + "\n…[truncated]"
			truncated = true
		}

		// C2：登记已实际阅读文档，满足先读后答约束。
		MarkOpenedDoc(ctx, doc.ID)

		displayPath := doc.RelPath
		if displayPath == "" {
			displayPath = doc.Source
		}
		tier := doc.IndexTier
		if tier == "" {
			tier = string(bizknowledge.IndexTierAlpha)
		}
		return openOutput{
			DocID:        doc.ID,
			CollectionID: doc.CollectionID,
			RelPath:      displayPath,
			Title:        filepath.Base(displayPath),
			UpdatedAt:    doc.UpdatedAt,
			IndexTier:    tier,
			Summary:      doc.Summary,
			TotalLines:   totalLines,
			LineStart:    start,
			LineEnd:      end,
			Truncated:    truncated,
			Content:      sliceText,
		}, nil
	}

	return function.NewFunctionTool(execute,
		function.WithName("knowledge_open"),
		function.WithDescription("Open a knowledge base document by doc_id or (collection_id, rel_path) and read full passages with surrounding lines, path, tier, and updated date. Always call this to verify passages before answering."),
	)
}

// ── 2. knowledge_find ────────────────────────────────────────────────────────

type findInput struct {
	CollectionID  string `json:"collection_id,omitempty" jsonschema:"description=Optional collection ID to restrict search"`
	PathPrefix    string `json:"path_prefix,omitempty" jsonschema:"description=Optional relative directory prefix filter"`
	Query         string `json:"query" jsonschema:"description=Exact keyword or phrase to grep inside documents,required"`
	CaseSensitive bool   `json:"case_sensitive,omitempty" jsonschema:"description=Whether matching is case-sensitive (default false)"`
	MaxMatches    int    `json:"max_matches,omitempty" jsonschema:"description=Max matching lines to return (default 20, max 50)"`
}

type findMatch struct {
	DocID        string `json:"doc_id"`
	CollectionID string `json:"collection_id"`
	RelPath      string `json:"rel_path"`
	UpdatedAt    string `json:"updated_at"`
	LineNumber   int    `json:"line_number"`
	LineText     string `json:"line_text"`
}

type findOutput struct {
	Matches   []findMatch     `json:"matches"`
	Coverage  *SearchCoverage `json:"coverage,omitempty"`
	Truncated bool            `json:"truncated"`
}

// NewFindTool 返回 knowledge_find 工具：精确关键词/短语查找，返回命中行号与片段（C1 + C5 + 2605.15184）。
func NewFindTool(uc *biz.KnowledgeUsecase, lg loggateway.Logger) trpctool.CallableTool {
	execute := func(ctx context.Context, in findInput) (findOutput, error) {
		needle := strings.TrimSpace(in.Query)
		if needle == "" {
			return findOutput{}, apierror.BadRequest(apierror.DomainKnowledge, "knowledge_find: query is required")
		}
		maxMatches := in.MaxMatches
		if maxMatches <= 0 {
			maxMatches = 20
		}
		if maxMatches > 50 {
			maxMatches = 50
		}
		colIDs, err := resolveAccessibleCollections(ctx, uc, in.CollectionID)
		if err != nil {
			return findOutput{}, err
		}
		needleCmp := needle
		if !in.CaseSensitive {
			needleCmp = strings.ToLower(needle)
		}
		prefix := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(in.PathPrefix)), "/")

		var matches []findMatch
		var docIDs []string
		scannedDocs := 0
		truncated := false

		// 数据库预筛「正文含关键词且可见」的文档（覆盖整库，不再只扫最新 500 篇），
		// 不支持预筛的仓储（单测假实现）回退逐篇扫描。
		candidates, grepErr := uc.GrepDocuments(ctx, bizknowledge.DocumentGrepQuery{
			CollectionIDs: colIDs,
			PathPrefix:    prefix,
			Needle:        needle,
			CaseSensitive: in.CaseSensitive,
			Limit:         200,
		})
		if grepErr != nil {
			candidates = nil
			for _, colID := range colIDs {
				docs, _, lerr := uc.ListDocuments(ctx, colID, 500, 0)
				if lerr != nil {
					continue
				}
				for _, d := range docs {
					path := d.RelPath
					if path == "" {
						path = d.Source
					}
					if prefix != "" && !strings.HasPrefix(strings.ToLower(path), strings.ToLower(prefix)) {
						continue
					}
					fullDoc, gerr := uc.GetDocument(ctx, d.ID)
					if gerr != nil || fullDoc.ContentText == "" || !bizknowledge.DocumentVisibleTo(ctx, fullDoc) {
						continue
					}
					candidates = append(candidates, fullDoc)
				}
			}
		}
		scannedDocs = len(candidates)

		for _, fullDoc := range candidates {
			path := fullDoc.RelPath
			if path == "" {
				path = fullDoc.Source
			}
			sc := bufio.NewScanner(strings.NewReader(fullDoc.ContentText))
			sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
			lineNo := 0
			for sc.Scan() {
				lineNo++
				line := sc.Text()
				hay := line
				if !in.CaseSensitive {
					hay = strings.ToLower(line)
				}
				if !strings.Contains(hay, needleCmp) {
					continue
				}
				snippet := strings.TrimSpace(line)
				if runes := []rune(snippet); len(runes) > 240 {
					snippet = string(runes[:240]) + "…"
				}
				matches = append(matches, findMatch{
					DocID:        fullDoc.ID,
					CollectionID: fullDoc.CollectionID,
					RelPath:      path,
					UpdatedAt:    fullDoc.UpdatedAt,
					LineNumber:   lineNo,
					LineText:     snippet,
				})
				docIDs = append(docIDs, fullDoc.ID)
				if len(matches) >= maxMatches {
					truncated = true
					break
				}
			}
			if truncated {
				break
			}
		}

		MarkSearchedDocs(ctx, docIDs)
		return findOutput{
			Matches:   matches,
			Truncated: truncated,
			Coverage: &SearchCoverage{
				SearchedCollections: colIDs,
				TotalDocsScanned:    scannedDocs,
				ReturnedCount:       len(matches),
				Truncated:           truncated,
			},
		}, nil
	}

	return function.NewFunctionTool(execute,
		function.WithName("knowledge_find"),
		function.WithDescription("Exact keyword/phrase grep across knowledge base documents (optionally scoped by collection_id and path_prefix), returning matching line numbers and snippets."),
	)
}

// ── 3. knowledge_links ───────────────────────────────────────────────────────

type linksInput struct {
	DocID string `json:"doc_id" jsonschema:"description=Document ID to inspect outlinks and backlinks for,required"`
}

type linkItem struct {
	DocID    string `json:"doc_id"`
	RelPath  string `json:"rel_path,omitempty"`
	LinkType string `json:"link_type"`
	Context  string `json:"context,omitempty"`
}

type linksOutput struct {
	DocID     string     `json:"doc_id"`
	Outlinks  []linkItem `json:"outlinks"`
	Backlinks []linkItem `json:"backlinks"`
}

// NewLinksTool 返回 knowledge_links 工具：查看某页的出链与反链，支持顺链多跳探索（C1 + 2605.25480）。
func NewLinksTool(uc *biz.KnowledgeUsecase, lg loggateway.Logger) trpctool.CallableTool {
	execute := func(ctx context.Context, in linksInput) (linksOutput, error) {
		docID := strings.TrimSpace(in.DocID)
		if docID == "" {
			return linksOutput{}, apierror.BadRequest(apierror.DomainKnowledge, "knowledge_links: doc_id is required")
		}
		doc, err := uc.GetDocument(ctx, docID)
		if err != nil {
			return linksOutput{}, err
		}
		if err := ensureDocumentReadable(ctx, uc, doc); err != nil {
			return linksOutput{}, err
		}

		out := linksOutput{DocID: docID}
		if links, lerr := uc.ListDocumentLinks(ctx, doc.CollectionID, docID, ""); lerr == nil {
			for _, l := range links {
				if l.DocID == docID {
					out.Outlinks = append(out.Outlinks, linkItem{
						DocID:    l.TargetDocID,
						LinkType: l.LinkType,
						Context:  l.Context,
					})
				} else if l.TargetDocID == docID {
					out.Backlinks = append(out.Backlinks, linkItem{
						DocID:    l.DocID,
						LinkType: l.LinkType,
						Context:  l.Context,
					})
				}
			}
		}
		if bls, berr := uc.ListBlockBacklinks(ctx, "", docID); berr == nil {
			for _, b := range bls {
				out.Backlinks = append(out.Backlinks, linkItem{
					DocID:    b.SrcDocID,
					RelPath:  b.SrcDocName,
					LinkType: "block_ref",
					Context:  b.Context,
				})
			}
		}
		out.Outlinks = filterVisibleLinkItems(ctx, uc, out.Outlinks)
		out.Backlinks = filterVisibleLinkItems(ctx, uc, out.Backlinks)
		return out, nil
	}

	return function.NewFunctionTool(execute,
		function.WithName("knowledge_links"),
		function.WithDescription("List outgoing links and incoming backlinks for a knowledge base document so you can follow wikilinks and references across pages."),
	)
}

// ── 4. knowledge_list ────────────────────────────────────────────────────────

type listInput struct {
	CollectionID string `json:"collection_id,omitempty" jsonschema:"description=Collection ID; omit to list all accessible collections"`
	PathPrefix   string `json:"path_prefix,omitempty" jsonschema:"description=Optional relative directory prefix to filter documents"`
	Limit        int    `json:"limit,omitempty" jsonschema:"description=Max items to return (default 50, max 200)"`
}

type listCollectionItem struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Description   string `json:"description,omitempty"`
	DocumentCount int    `json:"document_count"`
	SyncState     string `json:"sync_state,omitempty"`
}

type listDocItem struct {
	DocID     string `json:"doc_id"`
	RelPath   string `json:"rel_path"`
	DocType   string `json:"doc_type,omitempty"`
	IndexTier string `json:"index_tier"`
	Summary   string `json:"summary,omitempty"`
	UpdatedAt string `json:"updated_at"`
}

type listOutput struct {
	Collections []listCollectionItem `json:"collections,omitempty"`
	Documents   []listDocItem        `json:"documents,omitempty"`
	Total       int                  `json:"total"`
	Truncated   bool                 `json:"truncated"`
}

// NewListTool 返回 knowledge_list 工具：渐进披露目录页与一行摘要（C1 + 2607.04576）。
func NewListTool(uc *biz.KnowledgeUsecase, lg loggateway.Logger) trpctool.CallableTool {
	execute := func(ctx context.Context, in listInput) (listOutput, error) {
		limit := in.Limit
		if limit <= 0 {
			limit = 50
		}
		if limit > 200 {
			limit = 200
		}
		colID := strings.TrimSpace(in.CollectionID)
		if colID == "" {
			cols, total, err := uc.ListCollections(ctx, retrievalWorkspace(ctx), limit, 0)
			if err != nil {
				return listOutput{}, err
			}
			scoped := knowledgeCollectionsFromContext(ctx)
			scopedSet := make(map[string]struct{}, len(scoped))
			for _, id := range scoped {
				scopedSet[id] = struct{}{}
			}
			out := listOutput{Total: total}
			for _, c := range cols {
				if len(scopedSet) > 0 {
					if _, ok := scopedSet[c.ID]; !ok {
						continue
					}
				}
				out.Collections = append(out.Collections, listCollectionItem{
					ID:            c.ID,
					Name:          c.Name,
					Description:   c.Description,
					DocumentCount: c.DocumentCount,
					SyncState:     c.SyncState,
				})
			}
			return out, nil
		}

		if err := ensureCollectionAllowed(ctx, uc, colID); err != nil {
			return listOutput{}, err
		}
		docs, total, err := uc.ListDocuments(ctx, colID, limit, 0)
		if err != nil {
			return listOutput{}, err
		}
		prefix := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(in.PathPrefix)), "/")
		out := listOutput{Total: total, Truncated: total > limit}
		for _, d := range docs {
			p := d.RelPath
			if p == "" {
				p = d.Source
			}
			if prefix != "" && !strings.HasPrefix(strings.ToLower(p), strings.ToLower(prefix)) {
				continue
			}
			tier := d.IndexTier
			if tier == "" {
				tier = string(bizknowledge.IndexTierAlpha)
			}
			out.Documents = append(out.Documents, listDocItem{
				DocID:     d.ID,
				RelPath:   p,
				DocType:   d.DocType,
				IndexTier: tier,
				Summary:   d.Summary,
				UpdatedAt: d.UpdatedAt,
			})
		}
		sort.Slice(out.Documents, func(i, j int) bool { return out.Documents[i].RelPath < out.Documents[j].RelPath })
		return out, nil
	}

	return function.NewFunctionTool(execute,
		function.WithName("knowledge_list"),
		function.WithDescription("List accessible knowledge collections, or list documents with one-line summaries, types, tiers, and update dates within a collection/directory."),
	)
}

// ensureCollectionAllowed 校验库在 Agent 授权范围内，且库真实存在并属于调用方工作区或共享库。
// 调用方传入的库 ID 只是请求范围，不是权限凭据（KB-01 同口径）：未配置 scope 时也要过工作区校验。
func ensureCollectionAllowed(ctx context.Context, uc *biz.KnowledgeUsecase, collectionID string) error {
	collectionID = strings.TrimSpace(collectionID)
	if collectionID == "" {
		return apierror.BadRequest(apierror.DomainKnowledge, "collection_id is required")
	}
	if scoped := knowledgeCollectionsFromContext(ctx); len(scoped) > 0 {
		allowed := false
		for _, id := range scoped {
			if id == collectionID {
				allowed = true
				break
			}
		}
		if !allowed {
			return apierror.Forbidden(apierror.DomainKnowledge, "collection %q is outside agent knowledge scope", collectionID)
		}
	}
	if uc == nil {
		return apierror.Unavailable(apierror.DomainKnowledge, "knowledge usecase not configured")
	}
	col, err := uc.GetCollection(ctx, collectionID)
	if err != nil {
		return apierror.NotFound(apierror.DomainKnowledge, "knowledge collection not found")
	}
	if err := workspace.AssertWorkspaceOrShared(workspace.IDFromContext(ctx), col.Workspace); err != nil {
		return apierror.NotFound(apierror.DomainKnowledge, "knowledge collection not found")
	}
	return nil
}

// linksMaxItems 单方向最多返回的链接条数（每条都要逐篇核对可见性）。
const linksMaxItems = 60

// filterVisibleLinkItems 只保留调用方可读的链接端点，并补上路径（悬空链接无文档 ID，原样保留上下文）。
func filterVisibleLinkItems(ctx context.Context, uc *biz.KnowledgeUsecase, items []linkItem) []linkItem {
	out := make([]linkItem, 0, len(items))
	for _, it := range items {
		if len(out) >= linksMaxItems {
			break
		}
		if strings.TrimSpace(it.DocID) == "" {
			out = append(out, it)
			continue
		}
		d, err := uc.GetDocument(ctx, it.DocID)
		if err != nil || ensureDocumentReadable(ctx, uc, d) != nil {
			continue
		}
		if it.RelPath == "" {
			it.RelPath = d.RelPath
			if it.RelPath == "" {
				it.RelPath = d.Source
			}
		}
		out = append(out, it)
	}
	return out
}

// ensureDocumentReadable 文档级门：所属库在授权范围内 + 文档对调用方可见（私有 / 定向共享）。
// 不可见与不存在统一回 NotFound。
func ensureDocumentReadable(ctx context.Context, uc *biz.KnowledgeUsecase, doc biz.KnowledgeDocument) error {
	if err := ensureCollectionAllowed(ctx, uc, doc.CollectionID); err != nil {
		return err
	}
	if !bizknowledge.DocumentVisibleTo(ctx, doc) {
		return apierror.NotFound(apierror.DomainKnowledge, "document not found")
	}
	return nil
}

func resolveAccessibleCollections(ctx context.Context, uc *biz.KnowledgeUsecase, requested string) ([]string, error) {
	requested = strings.TrimSpace(requested)
	if requested != "" {
		if err := ensureCollectionAllowed(ctx, uc, requested); err != nil {
			return nil, err
		}
		return []string{requested}, nil
	}
	scoped := knowledgeCollectionsFromContext(ctx)
	if len(scoped) > 0 {
		return scoped, nil
	}
	cols, _, err := uc.ListCollections(ctx, retrievalWorkspace(ctx), 50, 0)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(cols))
	for _, c := range cols {
		ids = append(ids, c.ID)
	}
	return ids, nil
}

// isExhaustiveQuery C5：识别「全部/所有/列出」类穷尽问题，附带覆盖范围提示（2611.41869 MExAS）。
func isExhaustiveQuery(q string) bool {
	lower := strings.ToLower(strings.TrimSpace(q))
	for _, kw := range []string{"全部", "所有", "列出", "有哪些", "多少篇", "all ", "every ", "list all", "complete list"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// SmallCollectionMaxDocs / SmallCollectionMaxRunes C4 小库整篇读阈值（2605.10235）。
const (
	SmallCollectionMaxDocs  = 8
	SmallCollectionMaxRunes = 12000
)

// TryReadSmallCollectionFullContext C4：当目标库总文档数 ≤ 8 且正文总字数 ≤ 12,000 时，
// 直接返回所有文档完整内容，绕过分块检索避免上下文碎片化。
func TryReadSmallCollectionFullContext(ctx context.Context, uc *biz.KnowledgeUsecase, collectionID string) ([]openOutput, bool) {
	if uc == nil || strings.TrimSpace(collectionID) == "" {
		return nil, false
	}
	if ensureCollectionAllowed(ctx, uc, collectionID) != nil {
		return nil, false
	}
	docs, total, err := uc.ListDocuments(ctx, collectionID, SmallCollectionMaxDocs+1, 0)
	if err != nil || total == 0 || total > SmallCollectionMaxDocs || len(docs) > SmallCollectionMaxDocs {
		return nil, false
	}
	out := make([]openOutput, 0, len(docs))
	totalRunes := 0
	for _, d := range docs {
		full, gerr := uc.GetDocument(ctx, d.ID)
		if gerr != nil || !bizknowledge.DocumentVisibleTo(ctx, full) {
			return nil, false
		}
		rc := len([]rune(full.ContentText))
		totalRunes += rc
		if totalRunes > SmallCollectionMaxRunes {
			return nil, false
		}
		p := full.RelPath
		if p == "" {
			p = full.Source
		}
		tier := full.IndexTier
		if tier == "" {
			tier = string(bizknowledge.IndexTierAlpha)
		}
		out = append(out, openOutput{
			DocID:        full.ID,
			CollectionID: full.CollectionID,
			RelPath:      p,
			Title:        filepath.Base(p),
			UpdatedAt:    full.UpdatedAt,
			IndexTier:    tier,
			Summary:      full.Summary,
			Content:      full.ContentText,
		})
	}
	return out, len(out) > 0
}
