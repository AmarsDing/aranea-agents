package knowledge

// 分层拓扑聚合（2026-12-08 界面重设计）：簇键、选取规则、降级、指定文档。

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubTopologyReader struct {
	byType     map[string]int
	linked     []string
	entCount   map[string]int
	entities   int
	mentions   int
	top        []TopologyEntity
	topLocal   []TopologyEntity // 第二次调用（在已取出的文档里数）返回它
	entDocs    map[int64]int
	docTop     map[string][]DocEntityRef
	docMention []TopologyMention

	gotTopDocIDs   []string
	gotTopLimit    int
	topCalls       int
	gotLocalDocIDs []string
	gotCountIDs    []int64
	gotMentionDocs []string
	gotMentionEnts []int64
	gotDocTopIDs   []string
	gotDocTopPer   int
}

func (s *stubTopologyReader) CountCollectionLinksByType(context.Context, string) (map[string]int, error) {
	return s.byType, nil
}
func (s *stubTopologyReader) ListLinkedDocIDs(context.Context, string) ([]string, error) {
	return s.linked, nil
}
func (s *stubTopologyReader) CountDocEntities(context.Context, string) (map[string]int, error) {
	return s.entCount, nil
}
func (s *stubTopologyReader) CountCollectionEntities(context.Context, string) (int, int, error) {
	return s.entities, s.mentions, nil
}
func (s *stubTopologyReader) ListTopEntities(_ context.Context, _ string, docIDs []string, limit int) ([]TopologyEntity, error) {
	s.topCalls++
	if s.topCalls == 1 {
		s.gotTopDocIDs, s.gotTopLimit = docIDs, limit
		return s.top, nil
	}
	s.gotLocalDocIDs = docIDs
	return s.topLocal, nil
}
func (s *stubTopologyReader) CountEntityDocs(_ context.Context, _ string, entityIDs []int64, _ []string) (map[int64]int, error) {
	s.gotCountIDs = entityIDs
	return s.entDocs, nil
}
func (s *stubTopologyReader) ListDocEntityMentions(_ context.Context, _ string, docIDs []string, entityIDs []int64) ([]TopologyMention, error) {
	s.gotMentionDocs, s.gotMentionEnts = docIDs, entityIDs
	return s.docMention, nil
}
func (s *stubTopologyReader) ListDocTopEntities(_ context.Context, _ string, docIDs []string, perDoc int) (map[string][]DocEntityRef, error) {
	s.gotDocTopIDs, s.gotDocTopPer = docIDs, perDoc
	return s.docTop, nil
}

func TestTopologyClusterKey(t *testing.T) {
	cases := map[string]string{
		"":                                "",
		"readme.md":                       "",
		"notes/a.md":                      "notes",
		"aranea-agents/design/x.md":       "aranea-agents/design",
		"aranea-agents/design/sub/x.md":   "aranea-agents/design",
		"/aranea-agents/design/x.md":      "aranea-agents/design",
		`aranea-agents\design\x.md`:       "aranea-agents/design",
		"  NovaTrader/research/a/b/c.md ": "NovaTrader/research",
	}
	for in, want := range cases {
		assert.Equal(t, want, topologyClusterKey(in), "rel_path=%q", in)
	}
}

func topoDocs() []Document {
	return []Document{
		{ID: "a1", Source: "a1.md", RelPath: "proj/design/a1.md", DocType: "design", Status: "indexed", ChunkCount: 3},
		{ID: "a2", Source: "a2.md", RelPath: "proj/design/a2.md", DocType: "design", Status: "indexed"},
		{ID: "a3", Source: "a3.md", RelPath: "proj/design/a3.md", DocType: "design", Status: "indexed"},
		{ID: "a4", Source: "a4.html", RelPath: "proj/design/a4.html", DocType: "design", Status: "error", ErrorMessage: "too big"},
		{ID: "b1", Source: "b1.md", RelPath: "proj/plan/b1.md", DocType: "plan", Status: "indexed"},
		{ID: "r1", Source: "readme.md", RelPath: "readme.md", Status: "indexed"},
	}
}

