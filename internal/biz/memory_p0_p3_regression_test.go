package biz

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// ============================================================================
// 4D Operational Memory Regression Suite (HaluMem + CAMBench + Multimodal + MemR3)
// ============================================================================

// Dim 1: Text & Bilingual Rerank / MMR / Incremental Scene Curation (HaluMem + Obsolete Facts)
func TestP0P3_TextBilingualRerankAndMMR(t *testing.T) {
	ce := NewCrossEncoderReranker()
	q := "用户最喜欢喝什么咖啡"
	match := "用户最喜欢喝燕麦拿铁咖啡"
	unrelated := "今天下午三点去健身房跑步"

	sMatch := ce.Score(q, match)
	sUnrel := ce.Score(q, unrelated)
	if sMatch <= 0 || sMatch <= sUnrel {
		t.Fatalf("expected bilingual CJK reranker to score match > unrelated > 0; match=%v unrelated=%v", sMatch, sUnrel)
	}

	// BatchReranker consistency
	batchScores := ce.ScoreBatch(context.Background(), q, []string{match, unrelated})
	if len(batchScores) != 2 || batchScores[0] != sMatch || batchScores[1] != sUnrel {
		t.Fatalf("batch scores mismatch: %v", batchScores)
	}

	// CJK MMR deduplication: two near-duplicate Chinese facts must yield diversity
	texts := []string{
		"用户现在住在北京朝阳区",
		"用户目前居住在北京朝阳区",
		"用户在上海外滩出差参加会议",
	}
	scores := []float64{0.90, 0.89, 0.85}
	order := MMRRerankTexts(texts, scores, 2, 0.5)
	if len(order) != 2 || order[0] != 0 || order[1] != 2 {
		t.Fatalf("expected CJK MMR to pick diverse index 2 over near-duplicate 1, got %v", order)
	}
}

func TestP0P3_MemorySceneIncrementalCurationPreservesProvenance(t *testing.T) {
	scene := &MemoryScene{SceneID: "sc-1", Topic: "居住地与工作", Domain: MemoryDomainText}
	t1 := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)

	CurateSceneIncremental(scene, []SceneBullet{
		{Text: "我住在杭州", SourceFactID: "f-old", Confidence: 0.9, RecordedAt: t1},
		{Text: "我是一名后端工程师", SourceFactID: "f-job", Confidence: 0.9, RecordedAt: t1},
	}, 10)
	CurateSceneIncremental(scene, []SceneBullet{
		{Text: "我搬到北京了，现在住在北京", SourceFactID: "f-new", Confidence: 0.95, RecordedAt: t2},
	}, 10)

	cue := FormatSceneCue(scene, 1200)
	if !strings.Contains(cue, "现在住在北京") || !strings.Contains(cue, "[src:f-new]") {
		t.Fatalf("expected latest location with provenance in scene cue, got:\n%s", cue)
	}
	if strings.Contains(cue, "我住在杭州") {
		t.Fatalf("expected obsolete governed slot bullet to be suppressed from cue, got:\n%s", cue)
	}
	if len(scene.SourceFactIDs) != 3 {
		t.Fatalf("expected all 3 provenance fact IDs preserved, got %v", scene.SourceFactIDs)
	}
}

