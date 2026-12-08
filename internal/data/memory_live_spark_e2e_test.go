package data_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/internal/data"
	"aranea-agents/internal/data/testhelper"
	"aranea-agents/internal/decide"
	"aranea-agents/internal/knowledge"
	"aranea-agents/pkg/loggateway"
)

type liveSparkEmbedAdapter struct{ e *knowledge.MultiProviderEmbedder }

func (a liveSparkEmbedAdapter) Embed(ctx context.Context, text string) ([]float32, error) {
	vecs, err := a.e.Embed(ctx, []string{text})
	if err != nil || len(vecs) == 0 {
		return nil, err
	}
	return vecs[0], nil
}

func (a liveSparkEmbedAdapter) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	return a.e.Embed(ctx, texts)
}

type noopVectorTableRepo struct{}

func (noopVectorTableRepo) Insert(context.Context, *biz.AgentMemory) error { return nil }
func (noopVectorTableRepo) FindSimilar(context.Context, string, []float32, int) ([]*biz.AgentMemory, error) {
	return nil, nil
}
func (noopVectorTableRepo) FindSimilarWithUser(context.Context, string, string, []float32, int) ([]*biz.AgentMemory, error) {
	return nil, nil
}
func (noopVectorTableRepo) UpsertFactVector(context.Context, string, string, string, string, []float32) error {
	return nil
}