func topoLinks() []Link {
	return []Link{
		{DocID: "a2", TargetDocID: "a1", LinkType: LinkTypeExplicit},
		{DocID: "a3", TargetDocID: "a1", LinkType: LinkTypeExplicit},
		{DocID: "b1", TargetDocID: "a1", LinkType: LinkTypeExplicit},
		{DocID: "a1", TargetDocID: "b1", LinkType: LinkTypeExplicit},
		{DocID: "a2", TargetDocID: "a3", LinkType: LinkTypeSemantic},
		{DocID: "a1", TargetDocID: "a1", LinkType: LinkTypeExplicit},   // 自己链自己：不算
		{DocID: "a1", TargetDocID: "gone", LinkType: LinkTypeExplicit}, // 指向已删文档：不算
	}
}

func TestGetCollectionTopology_Basic(t *testing.T) {
	u := graphUsecase(topoDocs())
	lr := &stubCollectionLinkReader{links: topoLinks()}
	u.SetGraphRepo(lr)
	tr := &stubTopologyReader{
		byType:   map[string]int{LinkTypeExplicit: 4, LinkTypeEntity: 90, LinkTypeSemantic: 1},
		linked:   []string{"a1", "a2", "a3", "b1"},
		entCount: map[string]int{"a1": 5, "a2": 2},
		entities: 40, mentions: 70,
		top:        []TopologyEntity{{ID: 1, Name: "NATS", Type: "tech", DocCount: 3}, {ID: 2, Name: "Go", Type: "tech", DocCount: 2}},
		docMention: []TopologyMention{{DocID: "a1", EntityID: 1, Mentions: 4}, {DocID: "a2", EntityID: 2, Mentions: 1}},
	}
	u.SetTopologyRepo(tr)

	topo, err := u.GetCollectionTopology(context.Background(), "col-1", TopologyOptions{})
	require.NoError(t, err)
	assert.Equal(t, []string{LinkTypeExplicit, LinkTypeSemantic}, lr.gotTypes, "实体共现不展开成文档连线")

	// 簇：按键排序，篇数和已取篇数都对。
	require.Len(t, topo.Clusters, 3)
	assert.Equal(t, TopologyCluster{Key: "", DocCount: 1, Loaded: 1}, topo.Clusters[0])
	assert.Equal(t, TopologyCluster{Key: "proj/design", DocCount: 4, Loaded: 4}, topo.Clusters[1])
	assert.Equal(t, TopologyCluster{Key: "proj/plan", DocCount: 1, Loaded: 1}, topo.Clusters[2])

	byID := map[string]TopologyDoc{}
	for _, d := range topo.Docs {
		byID[d.DocID] = d
	}
	require.Len(t, byID, 6)
	assert.Equal(t, 3, byID["a1"].In)
	assert.Equal(t, 1, byID["a1"].Out, "自链和悬空链不计")
	assert.Equal(t, 5, byID["a1"].Entities)
	assert.Equal(t, "proj/design", byID["a1"].Cluster)
	assert.Equal(t, 0, byID["a2"].In, "语义近邻不计入入链")
	assert.Equal(t, "too big", byID["a4"].ErrorMessage)

	// 簇内顺序：链接多的在前。
	var design []string
	for _, d := range topo.Docs {
		if d.Cluster == "proj/design" {
			design = append(design, d.DocID)
		}
	}
	assert.Equal(t, "a1", design[0])

	assert.Len(t, topo.Links, 5, "4 条显式 + 1 条语义，自链和悬空链剔除")
	assert.Equal(t, TopologyTotals{Docs: 6, Entities: 40, Mentions: 70, Explicit: 4, CoOccur: 90, Semantic: 1, Isolated: 2, NoExplicit: 2}, topo.Totals)

	assert.Len(t, topo.Entities, 2)
	assert.Nil(t, tr.gotTopDocIDs, "不限目录时按整库数实体")
	assert.Equal(t, defaultTopologyEntities, tr.gotTopLimit)
	assert.Len(t, tr.gotMentionDocs, 6)
	assert.Equal(t, []int64{1, 2}, tr.gotMentionEnts)
	assert.Len(t, topo.Mentions, 2)
}

