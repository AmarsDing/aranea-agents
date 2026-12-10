package knowledge

import (
	"context"
	"sort"
	"strings"
)

// ── 知识库拓扑（2026-12-08 界面重设计）───────────────────────────────────────
//
// 给「图谱」视图的分层拓扑用的只读聚合：主题（目录簇）、文档、实体三层。
// 为什么不直接用 ListCollectionGraph：文档之间的连线 97% 是实体共现，全量画出来
// 是一团毛线。这里改成按簇取枢纽文档、按出现篇数取高频实体，实体共现不再展开成
// 文档连线，而是返回它的来源「文档提到实体」。
// 设计见 docs/aranea-agents/design/2026-12-08-知识库界面与图谱重设计方案.md §5、§6.2。

// TopologyCluster 是一个目录簇：rel_path 的前两段目录。
type TopologyCluster struct {
	// Key 形如 "项目/类型"；只有一级目录时取一级；根目录文件和非 vault 文档为空串。
	Key      string `json:"key"`
	DocCount int    `json:"doc_count"` // 范围内可见文档数
	Loaded   int    `json:"loaded"`    // 本次返回了多少篇
}

// TopologyDoc 是文档层的一个节点。In/Out 只数显式链接。
type TopologyDoc struct {
	DocID        string `json:"doc_id"`
	Name         string `json:"name"`
	RelPath      string `json:"rel_path"`
	DocType      string `json:"doc_type"`
	Status       string `json:"status"`
	ErrorMessage string `json:"error_message,omitempty"`
	Cluster      string `json:"cluster"`
	ChunkCount   int    `json:"chunk_count"`
	SizeBytes    int64  `json:"size_bytes"`
	UpdatedAt    string `json:"updated_at"`
	In           int    `json:"in"`
	Out          int    `json:"out"`
	Entities     int    `json:"entities"`
}

// TopologyEntity 是实体层的一个节点；DocCount 是范围内提到它的文档数。
type TopologyEntity struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	DocCount int    `json:"doc_count"`
}

// TopologyLink 是文档层内的一条连线（explicit / semantic）。
type TopologyLink struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Type   string `json:"type"`
}

// TopologyMention 是一条层间连线：文档提到实体。
type TopologyMention struct {
	DocID    string `json:"doc_id"`
	EntityID int64  `json:"entity_id"`
	Mentions int    `json:"mentions"`
}

// TopologyTotals 是全貌数字。Docs / Isolated / NoExplicit 按请求范围算，其余按整库算。
type TopologyTotals struct {
	Docs       int `json:"docs"`
	Entities   int `json:"entities"`
	Mentions   int `json:"mentions"`
	Explicit   int `json:"explicit"`
	CoOccur    int `json:"co_occur"`
	Semantic   int `json:"semantic"`
	Isolated   int `json:"isolated"`    // 没有任何连线的文档
	NoExplicit int `json:"no_explicit"` // 没有显式链接的文档
}

// CollectionTopology 是一次拓扑查询的结果。
type CollectionTopology struct {
	Clusters []TopologyCluster `json:"clusters"`
	Docs     []TopologyDoc     `json:"docs"`
	Entities []TopologyEntity  `json:"entities"`
	Links    []TopologyLink    `json:"links"`
	Mentions []TopologyMention `json:"mentions"`
	Totals   TopologyTotals    `json:"totals"`
	// ClusterDepth 这次按目录的前几段分的簇（全库是 2；范围每深一级加 1）。前端据此决定簇的标题怎么拆。
	ClusterDepth int `json:"cluster_depth"`
}

// TopologyOptions 控制取多少。零值走默认。
type TopologyOptions struct {
	PathPrefix     string   // 目录前缀；空 = 全库
	DocsPerCluster int      // 每簇取前几篇（按显式链接数）
	EntityLimit    int      // 取前几个实体（按出现篇数）；负数 = 不要实体层
	Expand         []string // 这些簇取全部文档
	Include        []string // 这些文档必须在结果里，连同它的显式邻居和实体
}

