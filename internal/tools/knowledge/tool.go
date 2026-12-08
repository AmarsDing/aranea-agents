// Package knowledge provides the knowledge_search tool for trpc Runners.
// The tool queries a named knowledge collection and returns relevant text chunks.
package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/internal/knowledge"
	"aranea-agents/internal/tools/working_memory"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
	"trpc.group/trpc-go/trpc-agent-go/tool/function"
)

type contextKey struct{}

type routerKey struct{}

type federatedKey struct{}

type evaluatorKey struct{}

type usecaseKey struct{}

func WithKnowledgeUsecase(ctx context.Context, uc *biz.KnowledgeUsecase) context.Context {
	return context.WithValue(ctx, usecaseKey{}, uc)
}

func KnowledgeUsecaseFromContext(ctx context.Context) *biz.KnowledgeUsecase {
	uc, _ := ctx.Value(usecaseKey{}).(*biz.KnowledgeUsecase)
	return uc
}

func WithRetriever(ctx context.Context, r *knowledge.Retriever) context.Context {
	return context.WithValue(ctx, contextKey{}, r)
}

func WithAdaptiveRouter(ctx context.Context, router *knowledge.AdaptiveRouter) context.Context {
	return context.WithValue(ctx, routerKey{}, router)
}

func WithFederatedRetriever(ctx context.Context, fr *knowledge.FederatedRetriever) context.Context {
	return context.WithValue(ctx, federatedKey{}, fr)
}

func WithRetrievalEvaluator(ctx context.Context, ev *knowledge.RetrievalEvaluator) context.Context {
	return context.WithValue(ctx, evaluatorKey{}, ev)
}

type collectionsKey struct{}

// WithKnowledgeCollections restricts knowledge_search to the given collection IDs for this turn.
func WithKnowledgeCollections(ctx context.Context, collectionIDs []string) context.Context {
	filtered := make([]string, 0, len(collectionIDs))
	for _, id := range collectionIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			filtered = append(filtered, id)
		}
	}
	if len(filtered) == 0 {
		return ctx
	}
	return context.WithValue(ctx, collectionsKey{}, filtered)
}

func knowledgeCollectionsFromContext(ctx context.Context) []string {
	raw, _ := ctx.Value(collectionsKey{}).([]string)
	return raw
}

func KnowledgeCollectionsFromContext(ctx context.Context) []string {
	return knowledgeCollectionsFromContext(ctx)
}

func RetrieverFromContext(ctx context.Context) *knowledge.Retriever {
	r, _ := ctx.Value(contextKey{}).(*knowledge.Retriever)
	return r
}

func AdaptiveRouterFromContext(ctx context.Context) *knowledge.AdaptiveRouter {
	r, _ := ctx.Value(routerKey{}).(*knowledge.AdaptiveRouter)
	return r
}

func FederatedRetrieverFromContext(ctx context.Context) *knowledge.FederatedRetriever {
	fr, _ := ctx.Value(federatedKey{}).(*knowledge.FederatedRetriever)
	return fr
}

func RetrievalEvaluatorFromContext(ctx context.Context) *knowledge.RetrievalEvaluator {
	ev, _ := ctx.Value(evaluatorKey{}).(*knowledge.RetrievalEvaluator)
	return ev
}

// MemoryL3GroundedStateKey is set on the invocation when this turn already
// injected L3 facts. knowledge_search / knowledge cue read it so a memory
// hit is not discarded in favour of an empty catalog search (2026-08-21 P0).
const MemoryL3GroundedStateKey = "aranea.memory_cue.l3_grounded"

// MarkMemoryL3Grounded records whether L3 facts were injected this turn.
func MarkMemoryL3Grounded(ctx context.Context, grounded bool) {
	inv, ok := trpcagent.InvocationFromContext(ctx)
	if !ok || inv == nil {
		return
	}
	inv.SetState(MemoryL3GroundedStateKey, grounded)
}

