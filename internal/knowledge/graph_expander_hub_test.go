package knowledge

import (
	"context"
	"testing"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
)

func hubLinks(seedDocs ...string) []bizknowledge.ActiveLink {
	var links []bizknowledge.ActiveLink
	for _, seed := range seedDocs {
		for _, lt := range []string{bizknowledge.LinkTypeExplicit, bizknowledge.LinkTypeEntity, bizknowledge.LinkTypeCoActivated} {
			links = append(links, bizknowledge.ActiveLink{DocID: seed, TargetDocID: "dHub", LinkType: lt, WeightF: 1})
		}
	}
	return links
}

func assertSeedsFirst(t *testing.T, got []biz.KnowledgeChunk, seeds []biz.KnowledgeChunk) {
	t.Helper()
	minSeed := seeds[0].Score
	isSeed := map[string]bool{}
	for _, s := range seeds {
		isSeed[s.ID] = true
		if s.Score < minSeed {
			minSeed = s.Score
		}
	}
	seenExpanded := false
	for _, ch := range got {
		if !isSeed[ch.ID] {
			seenExpanded = true
			if ch.Score >= minSeed {
				t.Fatalf("expanded %s score %.4f >= weakest seed %.4f", ch.ID, ch.Score, minSeed)
			}
			continue
		}
		if seenExpanded {
			t.Fatalf("seed %s ranked after an expanded chunk", ch.ID)
		}
	}
}

// 枢纽文档被多个种子、多类边同时连到：激活值累加不得让它排到任何原始命中之前
// （2026-12-08 回归：激活值无上限时枢纽分数达到种子的 2~4 倍，霸占 topK）。
func TestGraphExpander_SpreadingActivation_HubCannotOutrankSeeds(t *testing.T) {
	exp := newSpreadExpander(&fakeActiveLinkReader{links: hubLinks("dA", "dB", "dC")}, map[string][]biz.KnowledgeChunk{
		"dHub": {{ID: "cHub", DocID: "dHub", Content: "hub"}},
	})
	seeds := []biz.KnowledgeChunk{
		{ID: "cA", DocID: "dA", CollectionID: "c1", Score: 1.0},
		{ID: "cB", DocID: "dB", CollectionID: "c1", Score: 0.9},
		{ID: "cC", DocID: "dC", CollectionID: "c1", Score: 0.8},
	}
	got := exp.Expand(context.Background(), biz.KnowledgeSearchQuery{CollectionID: "c1", Query: "q", TopK: 10}, seeds)
	if len(got) != 4 || got[3].ID != "cHub" {
		t.Fatalf("want 3 seeds then hub, got %+v", got)
	}
	assertSeedsFirst(t, got, seeds)
}

// 混合检索的融合分是双峰的：两路都命中约 2/61，只中一路约 1/61。以最高分为锚时
// 「最高分 × 0.72」高过所有单路命中，扩展结果会挤掉它们；锚定最低种子分后不会。
func TestGraphExpander_SpreadingActivation_RRFScoresKeepDirectHits(t *testing.T) {
	exp := newSpreadExpander(&fakeActiveLinkReader{links: hubLinks("dA")}, map[string][]biz.KnowledgeChunk{
		"dHub": {{ID: "cHub", DocID: "dHub", Content: "hub"}},
	})
	seeds := []biz.KnowledgeChunk{
		{ID: "cA", DocID: "dA", CollectionID: "c1", Score: 2.0 / 61},
		{ID: "cB", DocID: "dB", CollectionID: "c1", Score: 1.0 / 62},
		{ID: "cC", DocID: "dC", CollectionID: "c1", Score: 1.0 / 63},
	}
	got := exp.Expand(context.Background(), biz.KnowledgeSearchQuery{CollectionID: "c1", Query: "q", TopK: 3}, seeds)
	if len(got) != 3 {
		t.Fatalf("got %d, want topK=3", len(got))
	}
	for _, ch := range got {
		if ch.ID == "cHub" {
			t.Fatalf("expanded hub displaced a direct hit: %+v", got)
		}
	}
	// 原始命中不足 topK 时扩展结果补位，且排在最后。
	got = exp.Expand(context.Background(), biz.KnowledgeSearchQuery{CollectionID: "c1", Query: "q", TopK: 10}, seeds)
	if len(got) != 4 || got[3].ID != "cHub" {
		t.Fatalf("hub should fill the 4th slot, got %+v", got)
	}
	assertSeedsFirst(t, got, seeds)
}
