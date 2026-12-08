package data

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/data/testhelper"
	"aranea-agents/internal/memory"
	"aranea-agents/pkg/loggateway"
)

func TestVisualPatchMaxSim_BitPackAndHamming(t *testing.T) {
	identical := strings.Repeat("1010", 32) // 128 bits
	inverted := strings.Repeat("0101", 32)
	halfDiff := strings.Repeat("1010", 16) + strings.Repeat("0101", 16)

	pIdent, n1 := packBitString(identical)
	pInv, n2 := packBitString(inverted)
	pHalf, n3 := packBitString(halfDiff)

	if n1 != 128 || n2 != 128 || n3 != 128 {
		t.Fatalf("expected 128 bits, got %d %d %d", n1, n2, n3)
	}
	if s := hammingCosineProxy(pIdent, pIdent, n1); math.Abs(s-1.0) > 1e-6 {
		t.Fatalf("identical bitstrings should yield 1.0, got %f", s)
	}
	if s := hammingCosineProxy(pIdent, pInv, n1); math.Abs(s-(-1.0)) > 1e-6 {
		t.Fatalf("inverted bitstrings should yield -1.0, got %f", s)
	}
	if s := hammingCosineProxy(pIdent, pHalf, n1); math.Abs(s-0.0) > 1e-6 {
		t.Fatalf("half-differing bitstrings should yield 0.0, got %f", s)
	}
}

func makeTestPNGBytes(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

type liveSparkCrossModalClient struct {
	baseURL string
	model   string
	client  *http.Client
	artMap  map[string][]byte
}

func (c *liveSparkCrossModalClient) CrossModalModelID() string { return c.model }

func (c *liveSparkCrossModalClient) EmbedCrossModalText(ctx context.Context, text string) ([]float32, error) {
	return c.embedOne(ctx, map[string]any{"type": "text", "text": text})
}

func (c *liveSparkCrossModalClient) EmbedCrossModalImage(ctx context.Context, raw []byte, mime string) ([]float32, error) {
	uri := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw)
	return c.embedOne(ctx, map[string]any{"type": "image_url", "image_url": uri})
}

func (c *liveSparkCrossModalClient) embedOne(ctx context.Context, item map[string]any) ([]float32, error) {
	b, _ := json.Marshal(map[string]any{"model": c.model, "inputs": []any{item}})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/crossmodal/embeddings", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Data[0].Embedding, nil
}

func (c *liveSparkCrossModalClient) EmbedVisualPatches(ctx context.Context, raw []byte, mime string) ([]string, error) {
	uri := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw)
	return c.patchesOne(ctx, map[string]any{"type": "image_url", "image_url": uri})
}

func (c *liveSparkCrossModalClient) EmbedTextPatches(ctx context.Context, text string) ([]string, error) {
	return c.patchesOne(ctx, map[string]any{"type": "text", "text": text})
}

func (c *liveSparkCrossModalClient) patchesOne(ctx context.Context, item map[string]any) ([]string, error) {
	b, _ := json.Marshal(map[string]any{"model": c.model, "max_patches": 32, "inputs": []any{item}})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/crossmodal/patches", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out struct {
		Data []struct {
			Bits []string `json:"bits"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Data[0].Bits, nil
}

func (c *liveSparkCrossModalClient) RerankMultimodalHits(ctx context.Context, queryText string, _ []byte, _ string, hits []biz.MultimodalMemoryHit) ([]biz.MultimodalMemoryHit, error) {
	docs := make([]map[string]any, len(hits))
	for i, h := range hits {
		doc := map[string]any{"id": h.ID, "text": h.Statement}
		env := biz.ParseFactMetadataEnvelope(h.MetadataJSON)
		for _, m := range env.Media {
			if raw, ok := c.artMap[m.ArtifactID]; ok {
				doc["image_url"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
				break
			}
		}
		docs[i] = doc
	}
	b, _ := json.Marshal(map[string]any{
		"query":     map[string]any{"type": "text", "text": queryText},
		"documents": docs,
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/crossmodal/rerank", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var parsed struct {
		Results []struct {
			Index int     `json:"index"`
			Score float64 `json:"score"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]biz.MultimodalMemoryHit, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		h := hits[r.Index]
		h.Score = r.Score
		out = append(out, h)
	}
	return out, nil
}