// MemoryL3GroundedFromContext reports whether this turn already injected L3 facts.
func MemoryL3GroundedFromContext(ctx context.Context) bool {
	inv, ok := trpcagent.InvocationFromContext(ctx)
	if !ok || inv == nil {
		return false
	}
	v, found := inv.GetState(MemoryL3GroundedStateKey)
	if !found {
		return false
	}
	b, _ := v.(bool)
	return b
}

// retrievalWorkspace 推导全库枚举（SearchAll）的租户过滤键（C-01 回填）：
// 委托 workspace.ReadableFilterID 统一实现。此前 SearchAll 恒传 ""，
// 未绑定知识库的 agent 可枚举全部租户的集合。
func retrievalWorkspace(ctx context.Context) string {
	return workspace.ReadableFilterID(ctx)
}

// SearchCoverage C5 覆盖范围声明（2611.41869 MExAS）：
// 让 Agent 与用户明确知道查了哪些库、返回了多少条、是否截断。
type SearchCoverage struct {
	SearchedCollections []string `json:"searched_collections,omitempty"`
	TotalDocsScanned    int      `json:"total_docs_scanned,omitempty"`
	ReturnedCount       int      `json:"returned_count"`
	Truncated           bool     `json:"truncated"`
	Depth               string   `json:"depth,omitempty"`
	Note                string   `json:"note,omitempty"`
}

// searchInput is the JSON schema for the knowledge_search tool.
// US-14：collection_id 可选——留空时按 scoped（Agent 绑定）/全库智能路由，用户无需选库。
type searchInput struct {
	CollectionID string  `json:"collection_id,omitempty" jsonschema:"description=The knowledge collection ID to search. Omit to smart-route across all accessible collections"`
	Query        string  `json:"query" jsonschema:"description=Natural-language search query,required"`
	Depth        string  `json:"depth,omitempty" jsonschema:"description=Retrieval depth: fast (single hybrid search), deep (rerank + broader top_k), or research (multi-hop deep search)"`
	TopK         int     `json:"top_k,omitempty" jsonschema:"description=Maximum number of results to return"`
	MinScore     float32 `json:"min_score,omitempty" jsonschema:"description=Minimum similarity score threshold"`
	FilterJSON   string  `json:"filter_json,omitempty" jsonschema:"description=JSON metadata filter, e.g. {\"category\":\"tech\"}"`
	UseRerank    *bool   `json:"use_rerank,omitempty" jsonschema:"description=Whether to rerank results for improved relevance"`
}

// searchOutput is the structured result returned to the model.
type searchOutput struct {
	Chunks []chunkSummary `json:"chunks"`
	// Coverage C5 检索覆盖范围声明。
	Coverage *SearchCoverage `json:"coverage,omitempty"`
	// FullContextMode C4 小库整篇读标记。
	FullContextMode bool `json:"full_context_mode,omitempty"`
	// Note is a model-facing instruction when retrieval is empty or requires verification.
	Note string `json:"note,omitempty"`
}

type chunkSummary struct {
	ID           string  `json:"id"`
	Content      string  `json:"content"`
	Score        float32 `json:"score"`
	DocID        string  `json:"doc_id"`
	EvidenceKind string  `json:"evidence_kind,omitempty"`
}

func chunkEvidenceKind(id string) string {
	if strings.HasPrefix(id, "g33e/") {
		return bizknowledge.GraphCardKindEntity
	}
	if strings.HasPrefix(id, "g33r/") {
		return bizknowledge.GraphCardKindEdge
	}
	return ""
}