func TestGetCollectionTopology_PerClusterAndExpand(t *testing.T) {
	var docs []Document
	var links []Link
	for i := 0; i < 30; i++ {
		id := fmt.Sprintf("d%02d", i)
		docs = append(docs, Document{ID: id, Source: id + ".md", RelPath: "p/design/" + id + ".md", Status: "indexed"})
		if i > 0 && i <= 5 { // d01..d05 各链向 d00
			links = append(links, Link{DocID: id, TargetDocID: "d00", LinkType: LinkTypeExplicit})
		}
	}
	docs = append(docs, Document{ID: "bad", Source: "bad.html", RelPath: "p/design/zz-bad.html", Status: "error"})
	u := graphUsecase(docs)
	u.SetGraphRepo(&stubCollectionLinkReader{links: links})
	u.SetTopologyRepo(&stubTopologyReader{})

	topo, err := u.GetCollectionTopology(context.Background(), "c", TopologyOptions{DocsPerCluster: 4})
	require.NoError(t, err)
	ids := map[string]bool{}
	for _, d := range topo.Docs {
		ids[d.DocID] = true
	}
	assert.True(t, ids["d00"], "被引用最多的一定在")
	assert.True(t, ids["bad"], "失败的文档排不进前几名也带上")
	assert.Len(t, topo.Docs, 5, "前 4 篇 + 1 篇失败")
	require.Len(t, topo.Clusters, 1)
	assert.Equal(t, 31, topo.Clusters[0].DocCount)
	assert.Equal(t, 5, topo.Clusters[0].Loaded)

	topo, err = u.GetCollectionTopology(context.Background(), "c", TopologyOptions{DocsPerCluster: 4, Expand: []string{"p/design"}})
	require.NoError(t, err)
	assert.Len(t, topo.Docs, 31, "展开的簇取全部")
}

func TestGetCollectionTopology_IncludeBringsNeighborsAndEntities(t *testing.T) {
	var docs []Document
	for i := 0; i < 20; i++ {
		id := fmt.Sprintf("d%02d", i)
		docs = append(docs, Document{ID: id, Source: id + ".md", RelPath: "p/design/" + id + ".md", Status: "indexed"})
	}
	// d19 没人引用、排在最后；它链向 d18。
	links := []Link{{DocID: "d19", TargetDocID: "d18", LinkType: LinkTypeExplicit}}
	for i := 1; i <= 6; i++ {
		links = append(links, Link{DocID: fmt.Sprintf("d%02d", i), TargetDocID: "d00", LinkType: LinkTypeExplicit})
	}
	u := graphUsecase(docs)
	u.SetGraphRepo(&stubCollectionLinkReader{links: links})
	tr := &stubTopologyReader{
		top:    []TopologyEntity{{ID: 1, Name: "常见", DocCount: 9}},
		docTop: map[string][]DocEntityRef{"d17": {{ID: 7, Name: "冷门", Type: "concept", Mentions: 3}, {ID: 1, Name: "常见", Mentions: 1}}},
	}
	u.SetTopologyRepo(tr)

	topo, err := u.GetCollectionTopology(context.Background(), "c", TopologyOptions{DocsPerCluster: 3, Include: []string{"d19", "d17", "not-exist"}})
	require.NoError(t, err)
	ids := map[string]bool{}
	for _, d := range topo.Docs {
		ids[d.DocID] = true
	}
	assert.True(t, ids["d19"], "指定的文档必须在")
	assert.True(t, ids["d18"], "它的显式邻居也带上")
	assert.True(t, ids["d17"])
	assert.False(t, ids["not-exist"])
	assert.ElementsMatch(t, []string{"d19", "d17"}, tr.gotDocTopIDs)

	names := map[string]int{}
	for _, e := range topo.Entities {
		names[e.Name]++
	}
	assert.Equal(t, 1, names["冷门"], "指定文档的实体排不进高频也带上")
	assert.Equal(t, 1, names["常见"], "已在高频里的不重复")
}

