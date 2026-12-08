package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
)

type stubDualTrackStore struct {
	items []biz.EvalMemoryItem
}

func (s *stubDualTrackStore) AddMessages(_ context.Context, _, _ string, msgs []biz.EvalMessage) (int, error) {
	for i, m := range msgs {
		s.items = append(s.items, biz.EvalMemoryItem{
			ID:        m.MessageID,
			Content:   m.Content,
			Score:     0.9 - float64(i)*0.05,
			Timestamp: m.Timestamp,
			CreatedAt: m.Timestamp,
			Media:     m.Parts,
		})
	}
	return len(msgs), nil
}

func (s *stubDualTrackStore) SearchMemories(_ context.Context, _, _ string, _ int32, _ ...string) ([]biz.EvalMemoryItem, error) {
	return append([]biz.EvalMemoryItem(nil), s.items...), nil
}

type stubCrossModalEmbedder struct{}

func (stubCrossModalEmbedder) EmbedCrossModalText(_ context.Context, text string) ([]float32, error) {
	if strings.Contains(strings.ToLower(text), "chart") || strings.Contains(text, "图表") {
		return []float32{1, 0, 0}, nil
	}
	return []float32{0, 1, 0}, nil
}

func (stubCrossModalEmbedder) EmbedCrossModalImage(_ context.Context, imgBytes []byte, _ string) ([]float32, error) {
	if bytes.Contains(imgBytes, []byte("CHART")) {
		return []float32{1, 0, 0}, nil
	}
	return []float32{0, 1, 0}, nil
}

func (stubCrossModalEmbedder) CrossModalModelID() string { return "siglip2-stub" }