// NewSearchTool returns the knowledge_search tool.
func NewSearchTool(lg loggateway.Logger) trpctool.CallableTool {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	execute := func(ctx context.Context, in searchInput) (searchOutput, error) {
		if in.Query == "" {
			return searchOutput{}, apierror.BadRequest(apierror.DomainKnowledge, "knowledge_search: query is required")
		}
		// C3 检索深度三档：fast / deep / research
		depth := strings.ToLower(strings.TrimSpace(in.Depth))
		switch depth {
		case "deep":
			if in.TopK <= 0 {
				in.TopK = 10
			}
			if in.UseRerank == nil {
				t := true
				in.UseRerank = &t
			}
		case "research":
			if in.TopK <= 0 {
				in.TopK = 15
			}
			if in.UseRerank == nil {
				t := true
				in.UseRerank = &t
			}
		default:
			depth = "fast"
			if in.TopK <= 0 {
				in.TopK = 5
			}
		}

		scoped := knowledgeCollectionsFromContext(ctx)

		q := biz.KnowledgeSearchQuery{
			Query:      in.Query,
			TopK:       in.TopK,
			MinScore:   in.MinScore,
			FilterJSON: in.FilterJSON,
			UseRerank:  in.UseRerank,
			// 词条优先写回：日记流水仅 provenance，不进工具默认检索。
			ExcludePathPrefixes: []string{bizknowledge.WriteBackInboxPrefix},
			// G-15 审计足迹：Agent 工具回调 ctx 注入的会话/Agent 透传进命中日志。
			SessionID: working_memory.SessionIDFromCtx(ctx),
			AgentID:   working_memory.AgentIDFromCtx(ctx),
		}

		var chunks []biz.KnowledgeChunk
		var err error

		// US-14 全库路由解析顺序：显式 ID → scoped==1 单库 → scoped>1 内路由 → 全库路由。
		switch {
		case in.CollectionID != "":
			if !collectionAllowed(scoped, in.CollectionID) {
				return searchOutput{}, apierror.BadRequest(apierror.DomainKnowledge, fmt.Sprintf("knowledge_search: collection_id %q is not in scoped knowledge_bases", in.CollectionID))
			}
			// C4 小库整篇读：目标库总量低于阈值时直接返回全部文档正文，绕过分块碎片化。
			if fullDocs, ok := TryReadSmallCollectionFullContext(ctx, KnowledgeUsecaseFromContext(ctx), in.CollectionID); ok {
				out := searchOutput{
					Chunks:          make([]chunkSummary, 0, len(fullDocs)),
					FullContextMode: true,
					Coverage: &SearchCoverage{
						SearchedCollections: []string{in.CollectionID},
						TotalDocsScanned:    len(fullDocs),
						ReturnedCount:       len(fullDocs),
						Truncated:           false,
						Depth:               depth,
						Note:                "小库整篇读模式：已返回该知识库全部文档完整内容。",
					},
				}
				for _, d := range fullDocs {
					MarkOpenedDoc(ctx, d.DocID)
					out.Chunks = append(out.Chunks, chunkSummary{
						ID:      d.DocID + "-full",
						DocID:   d.DocID,
						Score:   1.0,
						Content: fmt.Sprintf("# %s (%s)\n%s", d.RelPath, d.UpdatedAt, d.Content),
					})
				}
				return out, nil
			}
			q.CollectionID = in.CollectionID
			chunks, err = searchSingleCollection(ctx, q)
		case len(scoped) == 1:
			q.CollectionID = scoped[0]
			chunks, err = searchSingleCollection(ctx, q)
		case len(scoped) > 1:
			fr := FederatedRetrieverFromContext(ctx)
			if fr == nil {
				return searchOutput{}, apierror.BadRequest(apierror.DomainKnowledge, "knowledge_search: federated retriever not configured for multi-collection search")
			}
			opts := knowledge.DefaultFederatedSearchOptions()
			opts.Strategy = knowledge.FederationRoute
			chunks, err = fr.SearchWithOptions(ctx, scoped, q, nil, "", opts)
		default:
			fr := FederatedRetrieverFromContext(ctx)
			if fr == nil {
				return searchOutput{}, apierror.BadRequest(apierror.DomainKnowledge, "knowledge_search: federated retriever not configured for collection-free search")
			}
			chunks, err = fr.SearchAll(ctx, q, nil, "", retrievalWorkspace(ctx))
		}
		if err != nil {
			// 脱敏：底层错误链可能含基础设施细节（host:port、连接串、SQL），
			// 模型可见错误只保留稳定 code 与通用文案；完整链路记服务端日志。
			lg.Warn("knowledge_search 检索失败",
				loggateway.StepID("tool.knowledge_search.fail"),
				loggateway.Err(err))
			if apierror.IsCode(err, apierror.CodeUnavailable) {
				return searchOutput{}, apierror.Unavailable(apierror.DomainKnowledge, "knowledge_search: retrieval service temporarily unavailable, please try again later")
			}
			return searchOutput{}, apierror.Internal(apierror.DomainKnowledge, "knowledge_search: search failed, please try again later")
		}

		// 29-token P2-2: cited 回采 — 每次检索调用发射 knowledge_recalled
		// notice 携带返回 chunk 集合，供引用回填 worker 度量命中率闭环。
		emitKnowledgeRecalledNotice(ctx, chunks, false)

		out := searchOutput{
			Chunks: make([]chunkSummary, 0, len(chunks)),
			Coverage: &SearchCoverage{
				ReturnedCount: len(chunks),
				Truncated:     len(chunks) >= in.TopK,
				Depth:         depth,
			},
		}
		if q.CollectionID != "" {
			out.Coverage.SearchedCollections = []string{q.CollectionID}
		} else if len(scoped) > 0 {
			out.Coverage.SearchedCollections = scoped
		}
		if isExhaustiveQuery(in.Query) {
			out.Coverage.Note = "此查询涉及穷尽性枚举，当前仅返回按相关性截断的前若干分段；如需完整清单请调用 knowledge_list 或 knowledge_find 核对并说明覆盖范围。"
		}

		searchedDocIDs := make([]string, 0, len(chunks))
		for _, ch := range chunks {
			out.Chunks = append(out.Chunks, chunkSummary{
				ID: ch.ID,
				// G-06：父子分块命中的子块渲染父块语境（ParentContent 非空时），
				// 模型侧直接拿到上下文；引用锚定仍走子块（emitKnowledgeRecalledNotice 不变）。
				Content:      ch.DisplayContent(),
				Score:        ch.Score,
				DocID:        ch.DocID,
				EvidenceKind: chunkEvidenceKind(ch.ID),
			})
			if ch.DocID != "" {
				searchedDocIDs = append(searchedDocIDs, ch.DocID)
			}
		}
		if len(out.Chunks) == 0 {
			out.Note = emptyKnowledgeSearchNote(ctx)
		} else {
			// C2 先读后答：登记已搜索文档，并引导模型用 knowledge_open 核对完整段落。
			MarkSearchedDocs(ctx, searchedDocIDs)
			if depth == "research" {
				out.Note = "Research mode: verify key claims by calling knowledge_open on the returned doc_ids and follow references with knowledge_links before answering."
			}
		}
		return out, nil
	}
	return function.NewFunctionTool(
		execute,
		function.WithName("knowledge_search"),
		function.WithDescription("Search knowledge bases for relevant text chunks using semantic similarity. Omit collection_id to smart-route across all accessible collections. Supports hybrid search (dense + sparse) and adaptive routing when available. Use this when you need factual information from knowledge bases that is NOT already in the injected ## L2+L3 memory block. If memory already lists the fact, answer from memory instead of searching. An empty chunks array means the knowledge base has no matching passages — do not retry with rephrased queries, and do not invent facts. Results with evidence_kind entity/edge are derived graph summaries, not verbatim source passages; verify them against the host document. For multi-collection search or quality verification, use knowledge_reflect instead."),
	)
}