func TestGetCollectionTopology_PathPrefixScope(t *testing.T) {
	u := graphUsecase(topoDocs())
	u.SetGraphRepo(&stubCollectionLinkReader{links: topoLinks()})
	tr := &stubTopologyReader{linked: []string{"a1", "a2", "a3", "b1"}}
	u.SetTopologyRepo(tr)

	topo, err := u.GetCollectionTopology(context.Background(), "c", TopologyOptions{PathPrefix: "proj/design"})
	require.NoError(t, err)
	assert.Equal(t, 4, topo.Totals.Docs)
	require.Len(t, topo.Clusters, 1)
	assert.Equal(t, "proj/design", topo.Clusters[0].Key)
	assert.ElementsMatch(t, []string{"a1", "a2", "a3", "a4"}, tr.gotTopDocIDs, "限定目录时只在范围内的文档里数实体")
	for _, l := range topo.Links {
		assert.NotEqual(t, "b1", l.Source)
		assert.NotEqual(t, "b1", l.Target, "端点出范围的连线剔除")
	}
}

func TestGetCollectionTopology_DegradesWithoutPorts(t *testing.T) {
	u := graphUsecase(topoDocs())
	topo, err := u.GetCollectionTopology(context.Background(), "c", TopologyOptions{})
	require.NoError(t, err)
	assert.Len(t, topo.Docs, 6)
	assert.Empty(t, topo.Links)
	assert.Empty(t, topo.Entities)
	assert.NotNil(t, topo.Entities, "空层序列化成 []，前端不用判空")
	assert.Equal(t, 0, topo.Totals.Isolated, "没接线就不知道谁孤立，不乱报")

	_, err = u.GetCollectionTopology(context.Background(), "  ", TopologyOptions{})
	assert.ErrorIs(t, err, ErrCollectionIDRequired)
}

func TestGetCollectionTopology_NoEntityLayerWhenNegativeLimit(t *testing.T) {
	u := graphUsecase(topoDocs())
	tr := &stubTopologyReader{top: []TopologyEntity{{ID: 1, Name: "x"}}}
	u.SetTopologyRepo(tr)
	topo, err := u.GetCollectionTopology(context.Background(), "c", TopologyOptions{EntityLimit: -1})
	require.NoError(t, err)
	assert.Empty(t, topo.Entities)
	assert.Equal(t, 0, tr.gotTopLimit, "不要实体层时不查")
}

func TestGetCollectionTopology_ReservesSlotsForEntityRichDocs(t *testing.T) {
	var docs []Document
	var links []Link
	ent := map[string]int{}
	for i := 0; i < 12; i++ {
		id := fmt.Sprintf("d%02d", i)
		docs = append(docs, Document{ID: id, Source: id + ".md", RelPath: "p/design/" + id + ".md", Status: "indexed"})
		if i >= 1 && i <= 6 { // d01..d06 各链向 d00：这 7 篇有链接
			links = append(links, Link{DocID: id, TargetDocID: "d00", LinkType: LinkTypeExplicit})
		}
	}
	ent["d10"], ent["d11"], ent["d09"] = 30, 20, 1 // 没有链接但实体多
	u := graphUsecase(docs)
	u.SetGraphRepo(&stubCollectionLinkReader{links: links})
	u.SetTopologyRepo(&stubTopologyReader{entCount: ent})

	topo, err := u.GetCollectionTopology(context.Background(), "c", TopologyOptions{DocsPerCluster: 6})
	require.NoError(t, err)
	ids := map[string]bool{}
	for _, d := range topo.Docs {
		ids[d.DocID] = true
	}
	assert.Len(t, topo.Docs, 6)
	assert.True(t, ids["d00"], "枢纽在")
	assert.True(t, ids["d10"] && ids["d11"], "名额的三分之一留给实体密集的文档，不然实体层和文档层连不上")
	assert.False(t, ids["d09"], "只有 1 个实体的排在后面，名额用完就不取了")
}

