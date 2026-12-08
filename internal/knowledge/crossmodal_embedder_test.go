package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPCrossModalEmbedder_TextAndImageDataURI(t *testing.T) {
	var seenTypes []string
	var seenImageURI string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req crossModalEmbedReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(req.Inputs) != 1 {
			t.Fatalf("want 1 input, got %d", len(req.Inputs))
		}
		seenTypes = append(seenTypes, req.Inputs[0].Type)
		if req.Inputs[0].Type == "image_url" {
			seenImageURI = req.Inputs[0].ImageURL
		}
		_ = json.NewEncoder(w).Encode(crossModalEmbedResp{
			Data: []struct {
				Embedding []float32 `json:"embedding"`
			}{{Embedding: []float32{0.5, 0.5, 0.5, 0.5}}},
		})
	}))
	defer srv.Close()

	emb := NewHTTPCrossModalEmbedder(srv.URL, "google/siglip2-base-patch16-384", 5*time.Second)
	emb.client = srv.Client()

	tv, err := emb.EmbedCrossModalText(context.Background(), "red error banner")
	if err != nil || len(tv) != 4 {
		t.Fatalf("text embed failed: len=%d err=%v", len(tv), err)
	}
	iv, err := emb.EmbedCrossModalImage(context.Background(), []byte{0x89, 0x50, 0x4E, 0x47}, "image/png")
	if err != nil || len(iv) != 4 {
		t.Fatalf("image embed failed: len=%d err=%v", len(iv), err)
	}
	if len(seenTypes) != 2 || seenTypes[0] != "text" || seenTypes[1] != "image_url" {
		t.Fatalf("unexpected input types: %v", seenTypes)
	}
	if !strings.HasPrefix(seenImageURI, "data:image/png;base64,") {
		t.Fatalf("expected inline data URI, got %q", seenImageURI)
	}
}