// collectionAllowed 报告显式 collection_id 是否在 scoped 白名单内（scoped 为空 = 不限定）。
func collectionAllowed(scoped []string, id string) bool {
	if len(scoped) == 0 {
		return true
	}
	for _, sid := range scoped {
		if sid == id {
			return true
		}
	}
	return false
}

func emptyKnowledgeSearchNote(ctx context.Context) string {
	if MemoryL3GroundedFromContext(ctx) {
		return "No knowledge chunks. Matching memory facts were already injected this turn (see ## L2+L3 memory). Answer from those facts. Do not retry knowledge_search with a rephrased query. Do not invent names, report IDs, brands, phone numbers, or personal preferences."
	}
	return "No knowledge chunks — the knowledge base has no matching passages. Do not retry with a rephrased query. If injected memory also lacks the fact, say you do not have that record. Do not invent names, report IDs, brands, phone numbers, passwords, or personal preferences."
}

// searchSingleCollection 单库直搜：优先 AdaptiveRouter，退化 Retriever。
func searchSingleCollection(ctx context.Context, q biz.KnowledgeSearchQuery) ([]biz.KnowledgeChunk, error) {
	if router := AdaptiveRouterFromContext(ctx); router != nil {
		return router.Search(ctx, q, nil, "")
	}
	if ret := RetrieverFromContext(ctx); ret != nil {
		return ret.Search(ctx, q)
	}
	return nil, apierror.BadRequest(apierror.DomainKnowledge, "knowledge_search: retriever not configured in context")
}