// DocStat 是文档表上的三个数字。
type DocStat struct {
	In       int `json:"in"`
	Out      int `json:"out"`
	Entities int `json:"entities"`
}

// DocEntityRef 是某篇文档提到的一个实体（读视图；写入用的是 DocEntity）。
type DocEntityRef struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Mentions int    `json:"mentions"`
}

// TopologyReader 是拓扑聚合的数据端口。按文档取数的方法都要遵守文档可见性
// （与 ListCollectionLinks 同规），不能让私有文档的实体漏出来。
// Stability:evolving
type TopologyReader interface {
	// CountCollectionLinksByType 整库各类连线条数（link_type → 条数）。
	CountCollectionLinksByType(ctx context.Context, collectionID string) (map[string]int, error)
	// ListLinkedDocIDs 至少有一条连线（任意类型、任一端）的文档。
	ListLinkedDocIDs(ctx context.Context, collectionID string) ([]string, error)
	// CountDocEntities 每篇文档提到多少个实体（doc_id → 个数）。
	CountDocEntities(ctx context.Context, collectionID string) (map[string]int, error)
	// CountCollectionEntities 整库实体数和提及条数。
	CountCollectionEntities(ctx context.Context, collectionID string) (entities, mentions int, err error)
	// ListTopEntities 在给定文档范围内按出现篇数取前 limit 个实体；docIDs 空 = 整库。
	ListTopEntities(ctx context.Context, collectionID string, docIDs []string, limit int) ([]TopologyEntity, error)
	// ListDocEntityMentions 给定文档和实体之间的提及。
	ListDocEntityMentions(ctx context.Context, collectionID string, docIDs []string, entityIDs []int64) ([]TopologyMention, error)
	// ListDocTopEntities 每篇文档按提及次数取前 perDoc 个实体。
	ListDocTopEntities(ctx context.Context, collectionID string, docIDs []string, perDoc int) (map[string][]DocEntityRef, error)
	// CountEntityDocs 给定实体各自被多少篇文档提到；docIDs 非空时只在这些文档里数。
	CountEntityDocs(ctx context.Context, collectionID string, entityIDs []int64, docIDs []string) (map[int64]int, error)
}

// SetTopologyRepo 接线拓扑数据端口（可选；未接线时拓扑只有主题和文档两层）。
func (u *Usecase) SetTopologyRepo(r TopologyReader) {
	u.topology = r
}

const (
	defaultTopologyDocsPerCluster = 12
	maxTopologyDocsPerCluster     = 200
	defaultTopologyEntities       = 60
	maxTopologyEntities           = 400
	maxTopologyExpandDocs         = 800 // 单簇展开上限
	maxTopologyIncludeNeighbors   = 40  // 每篇指定文档带出的邻居上限
	maxTopologyMentionsPerDoc     = 6   // 每篇文档最多画几条提及
	topologyErrorDocsPerCluster   = 5   // 每簇额外带上的失败文档
	maxDocEntitiesBatch           = 200 // ListDocEntities 一次最多查多少篇
)

