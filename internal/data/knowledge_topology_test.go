package data

import (
	"context"
	"sort"
	"testing"

	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/auth"
)

// 分层拓扑聚合的真实 PG 行为（2026-12-08）：计数口径、范围过滤、可见性。
//
// 造数（库 c1；另有 c2 一行验证不串库）：
//
//	文档  d1 d2 d4 d5 库内可见；d3 私有（属主 7）
//	实体  e1 NATS(tech)  e2 Go(tech)  e3 Secret(concept)  e4 只在 c2
//	提及  d1-e1×3 d1-e2×1 d2-e1×1 d3-e3×5 d3-e1×2 d4-e2×2
//	连线  d1→d2 explicit, d2→d1 explicit, d1→d4 entity, d2→d4 semantic, d3→d1 explicit（一端私有）
func seedTopology(t *testing.T, repo *knowledgeRepo) {
	t.Helper()
	ctx := context.Background()
	stmts := []string{
		`INSERT INTO knowledge_collections (id, name, embedding_model) VALUES ('c1','c1','m'), ('c2','c2','m')`,
		`INSERT INTO knowledge_documents (id, collection_id, source, visibility, owner_user_id) VALUES
			('d1','c1','d1.md','collection',''),
			('d2','c1','d2.md','collection',''),
			('d3','c1','d3.md','private','7'),
			('d4','c1','d4.md','','') ,
			('d5','c1','d5.md','collection',''),
			('x1','c2','x1.md','collection','')`,
		`INSERT INTO knowledge_entities (id, collection_id, name, entity_type, name_norm) VALUES
			(1,'c1','NATS','tech','nats'), (2,'c1','Go','tech','go'), (3,'c1','Secret','concept','secret'), (4,'c2','Other','','other')`,
		`INSERT INTO knowledge_doc_entities (collection_id, doc_id, entity_id, mentions) VALUES
			('c1','d1',1,3), ('c1','d1',2,1), ('c1','d2',1,1), ('c1','d3',3,5), ('c1','d3',1,2), ('c1','d4',2,2), ('c2','x1',4,9)`,
		`INSERT INTO knowledge_links (collection_id, doc_id, target_doc_id, link_type) VALUES
			('c1','d1','d2','explicit'), ('c1','d2','d1','explicit'), ('c1','d1','d4','entity'),
			('c1','d2','d4','semantic'), ('c1','d3','d1','explicit')`,
	}
	for _, s := range stmts {
		if _, err := repo.data.Postgres().ExecContext(ctx, s); err != nil {
			t.Fatalf("seed: %v\n%s", err, s)
		}
	}
}