func TestDualTrackMultimodalSearchReturnsOriginalImagesAndCrossModalHits(t *testing.T) {
	mediaDir := t.TempDir()
	t.Setenv("EVAL_MEDIA_DIR", mediaDir)
	t.Setenv("EVAL_MEDIA_RETURN_IMAGES", "true")
	t.Setenv("EVAL_MEDIA_MAX_RETURN_IMAGES", "2")

	store := &stubDualTrackStore{}
	srv := newEvalServer(store, "tok", loggateway.NewNoop())
	srv.crossModal = newEvalCrossModalIndex(stubCrossModalEmbedder{}, loggateway.NewNoop())
	h := srv.routes()

	pngBytes := []byte("\x89PNG\r\n\x1a\nCHART_REVENUE_Q3")
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

	addBody, _ := json.Marshal(map[string]any{
		"request_id": "req-mm-1",
		"user_id":    "u-mm",
		"session_id": "s-1",
		"messages": []map[string]any{{
			"role":      "user",
			"timestamp": "2026-11-30T10:00:00Z",
			"content": []map[string]any{
				{"type": "text", "text": "Q3 revenue dashboard screenshot"},
				{"type": "image_url", "image_url": map[string]any{"url": dataURI}},
			},
		}},
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/memory/add", bytes.NewReader(addBody))
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("add status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Text-to-image Search should return ContentPart[] with both text and original image_url.
	searchBody, _ := json.Marshal(map[string]any{
		"user_id": "u-mm",
		"query":   "show me the Q3 chart",
		"top_k":   5,
	})
	sreq := httptest.NewRequest(http.MethodPost, "/v1/memory/search", bytes.NewReader(searchBody))
	sreq.Header.Set("Authorization", "Bearer tok")
	srec := httptest.NewRecorder()
	h.ServeHTTP(srec, sreq)
	if srec.Code != http.StatusOK {
		t.Fatalf("search status=%d body=%s", srec.Code, srec.Body.String())
	}

	var parsed struct {
		Data []struct {
			ID      string          `json:"id"`
			Content json.RawMessage `json:"content"`
		} `json:"data"`
	}
	if err := json.Unmarshal(srec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("unmarshal search response: %v", err)
	}
	if len(parsed.Data) == 0 {
		t.Fatalf("expected non-empty multimodal search hits")
	}
	var parts []wireContentPart
	if err := json.Unmarshal(parsed.Data[0].Content, &parts); err != nil {
		t.Fatalf("expected ContentPart[] array when EVAL_MEDIA_RETURN_IMAGES=true, got: %s", string(parsed.Data[0].Content))
	}
	hasText, hasImg := false, false
	for _, p := range parts {
		if p.Type == "text" && strings.Contains(p.Text, "Q3 revenue") {
			hasText = true
		}
		if p.Type == "image_url" && p.ImageURL != nil && p.ImageURL.URL == dataURI {
			hasImg = true
		}
	}
	if !hasText || !hasImg {
		t.Fatalf("expected both text and original image_url in dual-track response, got parts=%+v", parts)
	}

	// Image-only Search (no VLM captioner!) must work via SigLIP2 cross-modal index.
	imgQueryBody, _ := json.Marshal(map[string]any{
		"user_id": "u-mm",
		"query": []map[string]any{
			{"type": "image_url", "image_url": map[string]any{"url": dataURI}},
		},
		"top_k": 3,
	})
	iqReq := httptest.NewRequest(http.MethodPost, "/v1/memory/search", bytes.NewReader(imgQueryBody))
	iqReq.Header.Set("Authorization", "Bearer tok")
	iqRec := httptest.NewRecorder()
	h.ServeHTTP(iqRec, iqReq)
	if iqRec.Code != http.StatusOK {
		t.Fatalf("image-only search status=%d body=%s", iqRec.Code, iqRec.Body.String())
	}
	if !strings.Contains(iqRec.Body.String(), dataURI) {
		t.Fatalf("expected image-only cross-modal search to return original image_url")
	}
}

func TestDefaultSearchRemainsPlainStringWhenReturnImagesOff(t *testing.T) {
	mediaDir := t.TempDir()
	t.Setenv("EVAL_MEDIA_DIR", mediaDir)
	t.Setenv("EVAL_MEDIA_RETURN_IMAGES", "")

	store := &stubDualTrackStore{}
	srv := newEvalServer(store, "tok", loggateway.NewNoop())
	h := srv.routes()

	pngBytes := []byte("\x89PNG\r\n\x1a\nPLAIN_MODE")
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	addBody, _ := json.Marshal(map[string]any{
		"request_id": "req-plain-1",
		"user_id":    "u-plain",
		"messages": []map[string]any{{
			"role": "user",
			"content": []map[string]any{
				{"type": "text", "text": "hello plain"},
				{"type": "image_url", "image_url": map[string]any{"url": dataURI}},
			},
		}},
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/memory/add", bytes.NewReader(addBody))
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("add status=%d", rec.Code)
	}

	searchBody, _ := json.Marshal(map[string]any{"user_id": "u-plain", "query": "hello", "top_k": 5})
	sreq := httptest.NewRequest(http.MethodPost, "/v1/memory/search", bytes.NewReader(searchBody))
	sreq.Header.Set("Authorization", "Bearer tok")
	srec := httptest.NewRecorder()
	h.ServeHTTP(srec, sreq)
	if srec.Code != http.StatusOK {
		t.Fatalf("search status=%d", srec.Code)
	}
	var resp searchResponse
	if err := json.Unmarshal(srec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("expected plain-string EvalMemoryItem JSON when EVAL_MEDIA_RETURN_IMAGES is off: %v", err)
	}
	if len(resp.Data) != 1 || resp.Data[0].Content != "hello plain" {
		t.Fatalf("unexpected plain response: %+v", resp.Data)
	}
}

type countingCrossModalEmbedder struct {
	stubCrossModalEmbedder
	imgCalls int
}

func (c *countingCrossModalEmbedder) EmbedCrossModalImage(ctx context.Context, imgBytes []byte, mime string) ([]float32, error) {
	c.imgCalls++
	return c.stubCrossModalEmbedder.EmbedCrossModalImage(ctx, imgBytes, mime)
}

func TestEvalCrossModalIndex_DedupsReplayAndBoundsUsers(t *testing.T) {
	emb := &countingCrossModalEmbedder{}
	idx := newEvalCrossModalIndex(emb, loggateway.NewNoop())
	idx.maxUsers = 2

	png := []byte("\x89PNG\r\n\x1a\nCHART_REPLAY")
	sha := sha256Hex(png)
	if !idx.IndexImage(context.Background(), "u1", "id1", sha, "image/png", "chart", "2026-12-06T00:00:00Z", png) {
		t.Fatal("first index should succeed")
	}
	if !idx.IndexImage(context.Background(), "u1", "id1-replay", sha, "image/png", "chart", "2026-12-06T00:00:00Z", png) {
		t.Fatal("replay index should return true")
	}
	if emb.imgCalls != 1 {
		t.Fatalf("expected replay to skip duplicate remote embed call, got imgCalls=%d", emb.imgCalls)
	}

	// Eviction bound: adding u2 and u3 with maxUsers=2 must evict u1.
	idx.IndexImage(context.Background(), "u2", "id2", sha, "image/png", "chart2", "2026-12-06T00:00:00Z", png)
	idx.IndexImage(context.Background(), "u3", "id3", sha, "image/png", "chart3", "2026-12-06T00:00:00Z", png)
	idx.mu.RLock()
	_, u1Still := idx.byUser["u1"]
	totalUsers := len(idx.byUser)
	idx.mu.RUnlock()
	if u1Still || totalUsers != 2 {
		t.Fatalf("expected maxUsers=2 eviction of u1, got totalUsers=%d u1Still=%v", totalUsers, u1Still)
	}
}

func TestEvalMediaSHAIndex_ColdRestartScanAndNegativeCache(t *testing.T) {
	dir := t.TempDir()
	raw := []byte("\x89PNG\r\n\x1a\nCOLD_RESTART_IMG")
	if _, err := saveEvalMediaPart(dir, "u-cold", "req1", 0, 0, "image/png", raw); err != nil {
		t.Fatalf("saveEvalMediaPart: %v", err)
	}
	// Fresh index simulates server restart (empty in-memory map).
	idx := newEvalMediaSHAIndex()
	got, mime, err := idx.Load(dir, "u-cold", sha256Hex(raw), "", 1<<20)
	if err != nil || !bytes.Equal(got, raw) || mime != "image/png" {
		t.Fatalf("cold restart load failed: err=%v mime=%q len=%d", err, mime, len(got))
	}
	idx.mu.RLock()
	scanned := idx.scannedUsers["u-cold"]
	idx.mu.RUnlock()
	if !scanned {
		t.Fatalf("expected user directory marked scanned after cold load")
	}
	// Missing SHA must hit negative cache and return ErrNotExist cleanly.
	missing := strings.Repeat("f", 64)
	if _, _, err := idx.Load(dir, "u-cold", missing, "image/png", 1<<20); err == nil {
		t.Fatalf("expected ErrNotExist for missing sha")
	}
}

func TestHandleAdd_ImageOnlyWithCrossModalReportsStoredCount(t *testing.T) {
	t.Setenv("EVAL_MEDIA_DIR", "")
	store := &stubDualTrackStore{}
	srv := newEvalServer(store, "tok", loggateway.NewNoop())
	srv.crossModal = newEvalCrossModalIndex(&countingCrossModalEmbedder{}, loggateway.NewNoop())
	h := srv.routes()

	pngBytes := []byte("\x89PNG\r\n\x1a\nCHART_ONLY")
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	body, _ := json.Marshal(map[string]any{
		"request_id": "req-img-only",
		"user_id":    "u-img-only",
		"messages": []map[string]any{{
			"role": "user",
			"content": []map[string]any{
				{"type": "image_url", "image_url": map[string]any{"url": dataURI}},
			},
		}},
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/memory/add", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp addResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Stored != 1 {
		t.Fatalf("expected Stored=1 when cross-modal indexed image-only batch, got %+v", resp)
	}
}