func TestGetCollectionTopology_EntitiesMixGlobalAndLocal(t *testing.T) {
	u := graphUsecase(topoDocs())
	u.SetGraphRepo(&stubCollectionLinkReader{links: topoLinks()})
	tr := &stubTopologyReader{
		top:      []TopologyEntity{{ID: 1, Name: "g1", DocCount: 90}, {ID: 2, Name: "g2", DocCount: 80}, {ID: 3, Name: "g3", DocCount: 70}, {ID: 4, Name: "g4", DocCount: 60}},
		topLocal: []TopologyEntity{{ID: 11, Name: "l1", DocCount: 3}, {ID: 1, Name: "g1", DocCount: 2}, {ID: 12, Name: "l2", DocCount: 2}},
		entDocs:  map[int64]int{11: 14, 12: 9},
	}
	u.SetTopologyRepo(tr)

	topo, err := u.GetCollectionTopology(context.Background(), "c", TopologyOptions{EntityLimit: 4})
	require.NoError(t, err)
	var names []string
	byName := map[string]int{}
	for _, e := range topo.Entities {
		names = append(names, e.Name)
		byName[e.Name] = e.DocCount
	}
	assert.Equal(t, []string{"g1", "g2", "l1", "l2"}, names, "一半全局热点，一半已取出文档里最常见的，不重复")
	assert.Len(t, tr.gotLocalDocIDs, 6, "第二次是在已取出的文档里数")
	assert.ElementsMatch(t, []int64{11, 12}, tr.gotCountIDs)
	assert.Equal(t, 14, byName["l1"], "篇数换回范围内的口径，和全局那一半一致")
	assert.Equal(t, 9, byName["l2"])
	assert.Equal(t, 90, byName["g1"])
}

func TestCapMentionsPerDoc(t *testing.T) {
	in := []TopologyMention{
		{DocID: "b", EntityID: 1, Mentions: 1},
		{DocID: "a", EntityID: 3, Mentions: 2},
		{DocID: "a", EntityID: 1, Mentions: 9},
		{DocID: "a", EntityID: 2, Mentions: 9},
		{DocID: "a", EntityID: 4, Mentions: 1},
	}
	out := capMentionsPerDoc(in, 2)
	assert.Equal(t, []TopologyMention{
		{DocID: "a", EntityID: 1, Mentions: 9},
		{DocID: "a", EntityID: 2, Mentions: 9},
		{DocID: "b", EntityID: 1, Mentions: 1},
	}, out)
}

func TestListDocumentStats(t *testing.T) {
	u := graphUsecase(topoDocs())
	lr := &stubCollectionLinkReader{links: []Link{
		{DocID: "a2", TargetDocID: "a1", LinkType: LinkTypeExplicit},
		{DocID: "a1", TargetDocID: "b1", LinkType: LinkTypeExplicit},
		{DocID: "a1", TargetDocID: "a1", LinkType: LinkTypeExplicit},
	}}
	u.SetGraphRepo(lr)
	u.SetTopologyRepo(&stubTopologyReader{entCount: map[string]int{"a1": 5, "r1": 1}})

	stats, err := u.ListDocumentStats(context.Background(), "c")
	require.NoError(t, err)
	assert.Equal(t, []string{LinkTypeExplicit}, lr.gotTypes)
	assert.Equal(t, DocStat{In: 1, Out: 1, Entities: 5}, stats["a1"])
	assert.Equal(t, DocStat{Out: 1}, stats["a2"])
	assert.Equal(t, DocStat{In: 1}, stats["b1"])
	assert.Equal(t, DocStat{Entities: 1}, stats["r1"])
	_, has := stats["a3"]
	assert.False(t, has, "三项都是 0 的不返回")
}