// ── knowledge_recalled transparency notice (29-token P2-2: cited 回采) ──────

const (
	// knowledgeRecalledMaxChunks caps the chunks carried by one notice payload.
	knowledgeRecalledMaxChunks = 10
	// knowledgeRecalledMaxLineRunes caps one chunk preview line inside the payload.
	knowledgeRecalledMaxLineRunes = 120
)

// knowledgeRecalledChunk is one returned chunk inside the notice payload.
// ChunkID is the citation-tracking key; Line is a short preview for potential
// UI rendering (the citation trace reader resolves full content by ChunkID).
type knowledgeRecalledChunk struct {
	ChunkID string  `json:"chunk_id"`
	DocID   string  `json:"doc_id,omitempty"`
	Score   float32 `json:"score,omitempty"`
	Line    string  `json:"line,omitempty"`
	// N is the [n] citation index shown in ## Retrieved Knowledge.
	// Omitted on tool-path notices so later retrievals do not steal [1].
	N               int    `json:"n,omitempty"`
	CollectionID    string `json:"collection_id,omitempty"`
	EvidenceKind    string `json:"evidence_kind,omitempty"`
	EvidenceHash    string `json:"evidence_hash,omitempty"`
	EvidenceContent string `json:"evidence_content,omitempty"`
}

// knowledgeRecalledNoticePayload is the JSON content of a knowledge_recalled
// notice. Mirrored by the data-layer citation trace reader
// (internal/data/knowledge_citation.go).
type knowledgeRecalledNoticePayload struct {
	Chunks       []knowledgeRecalledChunk `json:"chunks"`
	WorkspaceID  string                   `json:"workspace_id,omitempty"`
	ViewerUserID int64                    `json:"viewer_user_id,omitempty"`
	OrgScope     []string                 `json:"org_scope,omitempty"`
}

// EmitKnowledgeRecalledNotice 供非工具路径复用同一 notice 载荷：首轮预检索
// 注入（internal/agent/knowledge_inject.go）检索到 chunks 后调用，让日常供粮
// 主路径同样进入 cited 回采闭环（P1，2026-08-15 评审修订）。
func EmitKnowledgeRecalledNotice(ctx context.Context, chunks []biz.KnowledgeChunk) {
	emitKnowledgeRecalledNotice(ctx, chunks, false)
}

// EmitNumberedKnowledgeRecalledNotice 与 cue 的 [n] 对齐：payload.n = 1..k。
// 仅预检索注入使用；工具检索不加 n，避免第二次召回把 [1] 抢走。
func EmitNumberedKnowledgeRecalledNotice(ctx context.Context, chunks []biz.KnowledgeChunk) {
	emitKnowledgeRecalledNotice(ctx, chunks, true)
}