// topologyDocName 文档的显示名：路径的最后一段。Source 在目录同步的库里就是整条相对路径，直接拿来当名字会把标签撑满。
func topologyDocName(relPath, source string) string {
	p := strings.Trim(strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/"), "/")
	if p == "" {
		p = strings.Trim(strings.ReplaceAll(strings.TrimSpace(source), "\\", "/"), "/")
	}
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	return p
}

// topologyClusterKey 取 rel_path 的前两段目录做簇键（全库视图的分簇深度）。
func topologyClusterKey(relPath string) string {
	return topologyClusterKeyAt(relPath, 2)
}

// topologyClusterKeyAt 取 rel_path 的前 depth 段目录做簇键（文件名不算目录）；
// 目录层数不够 depth 的文档，簇键就是它所在的目录。
func topologyClusterKeyAt(relPath string, depth int) string {
	p := strings.Trim(strings.TrimSpace(strings.ReplaceAll(relPath, "\\", "/")), "/")
	if p == "" || depth <= 0 {
		return ""
	}
	segs := strings.Split(p, "/")
	dirs := segs[:len(segs)-1]
	if len(dirs) > depth {
		dirs = dirs[:depth]
	}
	return strings.Join(dirs, "/")
}

// topologyClusterDepth 目录范围决定分簇深度：全库和一级目录按前两段分；
// 范围每往下一级，就按再下一级目录分——这样逐级下钻时每一层看到的都是「这个目录下的子目录」。
func topologyClusterDepth(prefix string) int {
	p := strings.Trim(strings.TrimSpace(prefix), "/")
	if p == "" {
		return 2
	}
	if n := strings.Count(p, "/") + 2; n > 2 {
		return n
	}
	return 2
}

// topologyDocLess 簇内排序：显式链接多的在前，其次实体多的，再按名字。
func topologyDocLess(a, b TopologyDoc) bool {
	da, db := a.In+a.Out, b.In+b.Out
	if da != db {
		return da > db
	}
	if a.Entities != b.Entities {
		return a.Entities > b.Entities
	}
	if a.RelPath != b.RelPath {
		return a.RelPath < b.RelPath
	}
	return a.DocID < b.DocID
}

// pickTopologyDocs 决定哪些文档进结果。all 是范围内全部可见文档（已填好 In/Out/Entities）。
// 返回的文档按簇键、再按簇内排序排列，保证同样的输入得到同样的顺序。
func pickTopologyDocs(all []TopologyDoc, links []TopologyLink, opt TopologyOptions) (picked []TopologyDoc, clusters []TopologyCluster) {
	perCluster := opt.DocsPerCluster
	if perCluster <= 0 {
		perCluster = defaultTopologyDocsPerCluster
	}
	if perCluster > maxTopologyDocsPerCluster {
		perCluster = maxTopologyDocsPerCluster
	}
	expand := make(map[string]bool, len(opt.Expand))
	for _, k := range opt.Expand {
		expand[strings.Trim(strings.TrimSpace(k), "/")] = true
	}
	byID := make(map[string]TopologyDoc, len(all))
	byCluster := map[string][]TopologyDoc{}
	for _, d := range all {
		byID[d.DocID] = d
		byCluster[d.Cluster] = append(byCluster[d.Cluster], d)
	}
	want := map[string]bool{}
	for key, list := range byCluster {
		sort.Slice(list, func(i, j int) bool { return topologyDocLess(list[i], list[j]) })
		n := perCluster
		if expand[key] {
			n = maxTopologyExpandDocs
		}
		// 名额分两段：约三分之二给链接多的（枢纽），其余给实体多的。
		// 只按链接数取的话，取出来的文档和实体层基本连不上——链接多的文档往往不是实体密集的那批。
		byLinks := n
		if len(list) > n {
			byLinks = (n*2 + 2) / 3
		}
		taken := 0
		for i := 0; i < len(list) && i < byLinks; i++ {
			want[list[i].DocID] = true
			taken++
		}
		if taken < n && len(list) > taken {
			rest := make([]TopologyDoc, 0, len(list)-taken)
			for _, d := range list[taken:] {
				if d.Entities > 0 {
					rest = append(rest, d)
				}
			}
			sort.SliceStable(rest, func(i, j int) bool { return rest[i].Entities > rest[j].Entities })
			for _, d := range rest {
				if taken >= n {
					break
				}
				want[d.DocID] = true
				taken++
			}
			// 实体密集的不够填满，剩下的名额还是按链接顺序补。
			for _, d := range list {
				if taken >= n {
					break
				}
				if !want[d.DocID] {
					want[d.DocID] = true
					taken++
				}
			}
		}
		// 失败的文档排不进名额也带上几篇，不然「健康」着色看不到它们。
		errs := 0
		for _, d := range list {
			if d.Status == "error" && !want[d.DocID] && errs < topologyErrorDocsPerCluster {
				want[d.DocID] = true
				errs++
			}
		}
	}
	// 指定文档：自己必须在，再带上显式邻居。
	include := map[string]bool{}
	for _, id := range opt.Include {
		if id = strings.TrimSpace(id); id != "" {
			if _, ok := byID[id]; ok {
				include[id] = true
				want[id] = true
			}
		}
	}
	if len(include) > 0 {
		added := map[string]int{}
		for _, l := range links {
			if l.Type != LinkTypeExplicit {
				continue
			}
			for _, pair := range [2][2]string{{l.Source, l.Target}, {l.Target, l.Source}} {
				self, other := pair[0], pair[1]
				if !include[self] || want[other] || added[self] >= maxTopologyIncludeNeighbors {
					continue
				}
				if _, ok := byID[other]; ok {
					want[other] = true
					added[self]++
				}
			}
		}
	}
	keys := make([]string, 0, len(byCluster))
	for k := range byCluster {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		list := byCluster[key]
		loaded := 0
		for _, d := range list {
			if want[d.DocID] {
				picked = append(picked, d)
				loaded++
			}
		}
		clusters = append(clusters, TopologyCluster{Key: key, DocCount: len(list), Loaded: loaded})
	}
	return picked, clusters
}

// capMentionsPerDoc 每篇文档只留提及次数最多的几条，免得层间连线糊成一片。
func capMentionsPerDoc(ms []TopologyMention, perDoc int) []TopologyMention {
	sort.SliceStable(ms, func(i, j int) bool {
		if ms[i].DocID != ms[j].DocID {
			return ms[i].DocID < ms[j].DocID
		}
		if ms[i].Mentions != ms[j].Mentions {
			return ms[i].Mentions > ms[j].Mentions
		}
		return ms[i].EntityID < ms[j].EntityID
	})
	out := ms[:0]
	cur, n := "", 0
	for _, m := range ms {
		if m.DocID != cur {
			cur, n = m.DocID, 0
		}
		if n < perDoc {
			out = append(out, m)
			n++
		}
	}
	return out
}

// GetCollectionTopology 返回一个库的分层拓扑。数据端口没接线时降级：
// 少了哪一层就返回空的那一层，不报错（与图谱「仅节点无边」的降级同规）。
func (u *Usecase) GetCollectionTopology(ctx context.Context, collectionID string, opt TopologyOptions) (*CollectionTopology, error) {
	if err := u.requireRepo(); err != nil {
		return nil, err
	}
	collectionID = strings.TrimSpace(collectionID)
	if collectionID == "" {
		return nil, ErrCollectionIDRequired
	}
	docs, _, err := u.ListDocuments(ctx, collectionID, maxGraphDocs, 0)
	if err != nil {
		return nil, err
	}
	prefix := normalizeGraphPrefix(opt.PathPrefix)
	depth := topologyClusterDepth(prefix)

	var entCount map[string]int
	linkedSet := map[string]bool{}
	out := &CollectionTopology{Clusters: []TopologyCluster{}, Docs: []TopologyDoc{}, Entities: []TopologyEntity{}, Links: []TopologyLink{}, Mentions: []TopologyMention{}, ClusterDepth: depth}
	if u.topology != nil {
		if entCount, err = u.topology.CountDocEntities(ctx, collectionID); err != nil {
			return nil, err
		}
		linked, err := u.topology.ListLinkedDocIDs(ctx, collectionID)
		if err != nil {
			return nil, err
		}
		for _, id := range linked {
			linkedSet[id] = true
		}
		byType, err := u.topology.CountCollectionLinksByType(ctx, collectionID)
		if err != nil {
			return nil, err
		}
		out.Totals.Explicit, out.Totals.CoOccur, out.Totals.Semantic = byType[LinkTypeExplicit], byType[LinkTypeEntity], byType[LinkTypeSemantic]
		if out.Totals.Entities, out.Totals.Mentions, err = u.topology.CountCollectionEntities(ctx, collectionID); err != nil {
			return nil, err
		}
	}

	all := make([]TopologyDoc, 0, len(docs))
	idx := make(map[string]int, len(docs))
	for _, d := range docs {
		if prefix != "" && !strings.HasPrefix(d.RelPath, prefix) {
			continue
		}
		idx[d.ID] = len(all)
		all = append(all, TopologyDoc{
			DocID: d.ID, Name: topologyDocName(d.RelPath, d.Source), RelPath: d.RelPath, DocType: d.DocType, Status: d.Status, ErrorMessage: d.ErrorMessage,
			Cluster: topologyClusterKeyAt(d.RelPath, depth), ChunkCount: d.ChunkCount, SizeBytes: d.SizeBytes, UpdatedAt: d.UpdatedAt,
			Entities: entCount[d.ID],
		})
	}
	out.Totals.Docs = len(all)

	var links []TopologyLink
	if u.graphLinks != nil {
		raw, err := u.graphLinks.ListCollectionLinks(ctx, collectionID, []string{LinkTypeExplicit, LinkTypeSemantic})
		if err != nil {
			return nil, err
		}
		for _, l := range raw {
			si, okS := idx[l.DocID]
			ti, okT := idx[l.TargetDocID]
			if !okS || !okT || l.DocID == l.TargetDocID {
				continue // 端点出范围、指向已删文档、或自己链自己
			}
			links = append(links, TopologyLink{Source: l.DocID, Target: l.TargetDocID, Type: l.LinkType})
			if l.LinkType == LinkTypeExplicit {
				all[si].Out++
				all[ti].In++
			}
		}
	}
	for _, d := range all {
		if d.In+d.Out == 0 {
			out.Totals.NoExplicit++
			if u.topology != nil && !linkedSet[d.DocID] {
				out.Totals.Isolated++
			}
		}
	}

	picked, clusters := pickTopologyDocs(all, links, opt)
	out.Docs, out.Clusters = picked, clusters
	if out.Docs == nil {
		out.Docs = []TopologyDoc{}
	}
	pickedSet := make(map[string]bool, len(picked))
	pickedIDs := make([]string, 0, len(picked))
	for _, d := range picked {
		pickedSet[d.DocID] = true
		pickedIDs = append(pickedIDs, d.DocID)
	}
	for _, l := range links {
		if pickedSet[l.Source] && pickedSet[l.Target] {
			out.Links = append(out.Links, l)
		}
	}

	if u.topology == nil || opt.EntityLimit < 0 || len(all) == 0 {
		return out, nil
	}
	limit := opt.EntityLimit
	if limit == 0 {
		limit = defaultTopologyEntities
	}
	if limit > maxTopologyEntities {
		limit = maxTopologyEntities
	}
	// 高频实体按「范围内全部可见文档」算，不是只按取出来的那几篇算——
	// 否则换一个每簇篇数，实体层就跟着变。
	var scopeIDs []string
	if prefix != "" {
		scopeIDs = make([]string, 0, len(all))
		for _, d := range all {
			scopeIDs = append(scopeIDs, d.DocID)
		}
	}
	global, err := u.topology.ListTopEntities(ctx, collectionID, scopeIDs, limit)
	if err != nil {
		return nil, err
	}
	// 实体层一半取范围内出现篇数最多的（全局热点），一半取「已取出的文档」里出现最多的。
	// 只取全局热点的话，它们提到的文档大多不在图上，实体层和文档层之间没有连线。
	ents := make([]TopologyEntity, 0, limit)
	seen := make(map[int64]bool, limit)
	add := func(e TopologyEntity) {
		if !seen[e.ID] && len(ents) < limit {
			seen[e.ID] = true
			ents = append(ents, e)
		}
	}
	half := (limit + 1) / 2
	for i := 0; i < len(global) && i < half; i++ {
		add(global[i])
	}
	if len(pickedIDs) > 0 && len(global) > half {
		local, err := u.topology.ListTopEntities(ctx, collectionID, pickedIDs, limit)
		if err != nil {
			return nil, err
		}
		var fix []int64
		at := map[int64]int{}
		for _, e := range local {
			if !seen[e.ID] && len(ents) < limit {
				at[e.ID] = len(ents)
				fix = append(fix, e.ID)
				add(e)
			}
		}
		// local 里的篇数是「已取出的文档里有几篇」，换回范围内的篇数，和全局那一半同口径。
		if len(fix) > 0 {
			counts, err := u.topology.CountEntityDocs(ctx, collectionID, fix, scopeIDs)
			if err != nil {
				return nil, err
			}
			for id, i := range at {
				if n, ok := counts[id]; ok {
					ents[i].DocCount = n
				}
			}
		}
	}
	for _, e := range global {
		add(e)
	}
	// 指定文档的实体排不进高频也要带上，不然选中它时下面是空的。
	var includeIDs []string
	for _, id := range opt.Include {
		if id = strings.TrimSpace(id); pickedSet[id] {
			includeIDs = append(includeIDs, id)
		}
	}
	if len(includeIDs) > 0 {
		extra, err := u.topology.ListDocTopEntities(ctx, collectionID, includeIDs, maxTopologyMentionsPerDoc)
		if err != nil {
			return nil, err
		}
		for _, id := range includeIDs {
			for _, e := range extra[id] {
				if !seen[e.ID] {
					seen[e.ID] = true
					ents = append(ents, TopologyEntity{ID: e.ID, Name: e.Name, Type: e.Type, DocCount: 0})
				}
			}
		}
	}
	out.Entities = ents
	if len(ents) == 0 || len(pickedIDs) == 0 {
		return out, nil
	}
	entIDs := make([]int64, 0, len(ents))
	for _, e := range ents {
		entIDs = append(entIDs, e.ID)
	}
	ms, err := u.topology.ListDocEntityMentions(ctx, collectionID, pickedIDs, entIDs)
	if err != nil {
		return nil, err
	}
	out.Mentions = capMentionsPerDoc(ms, maxTopologyMentionsPerDoc)
	if out.Mentions == nil {
		out.Mentions = []TopologyMention{}
	}
	return out, nil
}

// ListDocumentStats 返回库内每篇文档的入链、出链、实体数（文档表用）。
// 只有至少一项非零的文档才出现在结果里。
func (u *Usecase) ListDocumentStats(ctx context.Context, collectionID string) (map[string]DocStat, error) {
	if err := u.requireRepo(); err != nil {
		return nil, err
	}
	collectionID = strings.TrimSpace(collectionID)
	if collectionID == "" {
		return nil, ErrCollectionIDRequired
	}
	out := map[string]DocStat{}
	if u.graphLinks != nil {
		raw, err := u.graphLinks.ListCollectionLinks(ctx, collectionID, []string{LinkTypeExplicit})
		if err != nil {
			return nil, err
		}
		for _, l := range raw {
			if l.DocID == l.TargetDocID {
				continue
			}
			s := out[l.DocID]
			s.Out++
			out[l.DocID] = s
			t := out[l.TargetDocID]
			t.In++
			out[l.TargetDocID] = t
		}
	}
	if u.topology != nil {
		ec, err := u.topology.CountDocEntities(ctx, collectionID)
		if err != nil {
			return nil, err
		}
		for id, n := range ec {
			s := out[id]
			s.Entities = n
			out[id] = s
		}
	}
	return out, nil
}

// ListDocEntities 返回给定文档各自提到的实体（按提及次数取前 perDoc 个）。
// 检索测试用它算「命中的几篇共同提到了什么」。
func (u *Usecase) ListDocEntities(ctx context.Context, collectionID string, docIDs []string, perDoc int) (map[string][]DocEntityRef, error) {
	if err := u.requireRepo(); err != nil {
		return nil, err
	}
	collectionID = strings.TrimSpace(collectionID)
	if collectionID == "" {
		return nil, ErrCollectionIDRequired
	}
	if u.topology == nil {
		return map[string][]DocEntityRef{}, nil
	}
	ids := make([]string, 0, len(docIDs))
	seen := map[string]bool{}
	for _, id := range docIDs {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
		if len(ids) >= maxDocEntitiesBatch {
			break
		}
	}
	if len(ids) == 0 {
		return map[string][]DocEntityRef{}, nil
	}
	if perDoc <= 0 {
		perDoc = 8
	}
	if perDoc > 50 {
		perDoc = 50
	}
	return u.topology.ListDocTopEntities(ctx, collectionID, ids, perDoc)
}