func TestListDocEntities_NormalizesInput(t *testing.T) {
	u := graphUsecase(topoDocs())
	out, err := u.ListDocEntities(context.Background(), "c", []string{"a1"}, 0)
	require.NoError(t, err)
	assert.Empty(t, out, "没接线时返回空，不报错")

	tr := &stubTopologyReader{docTop: map[string][]DocEntityRef{"a1": {{ID: 1, Name: "x"}}}}
	u.SetTopologyRepo(tr)
	out, err = u.ListDocEntities(context.Background(), "c", []string{" a1 ", "a1", "", "a2"}, 999)
	require.NoError(t, err)
	assert.Equal(t, []string{"a1", "a2"}, tr.gotDocTopIDs, "去空白、去重")
	assert.Equal(t, 50, tr.gotDocTopPer, "每篇上限 50")
	assert.Len(t, out["a1"], 1)
}

func TestTopologyDocName(t *testing.T) {
	assert.Equal(t, "37-knowledge.design.md", topologyDocName("aranea-agents/design/37-knowledge.design.md", "whatever"))
	assert.Equal(t, "a.md", topologyDocName("", `x\y\a.md`), "没有相对路径时退回 source，同样只取最后一段")
	assert.Equal(t, "note.md", topologyDocName("note.md", ""))
	assert.Equal(t, "", topologyDocName("", ""))
}

func TestTopologyClusterKeyAt(t *testing.T) {
	assert.Equal(t, "a/b", topologyClusterKeyAt("a/b/c/d.md", 2))
	assert.Equal(t, "a/b/c", topologyClusterKeyAt("a/b/c/d.md", 3))
	assert.Equal(t, "a/b/c", topologyClusterKeyAt("a/b/c/d.md", 9), "目录层数不够时用所在目录")
	assert.Equal(t, "a", topologyClusterKeyAt("a/x.md", 3))
	assert.Equal(t, "", topologyClusterKeyAt("x.md", 2))
	assert.Equal(t, topologyClusterKey("a/b/c/d.md"), topologyClusterKeyAt("a/b/c/d.md", 2))

	assert.Equal(t, 2, topologyClusterDepth(""))
	assert.Equal(t, 2, topologyClusterDepth("a/"))
	assert.Equal(t, 3, topologyClusterDepth("a/b/"))
	assert.Equal(t, 4, topologyClusterDepth("a/b/c"))
}

func TestGetCollectionTopology_DrillDownClustersByNextLevel(t *testing.T) {
	docs := []Document{
		{ID: "d1", Source: "1.md", RelPath: "p/design/ui/1.md", Status: "indexed"},
		{ID: "d2", Source: "2.md", RelPath: "p/design/ui/deep/2.md", Status: "indexed"},
		{ID: "d3", Source: "3.md", RelPath: "p/design/api/3.md", Status: "indexed"},
		{ID: "d4", Source: "4.md", RelPath: "p/design/4.md", Status: "indexed"},
		{ID: "d5", Source: "5.md", RelPath: "p/plan/5.md", Status: "indexed"},
	}
	u := graphUsecase(docs)
	u.SetGraphRepo(&stubCollectionLinkReader{})
	u.SetTopologyRepo(&stubTopologyReader{})

	all, err := u.GetCollectionTopology(context.Background(), "c", TopologyOptions{})
	require.NoError(t, err)
	assert.Equal(t, 2, all.ClusterDepth)
	assert.Len(t, all.Clusters, 2, "全库按前两段分：p/design、p/plan")

	sub, err := u.GetCollectionTopology(context.Background(), "c", TopologyOptions{PathPrefix: "p/design"})
	require.NoError(t, err)
	assert.Equal(t, 3, sub.ClusterDepth)
	got := map[string]int{}
	for _, c := range sub.Clusters {
		got[c.Key] = c.DocCount
	}
	assert.Equal(t, map[string]int{"p/design/ui": 2, "p/design/api": 1, "p/design": 1}, got,
		"下钻后按下一级目录分；直接放在本目录的文档归到以本目录为键的簇")
}