// emitKnowledgeRecalledNotice emits one knowledge_recalled notice carrying the
// chunks returned by this retrieval call (best-effort, Informational per
// AS-EVT-01). No-op when there are no chunks or no ActivityEmitter in ctx
// (e.g. standalone tool execution outside a chat/team turn). Emit failures
// never break the tool call. Unlike the memory side there is no per-turn dedup
// guard: each retrieval call is a distinct candidate set, and one turn may
// legitimately carry multiple notices (the backfill reader handles that).
func emitKnowledgeRecalledNotice(ctx context.Context, chunks []biz.KnowledgeChunk, numbered bool) {
	if len(chunks) == 0 {
		return
	}
	emitter := biz.ActivityEmitterFromContext(ctx)
	if emitter == nil {
		return
	}
	payload := knowledgeRecalledNoticePayload{Chunks: make([]knowledgeRecalledChunk, 0, len(chunks))}
	payload.WorkspaceID = workspace.IDFromContext(ctx)
	payload.OrgScope = bizknowledge.OrgScopeFromContext(ctx)
	if viewer, ok := auth.FromContext(ctx); ok && viewer != nil {
		payload.ViewerUserID = viewer.UserID
	}
	n := 0
	for i, ch := range chunks {
		if i >= knowledgeRecalledMaxChunks {
			break
		}
		id := strings.TrimSpace(ch.ID)
		if id == "" {
			continue
		}
		line := strings.TrimSpace(ch.Content)
		if r := []rune(line); len(r) > knowledgeRecalledMaxLineRunes {
			line = string(r[:knowledgeRecalledMaxLineRunes]) + "…"
		}
		item := knowledgeRecalledChunk{
			ChunkID: id,
			DocID:   strings.TrimSpace(ch.DocID),
			Score:   ch.Score,
			Line:    line,
		}
		// 卡片是派生证据，保留检索时版本快照；其 ID 不指向真实 chunks 行。
		kind := chunkEvidenceKind(id)
		if kind != "" {
			item.CollectionID = ch.CollectionID
			item.EvidenceKind = kind
			item.EvidenceContent = ch.Content
			item.EvidenceHash = bizknowledge.GraphCardSourceHash(ch.Content)
		}
		if numbered {
			n++
			item.N = n
		}
		payload.Chunks = append(payload.Chunks, item)
	}
	if len(payload.Chunks) == 0 {
		return
	}
	content, err := json.Marshal(payload)
	if err != nil {
		return
	}
	// Emit failures are non-fatal: the notice is transparency/metrics-only and
	// must never break a tool call (same contract as the memory side).
	_ = emitter.EmitNotice(ctx, string(content), bizknowledge.KnowledgeRecalledNoticeType)
}

type reflectInput struct {
	CollectionIDs []string `json:"collection_ids,omitempty" jsonschema:"description=List of collection IDs to search across. Omit to smart-route across all accessible collections"`
	Query         string   `json:"query" jsonschema:"description=The original user query to reflect on,required"`
	TopK          int      `json:"top_k,omitempty" jsonschema:"description=Maximum number of results to return per collection"`
}

type reflectOutput struct {
	Evaluated       bool           `json:"evaluated"`
	Sufficient      bool           `json:"sufficient"`
	Confidence      float32        `json:"confidence"`
	SupplementQuery string         `json:"supplement_query,omitempty"`
	Chunks          []chunkSummary `json:"chunks"`
}