// Dim 2: Coding Memory (Nested scores.total, ErrorSignature discrimination, Graphify AST, Staleness, Guide)
func TestP0P3_CodingNestedScoreAndErrorSignatureAntiNoise(t *testing.T) {
	rowStrong, _ := json.Marshal(map[string]any{
		"id":            "code-strong",
		"fact_kind":     FactKindCodeFix,
		"statement":     "[aranea-agents] code_fix(memory.go): parse fact_id prefix from meta content [passed]",
		"metadata_json": `{"domain":"code","modality":"code","code":{"repo":"aranea-agents","file_paths":["internal/data/memory.go"],"symbols":["SearchFactNeighbors"],"error_signature":"invalid input syntax for type uuid: \"42\"","root_cause":"BIGSERIAL id returned instead of UUID","verification_status":"passed","verification_cmd":"go test ./internal/data/..."}}`,
		"scores":        map[string]any{"total": 0.72},
	})
	rowDistractor, _ := json.Marshal(map[string]any{
		"id":            "code-distractor",
		"fact_kind":     FactKindCodeFix,
		"statement":     "[aranea-agents] code_fix(memory.go): fix timeout on idle connection [passed]",
		"metadata_json": `{"domain":"code","modality":"code","code":{"repo":"aranea-agents","file_paths":["internal/data/memory.go"],"error_signature":"context deadline exceeded","verification_status":"passed"}}`,
		"scores":        map[string]any{"total": 0.75},
	})
	rowPitfall, _ := json.Marshal(map[string]any{
		"id":            "code-pitfall",
		"fact_kind":     FactKindCodePitfall,
		"statement":     "[aranea-agents] code_pitfall(memory.go): do not bypass ParseFactVectorContent [failed]",
		"metadata_json": `{"domain":"code","modality":"code","code":{"repo":"aranea-agents","file_paths":["internal/data/memory.go"],"error_signature":"invalid input syntax for type uuid: \"42\"","verification_status":"failed"}}`,
		"scores":        map[string]any{"total": 0.68},
	})

	hits := parseCodingMemoryHits([][]byte{rowStrong, rowDistractor, rowPitfall})
	if len(hits) != 3 || hits[0].Score != 0.72 || hits[1].Score != 0.75 {
		t.Fatalf("expected nested scores.total parsed accurately, got %+v", hits)
	}

	bridge := NewCodeMemoryBridge()
	req := CodingRecallRequest{
		Repo:           "aranea-agents",
		FilePaths:      []string{"internal/data/memory.go"},
		Symbols:        []string{"SearchFactNeighbors"},
		ErrorSignature: `invalid input syntax for type uuid: "42"`,
	}
	ranked := bridge.FilterAndRankHits(req, hits, 3)
	if len(ranked) != 3 || ranked[0].ID != "code-strong" {
		t.Fatalf("expected exact ErrorSignature+Symbol match to beat higher-prior distractor, got order: %+v", ranked)
	}
	if ranked[1].ID != "code-pitfall" {
		t.Fatalf("expected matching negative pitfall to outrank mismatched-error distractor, got #2=%s", ranked[1].ID)
	}

	guide := bridge.CompileCodingGuide(ranked, req, 2000)
	if !strings.Contains(guide, "### Anti-Patterns & Pitfalls") || !strings.Contains(guide, "### Verified Fixes & Recipes") {
		t.Fatalf("expected structured runtime guide sections, got:\n%s", guide)
	}
}