func TestKnowledgeTopologyRepo_Anonymous(t *testing.T) {
	repo := setupKnowledgeSearchRepo(t)
	seedTopology(t, repo)
	ctx := context.Background() // 匿名：只能看到库内可见的文档

	byType, err := repo.CountCollectionLinksByType(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if byType["explicit"] != 2 || byType["entity"] != 1 || byType["semantic"] != 1 {
		t.Fatalf("links by type = %v，一端私有的那条 explicit 不该计入", byType)
	}

	linked, err := repo.ListLinkedDocIDs(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(linked)
	if got := joinIDs(linked); got != "d1,d2,d4" {
		t.Fatalf("linked docs = %s，d5 孤立、d3 私有都不该出现", got)
	}

	ec, err := repo.CountDocEntities(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if ec["d1"] != 2 || ec["d2"] != 1 || ec["d4"] != 1 || len(ec) != 3 {
		t.Fatalf("doc entity counts = %v", ec)
	}

	ents, mentions, err := repo.CountCollectionEntities(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if ents != 3 || mentions != 6 {
		t.Fatalf("totals = %d entities / %d mentions，整库纯计数不按可见性过滤、不串库", ents, mentions)
	}

	top, err := repo.ListTopEntities(ctx, "c1", nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	// Go 和 NATS 都是 2 篇，同数按名字排；Secret 只在私有文档里，不出现。
	if len(top) != 2 || top[0].Name != "Go" || top[0].DocCount != 2 || top[1].Name != "NATS" || top[1].DocCount != 2 || top[1].Type != "tech" {
		t.Fatalf("top entities = %+v", top)
	}
	top, err = repo.ListTopEntities(ctx, "c1", []string{"d2", "d3"}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 1 || top[0].Name != "NATS" || top[0].DocCount != 1 {
		t.Fatalf("scoped top entities = %+v，范围内只有 d2 可见", top)
	}
	top, err = repo.ListTopEntities(ctx, "c1", nil, 1)
	if err != nil || len(top) != 1 {
		t.Fatalf("limit 1 → %+v, %v", top, err)
	}

	ms, err := repo.ListDocEntityMentions(ctx, "c1", []string{"d1", "d3", "d4"}, []int64{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 3 || ms[0].DocID != "d1" || ms[0].EntityID != 1 || ms[0].Mentions != 3 || ms[2].DocID != "d4" {
		t.Fatalf("mentions = %+v，d3 的提及不该出现，同篇内按次数降序", ms)
	}
	if ms, _ := repo.ListDocEntityMentions(ctx, "c1", nil, []int64{1}); ms != nil {
		t.Fatalf("空文档集应直接返回空，got %+v", ms)
	}

	counts, err := repo.CountEntityDocs(ctx, "c1", []int64{1, 2, 3}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if counts[1] != 2 || counts[2] != 2 || len(counts) != 2 {
		t.Fatalf("entity doc counts = %v，Secret 只在私有文档里、不该有计数", counts)
	}
	counts, err = repo.CountEntityDocs(ctx, "c1", []int64{1, 2}, []string{"d1"})
	if err != nil || counts[1] != 1 || counts[2] != 1 {
		t.Fatalf("scoped entity doc counts = %v, %v", counts, err)
	}
	if counts, _ := repo.CountEntityDocs(ctx, "c1", nil, nil); len(counts) != 0 {
		t.Fatalf("空实体集应返回空表，got %v", counts)
	}

	per, err := repo.ListDocTopEntities(ctx, "c1", []string{"d1", "d3"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(per) != 1 || len(per["d1"]) != 1 || per["d1"][0].Name != "NATS" || per["d1"][0].Mentions != 3 {
		t.Fatalf("per-doc top = %+v，每篇只取 1 个且 d3 不可见", per)
	}
}

func TestKnowledgeTopologyRepo_OwnerAndSystem(t *testing.T) {
	repo := setupKnowledgeSearchRepo(t)
	seedTopology(t, repo)
	base := context.Background()

	owner := auth.NewContext(base, &auth.Auth{UserID: 7})
	byType, err := repo.CountCollectionLinksByType(owner, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if byType["explicit"] != 3 {
		t.Fatalf("属主能看到自己私有文档的连线：%v", byType)
	}
	top, err := repo.ListTopEntities(owner, "c1", nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 3 || top[0].Name != "NATS" || top[0].DocCount != 3 {
		t.Fatalf("owner top entities = %+v", top)
	}
	per, err := repo.ListDocTopEntities(owner, "c1", []string{"d3"}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(per["d3"]) != 2 || per["d3"][0].Name != "Secret" {
		t.Fatalf("owner per-doc = %+v", per)
	}

	other := auth.NewContext(base, &auth.Auth{UserID: 42})
	ec, err := repo.CountDocEntities(other, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if _, leaked := ec["d3"]; leaked {
		t.Fatalf("别人的私有文档不该出现在计数里：%v", ec)
	}

	sys := workspace.WithSystemWorkspace(base)
	linked, err := repo.ListLinkedDocIDs(sys, "c1")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(linked)
	if got := joinIDs(linked); got != "d1,d2,d3,d4" {
		t.Fatalf("system linked docs = %s", got)
	}
}

func joinIDs(ids []string) string {
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += ","
		}
		out += id
	}
	return out
}