func makeSolidPNGBytes(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	c := color.RGBA{R: r, G: g, B: b, A: 255}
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

// TestUnifiedMemoryLiveSparkE2E runs a zero-mock end-to-end integration test of
// all four memory domains (Text, Coding, Multimodal+CrossModal, JEV System-One)
// against real Postgres 18 (aranea_test) and live DGX Spark (192.168.1.79:8101).
// Opt-in via ARANEA_LIVE_SPARK_E2E=1 so offline CI stays fast and hermetic.
func TestUnifiedMemoryLiveSparkE2E(t *testing.T) {
	if os.Getenv("ARANEA_LIVE_SPARK_E2E") != "1" {
		t.Skip("set ARANEA_LIVE_SPARK_E2E=1 to run live DGX Spark + PG18 E2E suite")
	}

	sparkBase := strings.TrimRight(strings.TrimSpace(os.Getenv("ARANEA_SPARK_BASE")), "/")
	if sparkBase == "" {
		sparkBase = "http://192.168.1.79:8101"
	}
	// Configure real production env vars matching docker/host.ps1 (including SSRF allowlist).
	t.Setenv("ARANEA_OUTBOUND_ALLOW_HOSTS", "192.168.1.79")
	t.Setenv("ARANEA_EMBEDDER_EPOCH", "spark:bge-m3:1024:v1")
	t.Setenv("KRATOS_MEMORY_RERANKER", "infinity")
	t.Setenv("KRATOS_MEMORY_RERANKER_BASE_URL", sparkBase)
	t.Setenv("KRATOS_MEMORY_RERANKER_MODEL", "BAAI/bge-reranker-v2-m3")
	t.Setenv("ARANEA_CROSSMODAL_EMBED_URL", sparkBase+"/v1/crossmodal/embeddings")
	t.Setenv("ARANEA_CROSSMODAL_EMBED_MODEL", "google/siglip2-base-patch16-384")
	t.Setenv("ARANEA_CROSSMODAL_RERANK_URL", sparkBase+"/v1/crossmodal/rerank")
	t.Setenv("ARANEA_CROSSMODAL_RERANK_MODEL", "hybrid:crossmodal+bge-reranker")
	t.Setenv("ARANEA_MEM_SHADOW", "on")
	t.Setenv("ARANEA_JEV_URL", sparkBase)
	t.Setenv("ARANEA_JEV_MODEL", "convaiinnovations/laya:multilingual")
	t.Setenv("ARANEA_JEV_EPOCH", "spark:laya-multilingual:v1")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	lg := loggateway.NewNoop()

	// Real isolated PG18 schema (SetupTestPG drops schema cleanly on test exit).
	client, rawDB := testhelper.SetupTestPG(t)
	if err := data.EnsureSessionMemorySchema(ctx, client, data.DialectPostgres, lg); err != nil {
		t.Fatalf("ensure session memory schema: %v", err)
	}
	// Ensure decision_records table exists for JEV shadow harvesting E2E.
	if err := client.Schema.Create(ctx); err != nil {
		t.Fatalf("ent schema create: %v", err)
	}
	d := &data.Data{}
	d.SetEntClientForTest(client, rawDB, lg)

	// Real DGX Spark BGE-M3 embedder + BGE-Reranker-v2-M3!
	embedder := knowledge.NewMultiProviderEmbedder(knowledge.ProviderOpenAI, sparkBase, "offline-spark", "BAAI/bge-m3", 1024, lg)
	reranker := knowledge.NewMemoryReranker(lg)
	if reranker == nil {
		t.Fatal("expected live InfinityReranker from KRATOS_MEMORY_RERANKER=infinity")
	}
	vecUC := biz.NewMemoryUsecase(noopVectorTableRepo{}, liveSparkEmbedAdapter{e: embedder})
	indexSync := data.NewMemoryFactIndexSync(vecUC, d, lg)
	l3Recall := biz.NewMemoryL3RecallUsecase(data.NewSessionL3RecallStore(d, nil), data.NewL3ScoredRecallAdapter(d), vecUC, lg)
	pipeline := biz.NewFactWritePipeline(biz.FactWritePipelineDeps{
		Searcher:  data.NewMemoryConflictNeighborSearcher(d),
		Reader:    data.NewL3FactReaderForUser(d),
		Writer:    data.NewL3FactWriterAdapter(d, nil),
		Access:    data.NewL3FactAccessCounter(d),
		ActionLog: data.NewMemoryActionLogWriter(d),
		Embedder:  vecUC,
		LG:        lg,
	})

	// ── 1. TEXT MEMORY E2E (Write → Spark BGE-M3 1024d → Cross-lingual Recall + Epoch) ──
	t.Run("1_TextMemory_LiveSparkEmbedAndCrossLingualRecall", func(t *testing.T) {
		res := pipeline.Apply(ctx, []biz.FactWriteCandidate{{
			Statement:       "用户要求所有实时金融行情价格必须使用等宽字体与红涨绿跌配色",
			DetailsMarkdown: "Financial UI rule: monospace tabular-nums + red up / green down.",
			FactKind:        "preference",
			Confidence:      0.92,
			Importance:      0.88,
			ScopeType:       "agent",
			ScopeID:         "e2e-agent-text",
			UserID:          "e2e-user-1",
			AgentID:         "e2e-agent-text",
			SourceKind:      "auto_memory",
			MetadataJSON:    `{"schema_version":1,"modality":"text","domain":"text"}`,
		}})
		if res.Added != 1 || len(res.FactRows) != 1 {
			t.Fatalf("expected 1 text fact added, got %+v", res)
		}
		if err := indexSync.SyncFactIndexFromRow(ctx, res.FactRows[0]); err != nil {
			t.Fatalf("SyncFactIndexFromRow on live Spark bge-m3: %v", err)
		}
		// Verify embedder_epoch stamped in Postgres.
		var epoch, embStatus string
		var embDim int
		if err := rawDB.QueryRowContext(ctx, `SELECT embedder_epoch, embedding_status, embedding_dim FROM memory_facts WHERE scope_id='e2e-agent-text'`).Scan(&epoch, &embStatus, &embDim); err != nil {
			t.Fatalf("query text fact: %v", err)
		}
		if epoch != "spark:bge-m3:1024:v1" || embStatus != "fresh" || embDim != 1024 {
			t.Fatalf("unexpected embedding state: epoch=%q status=%q dim=%d", epoch, embStatus, embDim)
		}
		// Pure cross-lingual English query against Chinese fact -> proves real Spark BGE-M3 dense vector recall!
		hits, err := l3Recall.RecallFacts(ctx, biz.L3RecallQuery{
			ScopeType: "agent",
			ScopeID:   "e2e-agent-text",
			UserID:    "e2e-user-1",
			Query:     "real-time stock price monospace font red up green down color scheme",
			Limit:     5,
			MinScore:  0.30,
		})
		if err != nil {
			t.Fatalf("RecallL3Facts: %v", err)
		}
		if len(hits) == 0 {
			t.Fatal("expected cross-lingual EN->ZH hit via live Spark BGE-M3, got 0 hits")
		}
		var m map[string]any
		_ = json.Unmarshal(hits[0], &m)
		t.Logf("[TEXT E2E PASS] epoch=%s dim=%d statement=%q scores=%v", epoch, embDim, m["statement"], m["scores"])
	})

	// ── 2. CODING MEMORY E2E (RecordTaskOutcome + Spark BGE-M3 + Repo Isolation) ──
	t.Run("2_CodingMemory_LiveSparkWriteRecallAndRepoIsolation", func(t *testing.T) {
		codingUC := biz.NewCodingMemoryUsecase(pipeline, l3Recall, indexSync, lg)
		wRes, err := codingUC.RecordTaskOutcome(ctx, biz.CodingTaskOutcome{
			Repo:         "E:/teamwork/aranea-agents",
			TaskType:     "bug_fix",
			Prompt:       "Fix pgvector cross-tenant vector starvation",
			Summary:      "Added FilteredVectorStore.SearchFiltered filtering by user_id before top-K to prevent tenant eviction.",
			RootCause:    "Global HNSW top-K ran before user_id filter, returning 0 hits for small tenants.",
			ErrorOutput:  "tenant recall empty under multi-tenant load",
			ChangedFiles: []string{"internal/data/pgvector_store.go", "internal/data/memory_l3_recall.go"},
			Symbols:      []string{"SearchFiltered", "RecallL3Facts"},
			TestOutput:   "ok  \taranea-agents/internal/data\t0.842s\nPASS\n",
			ScopeType:    "agent",
			ScopeID:      "e2e-agent-code",
			UserID:       "e2e-user-1",
			AgentID:      "e2e-agent-code",
		})
		if err != nil {
			t.Fatalf("RecordTaskOutcome: %v", err)
		}
		if wRes.Added != 1 {
			t.Fatalf("expected 1 verified code_fix added, got %+v", wRes)
		}
		// Same repo recall -> MUST return <coding_memory> block.
		sameRes, err := codingUC.RecallTaskCue(ctx, biz.CodingTaskRecallInput{
			Request: biz.CodingRecallRequest{
				Repo:    "aranea-agents",
				Prompt:  "pgvector multi-tenant user_id filter starvation SearchFiltered",
				Symbols: []string{"SearchFiltered"},
			},
			ScopeType: "agent",
			ScopeID:   "e2e-agent-code",
			UserID:    "e2e-user-1",
			Limit:     5,
			MinScore:  0.20,
		})
		if err != nil {
			t.Fatalf("RecallTaskCue same repo: %v", err)
		}
		if !strings.Contains(sameRes.Cue, "<coding_memory>") || !strings.Contains(sameRes.Cue, "SearchFiltered") {
			t.Fatalf("expected <coding_memory> hit for aranea-agents, got cue=%q hits=%d", sameRes.Cue, len(sameRes.Hits))
		}
		// Different repo recall -> MUST be strictly isolated!
		otherRes, err := codingUC.RecallTaskCue(ctx, biz.CodingTaskRecallInput{
			Request: biz.CodingRecallRequest{
				Repo:   "other-unrelated-repo",
				Prompt: "pgvector multi-tenant SearchFiltered",
			},
			ScopeType: "agent",
			ScopeID:   "e2e-agent-code",
			UserID:    "e2e-user-1",
			Limit:     5,
			MinScore:  0.20,
		})
		if err != nil {
			t.Fatalf("RecallTaskCue other repo: %v", err)
		}
		if len(otherRes.Hits) != 0 || otherRes.Cue != "" {
			t.Fatalf("repo isolation violated! got %d hits for other-unrelated-repo", len(otherRes.Hits))
		}
		t.Logf("[CODE E2E PASS] same_repo_hits=%d other_repo_hits=0 cue_preview=%q", len(sameRes.Hits), sameRes.Cue[:min(140, len(sameRes.Cue))])
	})

	// ── 3. MULTIMODAL & CROSS-MODAL E2E (PG SHA-256 Cache + Live Spark SigLIP2 + CrossModalRerank) ──
	t.Run("3_MultimodalMemory_LiveSparkSigLIP2AndCrossModalRerank", func(t *testing.T) {
		cacheRepo := data.NewMediaCaptionCacheRepo(d)
		if err := cacheRepo.PutMediaCaption(ctx, "sha256-e2e-red-png", biz.MediaCaptionResult{
			Caption: "A bright crimson red alert square screenshot showing HTTP 502 error",
			OCRText: "HTTP 502 Bad Gateway",
			Model:   "vision_extractor",
			Version: 1,
		}); err != nil {
			t.Fatalf("PutMediaCaption: %v", err)
		}
		gotCap, hit, err := cacheRepo.GetMediaCaption(ctx, "sha256-e2e-red-png")
		if err != nil || !hit || !strings.Contains(gotCap.OCRText, "502") {
			t.Fatalf("PG SHA-256 caption cache roundtrip failed: hit=%v err=%v got=%+v", hit, err, gotCap)
		}

		cmEmbed := knowledge.NewHTTPCrossModalEmbedderFromEnv()
		if cmEmbed == nil {
			t.Fatal("expected HTTPCrossModalEmbedder from env")
		}
		cmStore := data.NewCrossModalVectorStore(d, cmEmbed.CrossModalModelID(), lg)
		cmRerank := knowledge.NewHTTPCrossModalRerankerFromEnv()
		redPNG := makeSolidPNGBytes(t, 235, 25, 25)
		bluePNG := makeSolidPNGBytes(t, 25, 75, 235)
		if cmRerank != nil {
			cmRerank.WithArtifactLoader(func(_ context.Context, artifactID string, _ int) (string, []byte, error) {
				if artifactID == "art-red" {
					return "image/png", redPNG, nil
				}
				return "image/png", bluePNG, nil
			})
		}
		cmUC := biz.NewCrossModalRecallUsecase(cmEmbed, cmStore)
		if cmRerank != nil {
			cmUC.WithVisualReranker(cmRerank)
		}

		if err := cmUC.IndexVisualFact(ctx, "vfact-red", "e2e-user-1", "e2e-agent-mm", "art-red", "bright crimson red square alert", redPNG, "image/png"); err != nil {
			t.Fatalf("IndexVisualFact red on live Spark SigLIP2: %v", err)
		}
		if err := cmUC.IndexVisualFact(ctx, "vfact-blue", "e2e-user-1", "e2e-agent-mm", "art-blue", "calm ocean blue square", bluePNG, "image/png"); err != nil {
			t.Fatalf("IndexVisualFact blue on live Spark SigLIP2: %v", err)
		}
		cue, hits, err := cmUC.SearchDualTrack(ctx, biz.DualTrackVisualRecallRequest{
			UserID:         "e2e-user-1",
			AgentID:        "e2e-agent-mm",
			QueryText:      "a bright crimson red square",
			SupportsVision: true,
			TopK:           2,
			MaxImages:      2,
			MaxRunes:       1200,
		})
		if err != nil {
			t.Fatalf("SearchDualTrack: %v", err)
		}
		if len(hits) == 0 || len(cue.ArtifactIDs) == 0 || cue.ArtifactIDs[0] != "art-red" {
			t.Fatalf("expected art-red ranked #1 via live Spark SigLIP2 + CrossModalRerank, got artifacts=%v hits=%+v", cue.ArtifactIDs, hits)
		}
		t.Logf("[MULTIMODAL E2E PASS] pg_cache_hit=true top_artifact=%s kept_hits=%d (blue noise filtered or ranked below red)", cue.ArtifactIDs[0], len(hits))
	})

	// ── 4. JEV SYSTEM-ONE E2E (Live Spark /v1/systemone + Shadow PG Write + Harvest + Calibrate) ──
	t.Run("4_JEV_LiveSparkSystemOneShadowHarvestAndCalibrate", func(t *testing.T) {
		dec := decide.DeciderFromEnv(lg)
		if dec == nil {
			t.Fatal("expected HTTPDecider from ARANEA_JEV_URL")
		}
		outbox := decision.NewOutboxCollector(data.NewDecisionRepoFromData(d), lg)
		outbox.Start(ctx)
		rec := decide.NewRecorder(outbox, lg)
		if !rec.Enabled() {
			t.Fatal("expected shadow Recorder enabled under ARANEA_MEM_SHADOW=on")
		}
		rec.Emit(ctx, decide.ShadowEvent{
			CorrelationID: "e2e-live-jev-001",
			QuestionID:    "route_mode",
			State: map[string]any{
				"user_message":  "上次我们讨论的 pgvector 多租户隔离方案是怎样的？",
				"lexical_modes": []string{"code"},
				"chitchat_gate": false,
			},
			Incumbent: decide.Incumbent{
				Key:     "direct_lookup",
				Scores:  map[string]float64{"direct_lookup": 0.7},
				Method:  "prod_lexical",
				Matched: true,
			},
			SessionID:   "e2e-sess-1",
			UserID:      "e2e-user-1",
			WorkspaceID: "ws-e2e",
		})
		// Flush async shadow worker + outbox collector cleanly into PG18 decision_records.
		if err := rec.Flush(ctx); err != nil {
			t.Fatalf("rec.Flush: %v", err)
		}
		rec.Close()
		outbox.Stop()

		// Read back from real PG18 decision_records!
		rows, err := rawDB.QueryContext(ctx, `SELECT category, outcome, reasoning, metadata FROM decision_records WHERE category IN ('memory_shadow','jev_shadow')`)
		if err != nil {
			t.Fatalf("query decision_records: %v", err)
		}
		defer rows.Close()
		var recs []decision.Record
		for rows.Next() {
			var cat, outcome, reasoning, metaRaw string
			if err := rows.Scan(&cat, &outcome, &reasoning, &metaRaw); err != nil {
				t.Fatalf("scan decision_records: %v", err)
			}
			meta := map[string]any{}
			_ = json.Unmarshal([]byte(metaRaw), &meta)
			recs = append(recs, decision.Record{
				Category:  decision.Category(cat),
				Outcome:   outcome,
				Reasoning: reasoning,
				Metadata:  meta,
			})
		}
		if len(recs) == 0 {
			t.Fatal("expected >=1 memory_shadow record persisted in PG18 decision_records")
		}
		// Verify Spark /v1/systemone actually answered and stamped epoch inside metadata["shadow"]["jev"]!
		shadowBlock, _ := recs[0].Metadata["shadow"].(map[string]any)
		jevBlock, _ := shadowBlock["jev"].(map[string]any)
		jevProbs, _ := jevBlock["probabilities"].(map[string]any)
		if jevBlock == nil || len(jevProbs) == 0 || jevBlock["epoch"] != "spark:laya-multilingual:v1" {
			t.Fatalf("expected live Spark JEV answer inside memory_shadow metadata.shadow.jev, got %+v", recs[0].Metadata)
		}
		harvested, stats := decide.HarvestFromShadowRecords(recs)
		if stats.HarvestedRows != 1 || len(harvested) != 1 {
			t.Fatalf("expected 1 harvested row, got stats=%+v", stats)
		}
		// Also verify calibration pipeline produces valid temperatures.
		temps, reports := decide.FitBucketTemperatures([]decide.CalibrationSample{
			{QuestionType: "choice", OptionCount: 7, Probabilities: map[string]float64{"direct_lookup": 0.85, "no_recall": 0.15}, GoldKey: "direct_lookup"},
			{QuestionType: "choice", OptionCount: 7, Probabilities: map[string]float64{"direct_lookup": 0.90, "no_recall": 0.10}, GoldKey: "no_recall"},
		})
		if temps["choice:6-10"] <= 0 {
			t.Fatalf("expected positive fitted temperature, got temps=%+v reports=%+v", temps, reports)
		}
		t.Logf("[JEV E2E PASS] shadow_rows=%d jev_epoch=%v jev_latency_ms=%v jev_probs_count=%d harvested=%d fitted_T=%.2f raw_ece=%.3f cal_ece=%.3f",
			len(recs), jevBlock["epoch"], jevBlock["latency_ms"], len(jevProbs), stats.HarvestedRows, temps["choice:6-10"], reports["choice:6-10"].RawECE, reports["choice:6-10"].CalibratedECE)
	})
}