func TestP0P3_CodeGraphifyAndStalenessAndScopedSupersede(t *testing.T) {
	graphJSON := []byte(`{
		"nodes": [
			{"id":"n1","label":"SearchFactNeighbors","source_file":"internal/data/memory.go"},
			{"id":"n2","label":"gatherNeighbors","source_file":"internal/biz/memory_write_pipeline_exec.go"},
			{"id":"n3","label":"ParseFactVectorContent","source_file":"internal/data/vector/parse.go"}
		],
		"links": [
			{"source":"n2","target":"n1"},
			{"source":"n1","target":"n3"}
		]
	}`)
	idx, err := ParseCodeGraphJSON(graphJSON)
	if err != nil {
		t.Fatalf("ParseCodeGraphJSON failed: %v", err)
	}
	syms := idx.ResolveDiffSymbols([]string{"internal/data/memory.go"}, 8)
	if len(syms) != 1 || syms[0] != "SearchFactNeighbors" {
		t.Fatalf("unexpected resolved diff symbols: %v", syms)
	}
	expSyms, expFiles := idx.ExpandOneHopAffected(syms, 8)
	if len(expSyms) != 2 || len(expFiles) != 2 {
		t.Fatalf("expected 2 1-hop neighbors and files, got syms=%v files=%v", expSyms, expFiles)
	}

	// Staleness detection
	oldMeta := CodeExperienceMeta{
		Repo:               "aranea-agents",
		FilePaths:          []string{"internal/data/deleted.go"},
		Symbols:            []string{"SearchFactNeighbors"},
		ErrorSignature:     "uuid parse error",
		VerificationStatus: "passed",
	}
	if st := EvaluateCodeStaleness(oldMeta, 2, map[string]bool{"internal/data/memory.go": true}); st != "stale" {
		t.Fatalf("expected deleted file memory to become stale, got %q", st)
	}

	// Scoped supersede: same repo + same error signature -> true; other repo -> false
	newSame := CodeExperienceMeta{Repo: "aranea-agents", ErrorSignature: "uuid parse error", VerificationStatus: "passed"}
	newOther := CodeExperienceMeta{Repo: "other-repo", ErrorSignature: "uuid parse error", VerificationStatus: "passed"}
	if !ShouldSupersedeScopedCodeExperience(oldMeta, newSame) {
		t.Fatalf("expected scoped code supersede for same repo + same error signature")
	}
	if ShouldSupersedeScopedCodeExperience(oldMeta, newOther) {
		t.Fatalf("must never supersede across different repositories")
	}
}

// Dim 3: Multimodal Anti-Pollution Floor + Context Anchoring + Stage-2 Reranker
type stubCMVecEmbedder struct{}

func (stubCMVecEmbedder) EmbedCrossModalText(_ context.Context, _ string) ([]float32, error) {
	return []float32{1, 0}, nil
}
func (stubCMVecEmbedder) EmbedCrossModalImage(_ context.Context, _ []byte, _ string) ([]float32, error) {
	return []float32{1, 0}, nil
}
func (stubCMVecEmbedder) CrossModalModelID() string { return "qwen3-vl-embedding-2b" }

type stubCMVecStore struct {
	hits []CrossModalVectorHit
}

func (s *stubCMVecStore) UpsertVisualVector(_ context.Context, _, _, _, _, _ string, _ []float32) error {
	return nil
}
func (s *stubCMVecStore) SearchVisualVectors(_ context.Context, _, _ string, _ []float32, _ int) ([]CrossModalVectorHit, error) {
	return s.hits, nil
}

type stubCMReranker struct{}

func (stubCMReranker) RerankMultimodalHits(_ context.Context, _ string, _ []byte, _ string, hits []MultimodalMemoryHit) ([]MultimodalMemoryHit, error) {
	// Reverse order to prove stage-2 reranker took effect.
	out := make([]MultimodalMemoryHit, len(hits))
	for i := range hits {
		out[i] = hits[len(hits)-1-i]
		out[i].Score = 0.99 - float64(i)*0.1
	}
	return out, nil
}