func NewReflectTool(lg loggateway.Logger) trpctool.CallableTool {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	execute := func(ctx context.Context, in reflectInput) (reflectOutput, error) {
		scoped := knowledgeCollectionsFromContext(ctx)
		// US-14：collection_ids 可选——留空时先用 scoped，仍为空则全库路由。
		if len(in.CollectionIDs) == 0 && len(scoped) > 0 {
			in.CollectionIDs = scoped
		}
		if len(scoped) > 0 {
			for _, id := range in.CollectionIDs {
				if !collectionAllowed(scoped, id) {
					return reflectOutput{}, apierror.BadRequest(apierror.DomainKnowledge, fmt.Sprintf("knowledge_reflect: collection_id %q is not in scoped knowledge_bases", id))
				}
			}
		}
		if in.Query == "" {
			return reflectOutput{}, apierror.BadRequest(apierror.DomainKnowledge, "knowledge_reflect: query is required")
		}
		if in.TopK <= 0 {
			in.TopK = 5
		}

		q := biz.KnowledgeSearchQuery{
			Query: in.Query,
			TopK:  in.TopK,
			// 词条优先写回：日记流水仅 provenance，不进工具默认检索。
			ExcludePathPrefixes: []string{bizknowledge.WriteBackInboxPrefix},
			// G-15 审计足迹：Agent 工具回调 ctx 注入的会话/Agent 透传进命中日志。
			SessionID: working_memory.SessionIDFromCtx(ctx),
			AgentID:   working_memory.AgentIDFromCtx(ctx),
		}

		var chunks []biz.KnowledgeChunk
		var err error

		if fr := FederatedRetrieverFromContext(ctx); fr != nil {
			if len(in.CollectionIDs) == 0 {
				// US-14：无显式 ID 且无 scoped → 全库智能路由（零库返回空结果）。
				chunks, err = fr.SearchAll(ctx, q, nil, "", retrievalWorkspace(ctx))
			} else {
				chunks, err = fr.Search(ctx, in.CollectionIDs, q, nil, "")
			}
		} else if len(in.CollectionIDs) == 0 {
			return reflectOutput{}, apierror.BadRequest(apierror.DomainKnowledge, "knowledge_reflect: collection_ids is required")
		} else if router := AdaptiveRouterFromContext(ctx); router != nil {
			if len(in.CollectionIDs) == 1 {
				q.CollectionID = in.CollectionIDs[0]
				chunks, err = router.Search(ctx, q, nil, "")
			} else {
				return reflectOutput{}, apierror.BadRequest(apierror.DomainKnowledge, "knowledge_reflect: federated retriever not configured for multi-collection search")
			}
		} else if ret := RetrieverFromContext(ctx); ret != nil {
			if len(in.CollectionIDs) == 1 {
				q.CollectionID = in.CollectionIDs[0]
				chunks, err = ret.Search(ctx, q)
			} else {
				return reflectOutput{}, apierror.BadRequest(apierror.DomainKnowledge, "knowledge_reflect: federated retriever not configured for multi-collection search")
			}
		} else {
			return reflectOutput{}, apierror.BadRequest(apierror.DomainKnowledge, "knowledge_reflect: retriever not configured in context")
		}
		if err != nil {
			return reflectOutput{}, apierror.Internal(apierror.DomainKnowledge, fmt.Sprintf("knowledge_reflect: %s", err.Error()))
		}

		// 29-token P2-2: 同 knowledge_search — 反射检索同样发射回采 notice。
		emitKnowledgeRecalledNotice(ctx, chunks, false)

		out := reflectOutput{
			Chunks: make([]chunkSummary, 0, len(chunks)),
		}

		if ev := RetrievalEvaluatorFromContext(ctx); ev != nil && len(chunks) > 0 {
			assessment, evalErr := ev.Evaluate(ctx, in.Query, chunks)
			if evalErr == nil && assessment != nil {
				out.Evaluated = assessment.Evaluated
				out.Sufficient = assessment.Sufficient
				out.Confidence = assessment.Confidence
				out.SupplementQuery = assessment.SupplementQuery
			} else if evalErr != nil {
				lg.Warn("evaluation failed",
					loggateway.StepID("tool.knowledge_reflect.eval_fail"),
					loggateway.Err(evalErr))
			}
		}

		for _, ch := range chunks {
			// G-06：父子分块命中用父块语境作正文（G-06 回填 ParentContent 时）；
			// 否则保留子块原文——citation 回采链（emitKnowledgeRecalledNotice）同样基于子块。
			out.Chunks = append(out.Chunks, chunkSummary{
				ID:           ch.ID,
				Content:      ch.DisplayContent(),
				Score:        ch.Score,
				DocID:        ch.DocID,
				EvidenceKind: chunkEvidenceKind(ch.ID),
			})
		}
		return out, nil
	}
	return function.NewFunctionTool(
		execute,
		function.WithName("knowledge_reflect"),
		function.WithDescription("Reflect on knowledge search results across collections. Omit collection_ids to smart-route across all accessible collections. Evaluates retrieval quality, determines if results are sufficient, and suggests supplementary queries if needed. evaluated=false means sufficiency is unknown; empty results are insufficient. Results with evidence_kind entity/edge are derived graph summaries rather than verbatim source passages. Use this after knowledge_search when you need to verify result quality or search across multiple knowledge bases."),
	)
}