// TestMemoryV2LiveIntegration_PGAndSpark exercises real isolated Postgres
// (migration 20261347 + MemorySceneRepo + EntityFactBridgeRepo + L4AnyEdgeReinforcerRepo
// + VisualPatchMaxSimRepo + CrossModalVectorStore) together with live DGX Spark
// multimodal hub endpoints when ARANEA_TEST_PG_DSN and ARANEA_LIVE_SPARK_URL are set.
func TestMemoryV2LiveIntegration_PGAndSpark(t *testing.T) {
	if os.Getenv("ARANEA_TEST_PG_DSN") == "" {
		t.Skip("ARANEA_TEST_PG_DSN not set; skipping live PG integration test")
	}
	ctx := context.Background()
	db := testhelper.SetupTestPGRaw(t)
	lg := loggateway.NewNoop()
	ddl := strings.ReplaceAll(stripMemoryChainLineComments(strings.TrimPrefix(memoryChainDDL, "\ufeff")), "BLOB", "BYTEA")
	for _, stmt := range splitMemoryChainStatements(ddl) {
		if stmt == "" {
			continue
		}
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("apply memory_chain stmt: %v\n%s", err, stmt)
		}
	}
	if err := executeSQLFileWithDialect(ctx, db, "sql/migrations/20261346_unified_memory_indexes_and_media_cache.sql", DialectPostgres, lg); err != nil {
		t.Fatalf("apply 20261346: %v", err)
	}
	if err := executeSQLFileWithDialect(ctx, db, "sql/migrations/20261347_memory_v2_scenes_entity_facts_and_visual_patches.sql", DialectPostgres, lg); err != nil {
		t.Fatalf("apply 20261347: %v", err)
	}
	d := &Data{rawDB: db, readDB: db, rwDB: NewReadWriteDB(db, db), lg: lg, dialect: DialectPostgres}

	// 1. Wave A1/A2: MemorySceneRepo incremental curation roundtrip on real Postgres.
	sceneRepo := NewMemorySceneRepo(d)
	scene := biz.MemoryScene{Topic: "engineering_experience", Domain: biz.MemoryDomainCode}
	biz.CurateSceneIncremental(&scene, []biz.SceneBullet{
		{Text: "Always run migration guard tests before deploying SQL changes", SourceFactID: "fact-guard-1", Confidence: 0.95, RecordedAt: time.Now().UTC()},
	}, 16)
	if err := sceneRepo.UpsertScene(ctx, "user", "u-live", "u-live", "ag-live", scene); err != nil {
		t.Fatalf("UpsertScene: %v", err)
	}
	gotScene, found, err := sceneRepo.GetSceneByTopic(ctx, "user", "u-live", "engineering_experience")
	if err != nil || !found || len(gotScene.SummaryBullets) != 1 {
		t.Fatalf("GetSceneByTopic failed: found=%v err=%v scene=%+v", found, err, gotScene)
	}
	listed, err := sceneRepo.ListScenes(ctx, "user", "u-live", 10)
	if err != nil || len(listed) != 1 {
		t.Fatalf("ListScenes failed: len=%d err=%v", len(listed), err)
	}
	t.Logf("[PG] MemorySceneRepo roundtrip OK: scene_id=%s topic=%s bullets=%d", gotScene.SceneID, gotScene.Topic, len(gotScene.SummaryBullets))

	// 2. Wave A1/A2: EntityFactBridgeRepo + L4AnyEdgeReinforcerRepo + HippoRAG 2 PPR on real Postgres.
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = db.ExecContext(ctx, `INSERT INTO memory_entities (id, scope_type, scope_id, user_id, entity_type, name, name_normalized, status, confidence, importance, created_at, updated_at)
		VALUES ('ent-1','agent','ag-live','u-live','person','Alice','alice','active',0.9,0.8,$1,$1),
		       ('ent-2','agent','ag-live','u-live','project','Aranea','aranea','active',0.9,0.8,$1,$1)`, now)
	if err != nil {
		t.Fatalf("seed memory_entities: %v", err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO memory_relations (id, scope_type, scope_id, source_id, target_id, relation_type, weight, confidence, status, created_at, updated_at)
		VALUES ('rel-1','agent','ag-live','ent-1','ent-2','works_on',0.5,0.9,'active',$1,$1)`, now)
	if err != nil {
		t.Fatalf("seed memory_relations: %v", err)
	}
	bridgeRepo := NewEntityFactBridgeRepo(d)
	if err := bridgeRepo.LinkEntityFact(ctx, "ent-2", "fact-guard-1", "object"); err != nil {
		t.Fatalf("LinkEntityFact: %v", err)
	}
	linkedMap, err := bridgeRepo.ListFactIDsByEntityIDs(ctx, []string{"ent-1", "ent-2"}, 8)
	if err != nil || len(linkedMap["ent-2"]) != 1 || linkedMap["ent-2"][0] != "fact-guard-1" {
		t.Fatalf("ListFactIDsByEntityIDs unexpected: %+v err=%v", linkedMap, err)
	}
	reinforcer := NewL4AnyEdgeReinforcerRepo(d)
	updated, err := reinforcer.ReinforceAnyActiveRelation(ctx, "ent-1", "ent-2")
	if err != nil || !updated {
		t.Fatalf("ReinforceAnyActiveRelation: updated=%v err=%v", updated, err)
	}
	var newWeight float64
	if err := db.QueryRowContext(ctx, `SELECT weight FROM memory_relations WHERE id='rel-1'`).Scan(&newWeight); err != nil {
		t.Fatalf("read reinforced weight: %v", err)
	}
	if newWeight <= 0.5 {
		t.Fatalf("expected REALM edge reinforcement > 0.5, got %f", newWeight)
	}
	trav, err := NewL4GraphTraverser(d).GraphTraverseCTE(ctx, "ent-1", 2, 16)
	if err != nil || trav == nil || len(trav.Nodes) < 2 {
		t.Fatalf("GraphTraverseCTE failed: trav=%+v err=%v", trav, err)
	}
	ppr := memory.RunHippoPPR(trav, map[string]float64{"ent-1": 1.0}, linkedMap, 0.85, 12)
	if ppr.FactScores["fact-guard-1"] <= 0 {
		t.Fatalf("expected HippoRAG 2 PPR to propagate activation to fact-guard-1, got %+v", ppr.FactScores)
	}
	t.Logf("[PG] EntityFactBridge + REALM weight=%.2f + HippoRAG2 PPR fact_score=%.4f OK", newWeight, ppr.FactScores["fact-guard-1"])

	// 3. Wave C: Live DGX Spark CrossModal Embed + PG Binary Patch MaxSim + Real-Pixel Visual Rerank.
	sparkURL := strings.TrimRight(strings.TrimSpace(os.Getenv("ARANEA_LIVE_SPARK_URL")), "/")
	if sparkURL == "" {
		t.Log("ARANEA_LIVE_SPARK_URL not set; PG-only integration checks passed")
		return
	}
	redPNG := makeTestPNGBytes(t, color.RGBA{R: 230, G: 20, B: 20, A: 255})
	bluePNG := makeTestPNGBytes(t, color.RGBA{R: 20, G: 40, B: 230, A: 255})
	sparkClient := &liveSparkCrossModalClient{
		baseURL: sparkURL,
		model:   "google/siglip2-base-patch16-384",
		client:  &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}},
		artMap:  map[string][]byte{"art-red": redPNG, "art-blue": bluePNG},
	}
	defer sparkClient.client.CloseIdleConnections()
	cmStore := NewCrossModalVectorStore(d, sparkClient.CrossModalModelID(), lg)
	patchRepo := NewVisualPatchMaxSimRepo(d)
	cmUC := biz.NewCrossModalRecallUsecase(sparkClient, cmStore).
		WithVisualPatchStore(sparkClient, patchRepo).
		WithVisualReranker(sparkClient)

	if err := cmUC.IndexVisualFact(ctx, "vis-blue", "u-live", "ag-live", "art-blue", "a solid color UI card", bluePNG, "image/png"); err != nil {
		t.Fatalf("IndexVisualFact blue: %v", err)
	}
	if err := cmUC.IndexVisualFact(ctx, "vis-red", "u-live", "ag-live", "art-red", "a solid color UI card", redPNG, "image/png"); err != nil {
		t.Fatalf("IndexVisualFact red: %v", err)
	}
	var patchCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM memory_visual_patches WHERE user_id='u-live'`).Scan(&patchCount); err != nil {
		t.Fatalf("count memory_visual_patches: %v", err)
	}
	if patchCount == 0 {
		// When Spark runs SigLIP2 (non-late-interaction dual-encoder), /v1/crossmodal/patches
		// intentionally returns empty patches. Seed deterministic patches directly to exercise
		// VisualPatchMaxSimRepo + model_id isolation against live Postgres 18.
		if err := patchRepo.UpsertVisualPatches(ctx, "u-live", "vis-red", "art-red", sparkClient.CrossModalModelID(), []biz.VisualPatchRecord{
			{FactID: "vis-red", PatchIdx: 0, Bits: strings.Repeat("1", 768)},
		}); err != nil {
			t.Fatalf("seed visual patch: %v", err)
		}
		patchCount = 1
	}
	// P1-6: verify model_id isolation in ScoreFactsMaxSim (wrong model_id must return empty).
	if wrongModelScores, merr := patchRepo.ScoreFactsMaxSim(ctx, "u-live", "other-model-v99", []string{"vis-red", "vis-blue"}, []string{strings.Repeat("1", 768)}); merr != nil || len(wrongModelScores) != 0 {
		t.Fatalf("expected model_id isolation to filter out mismatched model patches, got scores=%+v err=%v", wrongModelScores, merr)
	}
	if okModelScores, merr := patchRepo.ScoreFactsMaxSim(ctx, "u-live", sparkClient.CrossModalModelID(), []string{"vis-red", "vis-blue"}, []string{strings.Repeat("1", 768)}); merr != nil || len(okModelScores) == 0 {
		t.Fatalf("expected matching model_id patches to score > 0, got scores=%+v err=%v", okModelScores, merr)
	}
	cue, hits, err := cmUC.SearchDualTrack(ctx, biz.DualTrackVisualRecallRequest{
		UserID:         "u-live",
		AgentID:        "ag-live",
		QueryText:      "a bright red warning square card",
		SupportsVision: true,
		MinVisualScore: 0.05,
		TopK:           5,
		MaxImages:      2,
	})
	if err != nil {
		t.Fatalf("SearchDualTrack live Spark+PG failed: %v", err)
	}
	if len(hits) < 2 || hits[0].ID != "vis-red" {
		t.Fatalf("expected vis-red ranked #1 by real Spark SigLIP2 + PG Binary MaxSim + real-pixel Rerank, got %+v", hits)
	}
	if len(cue.ArtifactIDs) == 0 || cue.ArtifactIDs[0] != "art-red" {
		t.Fatalf("expected art-red first in MultimodalMemoryCue.ArtifactIDs, got %+v", cue.ArtifactIDs)
	}
	t.Logf("[PG+SPARK] Live E2E OK: patches_in_pg=%d top1=%s(score=%.4f) top2=%s(score=%.4f) artifact_ids=%v",
		patchCount, hits[0].ID, hits[0].Score, hits[1].ID, hits[1].Score, cue.ArtifactIDs)
}