func TestP0P3_MultimodalAntiPollutionAndContextAnchorAndStage2Rerank(t *testing.T) {
	// 1. Low-similarity hits MUST be rejected (zero visual pollution on text turns).
	uc := NewCrossModalRecallUsecase(stubCMVecEmbedder{}, &stubCMVecStore{
		hits: []CrossModalVectorHit{
			{FactID: "v-noise", ArtifactID: "art-noise", Statement: "unrelated cat photo", Score: 0.09},
		},
	})
	cue, fused, err := uc.SearchDualTrack(context.Background(), DualTrackVisualRecallRequest{
		UserID:         "u1",
		QueryText:      "明天几点开会",
		SupportsVision: true,
		MinVisualScore: 0.22,
	})
	if err != nil || len(fused) != 0 || cue.TextCue != "" || len(cue.ArtifactIDs) != 0 {
		t.Fatalf("expected low-score visual noise rejected completely, got cue=%+v fused=%+v", cue, fused)
	}

	// 2. High-confidence hits pass threshold and undergo stage-2 VL reranking.
	uc2 := NewCrossModalRecallUsecase(stubCMVecEmbedder{}, &stubCMVecStore{
		hits: []CrossModalVectorHit{
			{FactID: "v-1", ArtifactID: "art-1", Statement: "dashboard A", Score: 0.45},
			{FactID: "v-2", ArtifactID: "art-2", Statement: "502 error stack screenshot", Score: 0.40},
		},
	}).WithVisualReranker(stubCMReranker{})
	cue2, fused2, _ := uc2.SearchDualTrack(context.Background(), DualTrackVisualRecallRequest{
		UserID:         "u1",
		QueryText:      "502 error screenshot",
		SupportsVision: true,
		MinVisualScore: 0.22,
	})
	if len(fused2) != 2 || fused2[0].ID != "v-2" || len(cue2.ArtifactIDs) == 0 || cue2.ArtifactIDs[0] != "art-2" {
		t.Fatalf("expected stage-2 VL reranker to promote v-2 / art-2 to #1, got fused=%+v cue=%+v", fused2, cue2)
	}

	// 3. Conversational context anchoring on MultimodalMemoryBridge.
	bridge := NewMultimodalMemoryBridge(nil, nil)
	cands := bridge.BuildWriteCandidates(context.Background(), MultimodalIngestInput{
		UserID: "u1",
		Messages: []ConsolidateMessage{{
			MessageID: "m1",
			Content:   "这是我新家客厅的户型图",
			Attachments: []ConsolidateAttachment{{
				ArtifactID: "art-home",
				Name:       "floorplan.png",
				MimeType:   "image/png",
				Caption:    "三室两厅南北通透平面图",
			}},
		}},
	})
	if len(cands) != 1 || !strings.Contains(cands[0].Statement, "这是我新家客厅的户型图") {
		t.Fatalf("expected turn context anchored into visual fact statement, got %+v", cands)
	}
}

// Dim 4: MemR3 Bounded 2-Step Reflective Recall Controller
func TestP0P3_MemR3BoundedTwoStepReflectiveRecall(t *testing.T) {
	ctrl := NewReflectiveRecallController(HeuristicSufficiencyEvaluator{MinTopScore: 0.55}, 2)

	// Case A: Hop 1 is sufficient -> stops early at hop 1.
	callsA := 0
	stA, err := ctrl.Recall(context.Background(), "北京 咖啡", 5, func(_ context.Context, q string, _ int) ([]ReflectiveEvidence, error) {
		callsA++
		return []ReflectiveEvidence{{ID: "e1", Content: "用户在北京喜欢喝咖啡", Score: 0.88}}, nil
	})
	if err != nil || callsA != 1 || !stA.StoppedEarly || stA.HopsExecuted != 1 {
		t.Fatalf("expected early stop at hop 1, got calls=%d state=%+v err=%v", callsA, stA, err)
	}

	// Case B: Hop 1 misses entity gap -> executes targeted Hop 2 and hard-stops at 2.
	callsB := 0
	stB, err := ctrl.Recall(context.Background(), "aranea pgvector 报错", 5, func(_ context.Context, q string, _ int) ([]ReflectiveEvidence, error) {
		callsB++
		if callsB == 1 {
			return []ReflectiveEvidence{{ID: "e1", Content: "aranea 服务启动成功", Score: 0.35}}, nil
		}
		return []ReflectiveEvidence{{ID: "e2", Content: "pgvector uuid 报错修复方案", Score: 0.91}}, nil
	})
	if err != nil || callsB != 2 || stB.HopsExecuted != 2 || len(stB.Evidence) != 2 {
		t.Fatalf("expected bounded 2-hop reflective expansion, got calls=%d state=%+v err=%v", callsB, stB, err)
	}
}
