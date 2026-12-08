package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"aranea-agents/internal/biz"

	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
)

type evidenceStoreStub struct {
	hits []biz.EvidenceHit
	got  biz.EvidenceQuery
	n    int
}

func (s *evidenceStoreStub) ExistingEvidenceIDs(context.Context, []string) (map[string]bool, error) {
	return map[string]bool{}, nil
}
func (s *evidenceStoreStub) UpsertEvidence(context.Context, []biz.EvidenceChunk, [][]float32) error {
	return nil
}
func (s *evidenceStoreStub) RecallEvidence(_ context.Context, q biz.EvidenceQuery) ([]biz.EvidenceHit, error) {
	s.got = q
	s.n++
	return s.hits, nil
}
func (s *evidenceStoreStub) DeleteEvidenceBySession(context.Context, string) error { return nil }

func TestBuildRuntimeMemoryCue_InjectsVerbatimEvidenceAfterFacts(t *testing.T) {
	st := &evidenceStoreStub{hits: []biz.EvidenceHit{{
		EvidenceChunk: biz.EvidenceChunk{Role: "user", Content: "预算我们定成两百万", SaidAt: "2026-12-01T06:30:00Z", SessionID: "s-old"},
		Score:         0.03,
	}}}
	deps, ag := recallGateTestDeps(nil)
	deps.MemoryEvidence = biz.NewEvidenceUsecase(st, nil, nil)
	t.Setenv("ARANEA_JEV_LIVE_RECALL_GATE", "")

	res, fresh := buildRuntimeMemoryCue(recallGateTestCtx(), deps, ag, []trpcmodel.Message{trpcmodel.NewUserMessage("上次说的预算是多少")})
	if !fresh {
		t.Fatal("expected fresh build")
	}
	fi, ei := strings.Index(res.RecallCue, "三段式"), strings.Index(res.RecallCue, "<memory_evidence>")
	if ei < 0 || !strings.Contains(res.RecallCue, "预算我们定成两百万") {
		t.Fatalf("evidence block missing:\n%s", res.RecallCue)
	}
	if fi < 0 || fi > ei {
		t.Fatalf("facts must precede verbatim evidence:\n%s", res.RecallCue)
	}
	if st.got.ExcludeSessionID != "sess-rg-1" || st.got.UserID != "u-rg-1" || st.got.AgentID != "ag-recall-gate" || st.got.NeighborRadius != 1 {
		t.Fatalf("evidence query scope wrong: %+v", st.got)
	}
}

func TestBuildRuntimeMemoryCue_ChitchatSkipsEvidence(t *testing.T) {
	st := &evidenceStoreStub{hits: []biz.EvidenceHit{{EvidenceChunk: biz.EvidenceChunk{Role: "user", Content: "x"}}}}
	deps, ag := recallGateTestDeps(nil)
	deps.MemoryEvidence = biz.NewEvidenceUsecase(st, nil, nil)
	t.Setenv("ARANEA_JEV_LIVE_RECALL_GATE", "")
	res, _ := buildRuntimeMemoryCue(recallGateTestCtx(), deps, ag, []trpcmodel.Message{trpcmodel.NewUserMessage("你好")})
	if st.n != 0 || strings.Contains(res.RecallCue, "<memory_evidence>") {
		t.Fatalf("chit-chat must not query evidence (calls=%d):\n%s", st.n, res.RecallCue)
	}
}

