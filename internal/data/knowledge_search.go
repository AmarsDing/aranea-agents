package data

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/safego"

	"github.com/lib/pq"
	"github.com/pgvector/pgvector-go"
)

// ListChunksByDocumentsForSearch keeps graph expansion/card projection inside
// the same path, metadata and ACL scope as the initial lexical/vector search.
func (r *knowledgeRepo) ListChunksByDocumentsForSearch(ctx context.Context, q biz.KnowledgeSearchQuery, docIDs []string, limitPerDoc int) ([]biz.KnowledgeChunk, error) {
	if strings.TrimSpace(q.CollectionID) == "" || len(docIDs) == 0 || limitPerDoc <= 0 {
		return nil, nil
	}
	args := []any{q.CollectionID, pq.Array(docIDs)}
	clauses := ""
	if c, a := pathPrefixClause(q.PathPrefix, "$1", len(args)+1); c != "" {
		clauses += "\n" + c
		args = append(args, a)
	}
	if c, a := pathExcludeClause(q.ExcludePathPrefixes, "$1", len(args)+1); c != "" {
		clauses += "\n" + c
		args = append(args, a...)
	}
	if q.FilterJSON != "" {
		clauses += fmt.Sprintf("\nAND metadata @> $%d::jsonb", len(args)+1)
		args = append(args, json.RawMessage(q.FilterJSON))
	}
	if c, a := docChunkVisibilityClause(ctx, "$1", len(args)+1); c != "" {
		clauses += "\n" + c
		args = append(args, a...)
	}
	limitPH := len(args) + 1
	args = append(args, limitPerDoc)
	raw := fmt.Sprintf(`
SELECT id, doc_id, collection_id, content, metadata::text, chunk_index, parent_chunk_id, 0::float4 AS score
FROM (
  SELECT id, doc_id, collection_id, content, metadata, chunk_index, parent_chunk_id,
         ROW_NUMBER() OVER (PARTITION BY doc_id ORDER BY chunk_index) AS rn
  FROM knowledge_chunks
  WHERE collection_id = $1 AND chunk_role = 'child' AND doc_id = ANY($2)
  %s
) t
WHERE rn <= $%d
ORDER BY doc_id, chunk_index`, clauses, limitPH)
	rows, err := r.data.PostgresRead().QueryContext(ctx, raw, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	return scanChunks(rows)
}

// recencyDecayLambda 检索轻时间衰减系数（P1，2026-08-15 评审修订），单位 s⁻¹。
// 取 λ = -ln(0.9) / (180×86400) ≈ 6.774e-9：文档 180 天未更新 ≈ ×0.9，
// 月尺度微调排序，不压倒语义分；5 年旧文 ≈ ×0.34。时间源用
// knowledge_documents.updated_at（人改词条/写回正文才会拨动），不用
// chunks.created_at——整页重插会把旧知识的时间戳刷成「刚才」。
const recencyDecayLambda = 6.774e-9

// recencyScoreSQL 把基础语义分包成「分 × exp(-λ·age) × stale降权 × 来源档位权重」表达式（C7）；
// JOIN 别名 d 固定指向 knowledge_documents。GREATEST 防时钟回拨产生负 age（反而加分）。
// stale 降权（P1-c）：M4 stale 治理置位 d.stale_at 的陈旧词条 ×0.5——降权非排除。
// 来源档位权重（C7）：甲档 alpha ×1.15、乙档 beta ×1.0、丙档 gamma ×0.75。
func recencyScoreSQL(base string) string {
	return fmt.Sprintf(`(%s) * EXP(-%g * GREATEST(EXTRACT(EPOCH FROM (now() - d.updated_at)), 0)) * CASE WHEN d.stale_at IS NULL THEN 1.0 ELSE 0.5 END * CASE COALESCE(d.index_tier, 'alpha') WHEN 'alpha' THEN 1.15 WHEN 'beta' THEN 1.0 ELSE 0.75 END`, base, recencyDecayLambda)
}

// recencyJoinSQL 是 recencyScoreSQL 配套的 JOIN 子句；主表别名固定 c。
const recencyJoinSQL = `JOIN knowledge_documents d ON d.id = c.doc_id`

// chunkMetaWithDocSQL C6：在返回的分块元数据中附带文档更新日期与索引档位，供提示词时间推理与引用展示使用。
const chunkMetaWithDocSQL = `(COALESCE(c.metadata, '{}'::jsonb) || jsonb_build_object('updated_at', to_char(d.updated_at, 'YYYY-MM-DD'), 'index_tier', COALESCE(NULLIF(d.index_tier, ''), 'alpha')))::text`

// annCandidateLimit 是 IVFFlat 内层窗口：先按向量距离取候选，再在窗口上算
// recency/stale 重排。topK×4，下限 20、上限 80——既让索引可用，又给时间衰减留候选。
func annCandidateLimit(topK int) int {
	if topK <= 0 {
		topK = 5
	}
	n := topK * 4
	if n < 20 {
		n = 20
	}
	if n > 80 {
		n = 80
	}
	return n
}

// denseANNSearchSQL 内层 JOIN chunk_embeddings 侧表取当前 dim 向量，ORDER BY
// ce.embedding::vector(N) <=> $1 走 per-dim partial HNSW（索引建在 cast 表达式
// 上——pgvector 不接受裸型列建 opclass，查询侧必须用同一表达式方能命中）；
// 外层对候选集套 recency/stale 表达式再 LIMIT topK。clauses 作用于内层（主表
// 别名 c，doc_id 引用必须经 qualifyChunkDocClause 限定——JOIN 后 chunks/
// chunk_embeddings 同名 doc_id 并存，未限定引用 PG 42702），overfetchPH /
// topKPH 是 LIMIT 占位序号。
// G-39（ADR-KN-20261021-G）：dim 以查询向量长度（Go 侧 len）字面值内联
// （注入安全：纯 int），令 partial 谓词对 generic plan 亦可证；`ce.dim = N`
// + cast 使跨维度比较（22P02）结构性不可能——比较只发生在同 dim 桶内。
// G-06：chunk_role='child' 谓词显式排除父块语境行（侧表无父块行本已挡，
// 统一谓词防未来父子检索层演化时破口子）。ce.embedding IS NOT NULL 是对
// 侧表列可空（schema 未加 NOT NULL）的兜底——在树写路径恒非空，但一行越
// 权脏行（手工回填/未来迁移）不应让外层 score Scan NULL 而当掉整条 dense
// 腿（卡片档同款 IS NOT NULL 对称）。
func denseANNSearchSQL(clauses string, dim, overfetchPH, topKPH int) string {
	return fmt.Sprintf(`
SELECT c.id, c.doc_id, c.collection_id, c.content, c.metadata::text, c.chunk_index, c.parent_chunk_id,
       %s AS score
FROM (
  SELECT c.id, c.doc_id, c.collection_id, c.content, c.metadata, c.chunk_index, c.parent_chunk_id, ce.embedding
  FROM knowledge_chunks c
  JOIN chunk_embeddings ce ON ce.chunk_id = c.id AND ce.dim = %d
  WHERE c.collection_id = $2
    AND c.chunk_role = 'child'
    AND ce.embedding IS NOT NULL
    %s
  ORDER BY ce.embedding::vector(%d) <=> $1::vector
  LIMIT $%d
) c
%s
ORDER BY score DESC
LIMIT $%d`, recencyScoreSQL(`1 - (c.embedding <=> $1::vector)`), dim, clauses, dim, overfetchPH, recencyJoinSQL, topKPH)
}

// qualifyChunkDocClause 把可见性/路径子句中未限定表的 `AND doc_id ` 前缀改写
// 为 `AND c.doc_id `（G-39 侧表 JOIN 后 chunks c 与 chunk_embeddings ce 同名
// doc_id 列并存，未限定引用 PG 报 42702 ambiguous）。仅 dense 召回构建处
// 使用（子句生成器契约：doc_id 引用恒以 "AND doc_id " 前缀出现）。
func qualifyChunkDocClause(clause string) string {
	return strings.Replace(clause, "AND doc_id ", "AND c.doc_id ", 1)
}

func (r *knowledgeRepo) SearchChunks(ctx context.Context, q biz.KnowledgeSearchQuery, queryEmbedding []float32) ([]biz.KnowledgeChunk, error) {
	if len(queryEmbedding) == 0 {
		return nil, apierror.BadRequest(apierror.DomainKnowledge, "embedding is empty")
	}
	vec := pgvector.NewVector(queryEmbedding)
	args := []any{vec, q.CollectionID}
	clauses := ""
	// doc_id 子句必须限定到主表别名 c（G-39 侧表 JOIN 后 doc_id 双名并存）。
	if c, a := pathPrefixClause(q.PathPrefix, "$2", len(args)+1); c != "" {
		clauses += "\n  " + qualifyChunkDocClause(c)
		args = append(args, a)
	}
	if c, a := pathExcludeClause(q.ExcludePathPrefixes, "$2", len(args)+1); c != "" {
		clauses += "\n  " + qualifyChunkDocClause(c)
		args = append(args, a...)
	}
	if q.FilterJSON != "" {
		clauses += fmt.Sprintf("\n  AND metadata @> $%d::jsonb", len(args)+1)
		args = append(args, json.RawMessage(q.FilterJSON))
	}
	if q.MinScore > 0 {

		clauses += fmt.Sprintf("\n  AND (1 - (ce.embedding <=> $1::vector)) >= $%d", len(args)+1)
		args = append(args, q.MinScore)
	}
	if c, a := docChunkVisibilityClause(ctx, "$2", len(args)+1); c != "" {
		clauses += "\n  " + qualifyChunkDocClause(c)
		args = append(args, a...)
	}
	overfetch := 0
	if q.TopK > 0 {
		overfetch = annCandidateLimit(q.TopK)
	}
	overfetchPH := len(args) + 1
	args = append(args, overfetch)
	topKPH := len(args) + 1
	args = append(args, q.TopK)
	raw := denseANNSearchSQL(clauses, len(queryEmbedding), overfetchPH, topKPH)

	tx, err := r.data.Postgres().BeginTx(ctx, nil)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer func() { _ = tx.Rollback() }()
	applyKnowledgeHNSWSettings(ctx, tx, r.lg)
	rows, err := tx.QueryContext(ctx, raw, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()

	var out []biz.KnowledgeChunk
	for rows.Next() {
		var ch biz.KnowledgeChunk
		if err := rows.Scan(&ch.ID, &ch.DocID, &ch.CollectionID, &ch.Content, &ch.MetadataJSON, &ch.ChunkIndex, &ch.ParentChunkID, &ch.Score); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		out = append(out, ch)
	}
	if err := rows.Err(); err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	if err := rows.Close(); err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	if err := tx.Commit(); err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	return out, nil
}

// SearchChunksBM25 词法召回：原查询的 tsvector + trigram（短针另加 substring），
// 并对中文问句抽取内容针后 RRF 融合。Agent 完整问句不得依赖 embedding 才能命中。
func (r *knowledgeRepo) SearchChunksBM25(ctx context.Context, q biz.KnowledgeSearchQuery) ([]biz.KnowledgeChunk, error) {
	extraClauses := ""
	var extraArgs []any
	if c, a := pathPrefixClause(q.PathPrefix, "$2", 3+len(extraArgs)); c != "" {
		extraClauses += "\n  " + c
		extraArgs = append(extraArgs, a)
	}
	if c, a := pathExcludeClause(q.ExcludePathPrefixes, "$2", 3+len(extraArgs)); c != "" {
		extraClauses += "\n  " + c
		extraArgs = append(extraArgs, a...)
	}
	if q.FilterJSON != "" {
		extraClauses += fmt.Sprintf("\n  AND metadata @> $%d::jsonb", 3+len(extraArgs))
		extraArgs = append(extraArgs, json.RawMessage(q.FilterJSON))
	}
	if c, a := docChunkVisibilityClause(ctx, "$2", 3+len(extraArgs)); c != "" {
		extraClauses += "\n  " + c
		extraArgs = append(extraArgs, a...)
	}

	// A5：彻底去掉两路全表扫描（searchChunksBigramOverlap 7.98s 与 searchChunksSubstring 31.5s），
	// 改为全走 GIN 索引的两路并发检索（应用层中文二元组/英文词元 tsvector + pg_trgm），
	// 且每路独立限时（lexicalBranchTimeout = 1.5s），超时的一路直接丢弃不拖累其他路。
	const lexicalBranchTimeout = 1500 * time.Millisecond

	var searches []func(branchCtx context.Context) ([]biz.KnowledgeChunk, error)
	var weights []float64
	variants := bizknowledge.LexicalSearchQueries(q.Query)
	// 各变体的分词路共用一次词元频率统计（12-08）：原先每个变体各数一遍，同一批常见词元
	// （ui≈5 万块、路径里的 hotcraftflow≈2.9 万块）冷启动时被并发重复计数，拖满 1.5s 超时。
	var unionToks []string
	seenTok := map[string]bool{}
	for _, v := range variants {
		for _, tok := range bizknowledge.SearchQueryTokens(v) {
			if !seenTok[tok] {
				seenTok[tok] = true
				unionToks = append(unionToks, tok)
			}
		}
	}
	var dfOnce sync.Once
	var dfMap map[string]float64
	var dfErr error
	sharedDF := func(branchCtx context.Context) (map[string]float64, error) {
		dfOnce.Do(func() { dfMap, dfErr = r.searchTokenDocFreqs(branchCtx, q.CollectionID, unionToks) })
		return dfMap, dfErr
	}
	// 分词路只跑一次，词元取所有变体的并集（12-08 晚）：变体是原句的片段，它们的词元原句里
	// 都有，原句那一次已按 IDF 对全部词元打分；原先每个变体各跑一遍分词路，整句提问约 8 个
	// 变体 × 125ms 并发抢库，中位 0.70 秒、95 分位 1.23 秒。变体只跑全文与三元组两路（各约 1ms）。
	if len(unionToks) > 0 {
		one := q
		searches = append(searches, func(branchCtx context.Context) ([]biz.KnowledgeChunk, error) {
			dfs, err := sharedDF(branchCtx)
			if err != nil {
				return nil, err
			}
			return r.searchChunksSearchTokens(branchCtx, one, unionToks, dfs, extraClauses, extraArgs)
		})
		weights = append(weights, 1)
	}
	for _, query := range variants {
		query := query
		one := q
		one.Query = query
		searches = append(searches, func(branchCtx context.Context) ([]biz.KnowledgeChunk, error) {
			return r.searchChunksTsvector(branchCtx, one, extraClauses, extraArgs)
		})
		searches = append(searches, func(branchCtx context.Context) ([]biz.KnowledgeChunk, error) {
			return r.searchChunksTrigram(branchCtx, one, extraClauses, extraArgs)
		})
		weights = append(weights, lexicalAuxBranchWeight, lexicalAuxBranchWeight)
	}

	results := make([][]biz.KnowledgeChunk, len(searches))
	errs := make([]error, len(searches))
	var wg sync.WaitGroup
	for i, search := range searches {
		wg.Add(1)
		i, search := i, search
		safego.Go(ctx, "knowledge.search.lexical_branch", func() {
			defer wg.Done()
			branchCtx, cancel := context.WithTimeout(ctx, lexicalBranchTimeout)
			defer cancel()
			results[i], errs[i] = search(branchCtx)
		})
	}
	wg.Wait()

	var successful [][]biz.KnowledgeChunk
	var okWeights []float64
	var firstErr error
	for i := range results {
		if errs[i] == nil {
			successful = append(successful, results[i])
			okWeights = append(okWeights, weights[i])
		} else if firstErr == nil {
			firstErr = errs[i]
		}
	}
	if len(successful) == 0 {
		return nil, firstErr
	}
	return mergeWeightedBM25Rankings(successful, okWeights, q.TopK), nil
}

// lexicalAuxBranchWeight 全文（simple 配置不切中文）与三元组两路在融合时的权重，分词路为 1。
// 12-08：可见性谓词修好后这两路不再超时被丢弃，但它们对中文是弱信号（三元组对「UI」这类短词
// 几乎命中所有块），等权融合会把分词路排好的结果冲散。实测（工作区文档库，两套问题集）权重越低越好：
// 20 题 MRR@10 1.0→0.742、0.3→0.800、0→0.875；22 题纯词法关键词题 hit@1 0.75→1.00。
// 取 0.1 而不是 0：分词路失败或超时时，这两路仍能给出有序结果。
const lexicalAuxBranchWeight = 0.1

// searchChunksSearchTokens A5：查询应用层分词向量列 search_tokens（GIN 倒排索引），
// 解决 PG simple 配置不切中文的问题，且全程走索引。
//
// 排序（v2，12-08）：词元按稀有度（BM25 形式 IDF）加权求和，标题与路径命中（A 权重）额外
// 加 1.5 倍；按查询词元总权重归一。原先的 ts_rank_cd 不看稀有度，长文里散落的常见二元组
// （「规划」「基础」）会把真正对题的文档挤下去。两步走：
//  1. 用 GIN 索引统计每个词元在本库的分块数（df），算 IDF；
//  2. 候选过滤只用不太常见的词元（df/N ≤ searchTokenCommonRatio），全都常见时取最稀有的 3 个，
//     避免常见词元把候选集撑到上万行；打分仍用全部词元。
const (
	searchTokenCommonRatio  = 0.2
	searchTokenTitleBoost   = 1.5
	searchTokenFallbackRare = 3
	// searchTokenScoreMax 参与打分的词元上限（按 IDF 取最稀有的），见 searchChunksSearchTokens。
	searchTokenScoreMax = 16
	// searchTokenFilterMax 候选过滤用的词元上限（按 df 取最稀有的）。
	searchTokenFilterMax = 12
)

// dfs 为预先算好的词元频率（SearchChunksBM25 各变体共用）；nil 时本函数自己查。
func (r *knowledgeRepo) searchChunksSearchTokens(ctx context.Context, q biz.KnowledgeSearchQuery, toks []string, dfs map[string]float64, extraClauses string, extraArgs []any) ([]biz.KnowledgeChunk, error) {
	if len(toks) == 0 {
		return nil, nil
	}
	type tokStat struct {
		tok string
		df  float64
		idf float64
	}
	var n float64
	if err := r.data.Postgres().QueryRowContext(ctx,
		`SELECT GREATEST(chunk_count, 1) FROM knowledge_collections WHERE id = $1`, q.CollectionID).Scan(&n); err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	if dfs == nil {
		var err error
		if dfs, err = r.searchTokenDocFreqs(ctx, q.CollectionID, toks); err != nil {
			return nil, err
		}
	}
	var stats []tokStat
	for _, tok := range toks {
		df := dfs[tok]
		if df <= 0 {
			continue // 库里没有的词元不参与打分与过滤
		}
		if df > n {
			n = df
		}
		stats = append(stats, tokStat{tok: tok, df: df})
	}
	if len(stats) == 0 {
		return nil, nil
	}
	scoreToks := make([]string, 0, len(stats))
	scoreIDF := make([]float64, 0, len(stats))
	idfSum := 0.0
	var filter []string
	for i := range stats {
		stats[i].idf = bizknowledge.SearchTokenIDF(n, stats[i].df)
		scoreToks = append(scoreToks, stats[i].tok)
		scoreIDF = append(scoreIDF, stats[i].idf)
		idfSum += stats[i].idf
		if stats[i].df/n <= searchTokenCommonRatio {
			filter = append(filter, stats[i].tok)
		}
	}
	if len(filter) == 0 {
		sort.Slice(stats, func(i, j int) bool { return stats[i].idf > stats[j].idf })
		for i := 0; i < len(stats) && i < searchTokenFallbackRare; i++ {
			filter = append(filter, stats[i].tok)
		}
	} else if len(filter) > searchTokenFilterMax {
		// 候选过滤只用最稀有的若干词元：整句提问的词元并集可达数十个，全部「或」起来
		// 会把候选撑到数千块，每块都要打分（12-08 实测单条 325ms）。
		dfOf := make(map[string]float64, len(stats))
		for _, s := range stats {
			dfOf[s.tok] = s.df
		}
		sort.SliceStable(filter, func(i, j int) bool { return dfOf[filter[i]] < dfOf[filter[j]] })
		filter = filter[:searchTokenFilterMax]
	}
	if idfSum <= 0 {
		idfSum = 1
	}

	// 打分只用最稀有的若干词元：整句提问词元可达 32 个，常见词元 IDF 低、几乎不改变排序，
	// 却让每个候选块多做一倍的匹配。
	if len(scoreToks) > searchTokenScoreMax {
		order := make([]int, len(scoreToks))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(a, b int) bool { return scoreIDF[order[a]] > scoreIDF[order[b]] })
		keptToks := make([]string, 0, searchTokenScoreMax)
		keptIDF := make([]float64, 0, searchTokenScoreMax)
		idfSum = 0
		for _, i := range order[:searchTokenScoreMax] {
			keptToks = append(keptToks, scoreToks[i])
			keptIDF = append(keptIDF, scoreIDF[i])
			idfSum += scoreIDF[i]
		}
		scoreToks, scoreIDF = keptToks, keptIDF
		if idfSum <= 0 {
			idfSum = 1
		}
	}

	args := []any{strings.Join(filter, " | "), q.CollectionID}
	args = append(args, extraArgs...)
	toksPH, idfPH, sumPH, topKPH := len(args)+1, len(args)+2, len(args)+3, len(args)+4
	args = append(args, pq.Array(scoreToks), pq.Array(scoreIDF), idfSum, q.TopK)
	// 每个词元的查询表达式只解析一次（MATERIALIZED 防止被内联回逐行解析）。
	scoreExpr := fmt.Sprintf(`(SELECT COALESCE(SUM(qt.idf * (
	    (c.search_tokens @@ qt.q)::int
	  + %g * (c.search_tokens @@ qt.qa)::int)), 0)
	 FROM qt) / $%d::float8`, searchTokenTitleBoost, sumPH)
	raw := fmt.Sprintf(`
WITH qt AS MATERIALIZED (
  SELECT to_tsquery('simple', u.tok) AS q, to_tsquery('simple', u.tok || ':A') AS qa, u.idf
  FROM unnest($%d::text[], $%d::float8[]) AS u(tok, idf)
)
SELECT c.id, c.doc_id, c.collection_id, c.content, %s, c.chunk_index, c.parent_chunk_id,
       %s AS score
FROM knowledge_chunks c
%s
WHERE c.collection_id = $2
  AND c.chunk_role = 'child'
  AND c.search_tokens IS NOT NULL
  AND c.search_tokens @@ to_tsquery('simple', $1)
  %s
ORDER BY score DESC
LIMIT $%d`, toksPH, idfPH, chunkMetaWithDocSQL, recencyScoreSQL(scoreExpr), recencyJoinSQL, extraClauses, topKPH)

	out, err := r.data.Postgres().QueryContext(ctx, raw, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer out.Close()
	return scanChunks(out)
}

// searchTokenDFCache 词元分块频率（df）的进程内缓存，按「库 + 词元」键、5 分钟过期。
// df 变化缓慢，而常见词元（路径里的 hotcraftflow、ui 等，df 数万）每次重新计数要扫上万行。
// df=0 不缓存：新写入的词元要立刻可检索。
var searchTokenDFCache = struct {
	sync.Mutex
	m map[string]searchTokenDFEntry
}{m: make(map[string]searchTokenDFEntry)}

type searchTokenDFEntry struct {
	df float64
	at time.Time
}

const (
	searchTokenDFTTL     = 5 * time.Minute
	searchTokenDFMaxKeys = 50000
)

// searchTokenDocFreqs 返回各词元在本库子分块中的出现块数；命中缓存的不再查库。
func (r *knowledgeRepo) searchTokenDocFreqs(ctx context.Context, collectionID string, toks []string) (map[string]float64, error) {
	out := make(map[string]float64, len(toks))
	now := time.Now()
	var missing []string
	searchTokenDFCache.Lock()
	for _, tok := range toks {
		if e, ok := searchTokenDFCache.m[collectionID+"\x00"+tok]; ok && now.Sub(e.at) < searchTokenDFTTL {
			out[tok] = e.df
			continue
		}
		missing = append(missing, tok)
	}
	searchTokenDFCache.Unlock()
	if len(missing) == 0 {
		return out, nil
	}
	rows, err := r.data.Postgres().QueryContext(ctx, `
SELECT t.tok,
       (SELECT COUNT(*) FROM knowledge_chunks k
         WHERE k.collection_id = $2 AND k.chunk_role = 'child'
           AND k.search_tokens IS NOT NULL
           AND k.search_tokens @@ to_tsquery('simple', t.tok))
FROM unnest($1::text[]) AS t(tok)`, pq.Array(missing), collectionID)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	fresh := make(map[string]float64, len(missing))
	for rows.Next() {
		var tok string
		var df float64
		if err := rows.Scan(&tok, &df); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		out[tok] = df
		if df > 0 {
			fresh[tok] = df
		}
	}
	if err := rows.Err(); err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	searchTokenDFCache.Lock()
	if len(searchTokenDFCache.m)+len(fresh) > searchTokenDFMaxKeys {
		searchTokenDFCache.m = make(map[string]searchTokenDFEntry) // 粗粒度淘汰：满了整体清空
	}
	for tok, df := range fresh {
		searchTokenDFCache.m[collectionID+"\x00"+tok] = searchTokenDFEntry{df: df, at: now}
	}
	searchTokenDFCache.Unlock()
	return out, nil
}

func (r *knowledgeRepo) searchChunksTsvector(ctx context.Context, q biz.KnowledgeSearchQuery, extraClauses string, extraArgs []any) ([]biz.KnowledgeChunk, error) {
	raw := fmt.Sprintf(`
SELECT c.id, c.doc_id, c.collection_id, c.content, %s, c.chunk_index, c.parent_chunk_id,
       %s AS score
FROM knowledge_chunks c
%s
WHERE c.collection_id = $2
  AND c.chunk_role = 'child'
  AND to_tsvector('simple', c.content) @@ plainto_tsquery('simple', $1)
  %s
ORDER BY score DESC
LIMIT $%d`, chunkMetaWithDocSQL, recencyScoreSQL(`ts_rank(to_tsvector('simple', c.content), plainto_tsquery('simple', $1))`), recencyJoinSQL, extraClauses, 3+len(extraArgs))

	args := []any{q.Query, q.CollectionID}
	args = append(args, extraArgs...)
	args = append(args, q.TopK)
	rows, err := r.data.Postgres().QueryContext(ctx, raw, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	return scanChunks(rows)
}

func (r *knowledgeRepo) searchChunksTrigram(ctx context.Context, q biz.KnowledgeSearchQuery, extraClauses string, extraArgs []any) ([]biz.KnowledgeChunk, error) {

	raw := fmt.Sprintf(`
SELECT c.id, c.doc_id, c.collection_id, c.content, %s, c.chunk_index, c.parent_chunk_id,
       %s AS score
FROM knowledge_chunks c
%s
WHERE c.collection_id = $2
  AND c.chunk_role = 'child'
  AND c.content %%> $1
  %s
ORDER BY score DESC
LIMIT $%d`, chunkMetaWithDocSQL, recencyScoreSQL(`word_similarity($1, c.content)`), recencyJoinSQL, extraClauses, 3+len(extraArgs))

	args := []any{q.Query, q.CollectionID}
	args = append(args, extraArgs...)
	args = append(args, q.TopK)
	rows, err := r.data.Postgres().QueryContext(ctx, raw, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	return scanChunks(rows)
}

// searchChunksBigramOverlap（P1-3）：按命中的 CJK bigram 数计分。
// 只数 bigram 是否出现于正文（position > 0），不做词频——问句检索里
// 「命中多少个不同 2 字词」比单字词频更接近语义重叠。
func (r *knowledgeRepo) searchChunksBigramOverlap(ctx context.Context, q biz.KnowledgeSearchQuery, bigrams []string, extraClauses string, extraArgs []any) ([]biz.KnowledgeChunk, error) {
	raw := fmt.Sprintf(`
SELECT c.id, c.doc_id, c.collection_id, c.content, c.metadata::text, c.chunk_index, c.parent_chunk_id,
       %s AS score
FROM knowledge_chunks c
%s
WHERE c.collection_id = $2
  AND c.chunk_role = 'child'
  AND (SELECT COUNT(*) FROM unnest($1::text[]) bg WHERE position(bg in c.content) > 0) > 0
  %s
ORDER BY score DESC
LIMIT $%d`, recencyScoreSQL(`(SELECT COUNT(*) FROM unnest($1::text[]) bg WHERE position(bg in c.content) > 0)::float4`), recencyJoinSQL, extraClauses, 3+len(extraArgs))

	args := []any{pq.Array(bigrams), q.CollectionID}
	args = append(args, extraArgs...)
	args = append(args, q.TopK)
	rows, err := r.data.Postgres().QueryContext(ctx, raw, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	return scanChunks(rows)
}

func (r *knowledgeRepo) searchChunksSubstring(ctx context.Context, q biz.KnowledgeSearchQuery, extraClauses string, extraArgs []any) ([]biz.KnowledgeChunk, error) {
	raw := fmt.Sprintf(`
SELECT c.id, c.doc_id, c.collection_id, c.content, c.metadata::text, c.chunk_index, c.parent_chunk_id,
       %s AS score
FROM knowledge_chunks c
%s
WHERE c.collection_id = $2
  AND c.chunk_role = 'child'
  AND position(lower($1) in lower(c.content)) > 0
  %s
ORDER BY score DESC
LIMIT $%d`, recencyScoreSQL(`1.0`), recencyJoinSQL, extraClauses, 3+len(extraArgs))

	args := []any{q.Query, q.CollectionID}
	args = append(args, extraArgs...)
	args = append(args, q.TopK)
	rows, err := r.data.Postgres().QueryContext(ctx, raw, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	return scanChunks(rows)
}

func mergeBM25Rankings(rankings [][]biz.KnowledgeChunk, topK int) []biz.KnowledgeChunk {
	return mergeWeightedBM25Rankings(rankings, nil, topK)
}

// mergeWeightedBM25Rankings 按路加权的 RRF 融合；weights 为 nil 或缺项时该路按 1 计。
func mergeWeightedBM25Rankings(rankings [][]biz.KnowledgeChunk, weights []float64, topK int) []biz.KnowledgeChunk {
	const rrfK = 60
	type scoredChunk struct {
		chunk biz.KnowledgeChunk
		score float64
	}
	byID := make(map[string]*scoredChunk)
	for bi, ranking := range rankings {
		branchWeight := 1.0
		if bi < len(weights) {
			branchWeight = weights[bi]
		}
		branchMax := 0.0
		for _, chunk := range ranking {
			if s := float64(chunk.Score); s > branchMax {
				branchMax = s
			}
		}
		for rank, chunk := range ranking {
			item := byID[chunk.ID]
			if item == nil {
				copy := chunk
				item = &scoredChunk{chunk: copy}
				byID[chunk.ID] = item
			}
			weight := 1.0
			if branchMax > 0 {
				weight = float64(chunk.Score) / branchMax
			}
			item.score += branchWeight * weight / float64(rrfK+rank+1)
		}
	}
	merged := make([]biz.KnowledgeChunk, 0, len(byID))
	for _, item := range byID {
		item.chunk.Score = float32(item.score)
		merged = append(merged, item.chunk)
	}
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].Score == merged[j].Score {
			return merged[i].ID < merged[j].ID
		}
		return merged[i].Score > merged[j].Score
	})
	if topK > 0 && len(merged) > topK {
		merged = merged[:topK]
	}
	return merged
}