func TestAttachMultimodalMemoryImages_LabelsEachImage(t *testing.T) {
	msgs := []trpcmodel.Message{trpcmodel.NewUserMessage("上次那两张架构图有什么区别")}
	msgs = replaceDynamicCue(msgs, memoryInjectMarker, memoryInjectCueContent("<multimodal_memory>x</multimodal_memory>"))
	loader := func(_ context.Context, id string, _ int) (string, []byte, error) {
		return "image/png", []byte{0x89, 0x50, 0x4e, 0x47}, nil
	}
	hits := []biz.CompositeRecallHit{{
		Layer: "L3", Line: "Q3 架构图：网关在左，缓存层在右", ValidFrom: "2026-12-01T06:30:00Z",
		MetadataJSON: `{"media":[{"artifact_id":"art-aaaaaaaa-1","type":"image","index":0}]}`,
	}}
	ids := []string{"art-aaaaaaaa-1", "art-bbbbbbbb-2"}
	labels := multimodalArtifactLabels(ids, hits, time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local))
	if !strings.Contains(labels["art-aaaaaaaa-1"], "记忆图片 1") || !strings.Contains(labels["art-aaaaaaaa-1"], "记于 2026-12-01") ||
		!strings.Contains(labels["art-aaaaaaaa-1"], "网关在左") {
		t.Fatalf("label lacks identity/time/gist: %q", labels["art-aaaaaaaa-1"])
	}
	attachMultimodalMemoryImages(context.Background(), msgs, ids, loader, labels)
	parts := msgs[len(msgs)-1].ContentParts
	// cue text, then (label, image) x 2
	if len(parts) != 5 {
		t.Fatalf("want text + 2x(label,image) = 5 parts, got %d", len(parts))
	}
	if parts[1].Type != trpcmodel.ContentTypeText || parts[2].Type != trpcmodel.ContentTypeImage ||
		parts[3].Type != trpcmodel.ContentTypeText || parts[4].Type != trpcmodel.ContentTypeImage {
		t.Fatalf("each image must follow its label: %+v", parts)
	}
	if !strings.Contains(*parts[3].Text, "记忆图片 2") {
		t.Fatalf("second label wrong: %q", *parts[3].Text)
	}
}

type exactMatcherStub struct {
	gotSHA string
	hits   []biz.MultimodalMemoryHit
}

func (s *exactMatcherStub) FindFactsByMediaSHA(_ context.Context, _ string, sha string, _ int) ([]biz.MultimodalMemoryHit, error) {
	s.gotSHA = sha
	return s.hits, nil
}

func TestBuildRuntimeMemoryCue_ExactImageMatchGoesFirst(t *testing.T) {
	deps, ag := recallGateTestDeps(nil)
	stub := &exactMatcherStub{hits: []biz.MultimodalMemoryHit{{
		ID: "f-img", FactKind: biz.FactKindVisualObs, Statement: "上个月的机房布线图",
		MetadataJSON: `{"media":[{"artifact_id":"art-same","type":"image","index":0}]}`, Score: 1,
	}}}
	deps.MultimodalExactMatcher = stub
	t.Setenv("ARANEA_JEV_LIVE_RECALL_GATE", "")
	text := "这张图之前给你看过吗"
	msg := trpcmodel.Message{Role: trpcmodel.RoleUser, Content: text, ContentParts: []trpcmodel.ContentPart{
		{Type: trpcmodel.ContentTypeText, Text: &text},
		{Type: trpcmodel.ContentTypeImage, Image: &trpcmodel.Image{Data: []byte("same-bytes"), Format: "png"}},
	}}
	res, _ := buildRuntimeMemoryCue(recallGateTestCtx(), deps, ag, []trpcmodel.Message{msg})
	if len(stub.gotSHA) != 64 {
		t.Fatalf("query image must be hashed, got %q", stub.gotSHA)
	}
	if !strings.Contains(res.RecallCue, "完全相同") || !strings.Contains(res.RecallCue, "机房布线图") {
		t.Fatalf("exact match must be stated in the cue:\n%s", res.RecallCue)
	}
	if len(res.MultimodalArtifactIDs) == 0 || res.MultimodalArtifactIDs[0] != "art-same" {
		t.Fatalf("identical image must be first to re-inject, got %v", res.MultimodalArtifactIDs)
	}
}

func TestJoinCuesWithTokenBudget_DropsTrailingRecallPartsNotFacts(t *testing.T) {
	facts := "<memory_facts>\n- [L3] 用户的预算是两百万\n</memory_facts>"
	evidence := "<memory_evidence>\n" + strings.Repeat("- [2026-12-01] 用户：很长的一段原话内容，用来把预算撑爆。\n", 120) + "</memory_evidence>"
	r := &MemoryCueResult{
		ProfileCue:  "<memory_summary>用户喜欢简洁</memory_summary>",
		RecallCue:   facts + "\n\n" + evidence,
		recallParts: []string{facts, evidence},
	}
	cue, keptProfile, _, keptRecall := r.JoinCuesWithTokenBudgetDetailed(400)
	if !keptProfile || !keptRecall {
		t.Fatalf("profile and the fact part must survive, profile=%v recall=%v:\n%s", keptProfile, keptRecall, cue)
	}
	if !strings.Contains(cue, "两百万") {
		t.Fatalf("facts dropped because evidence overflowed the budget:\n%s", cue)
	}
	if strings.Contains(cue, "<memory_evidence>") {
		t.Fatalf("oversized trailing evidence must be the part that is dropped:\n%s", cue)
	}
}
