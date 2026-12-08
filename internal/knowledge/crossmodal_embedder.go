package knowledge

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/outboundguard"
)

const (
	envCrossModalEmbedURL    = "ARANEA_CROSSMODAL_EMBED_URL"
	envCrossModalEmbedModel  = "ARANEA_CROSSMODAL_EMBED_MODEL"
	envCrossModalRerankURL   = "ARANEA_CROSSMODAL_RERANK_URL"
	envCrossModalRerankModel = "ARANEA_CROSSMODAL_RERANK_MODEL"
	envAudioTranscribeURL    = "ARANEA_AUDIO_TRANSCRIBE_URL"
	defaultCrossModalModel   = "google/siglip2-base-patch16-384"
	defaultCrossModalRerank  = "Qwen/Qwen3-VL-Reranker-2B"
	defaultCrossModalTimout  = 10 * time.Second
	maxRerankImageBytes      = 4 << 20
)

// HTTPCrossModalEmbedder calls an offline cross-modal embedding endpoint
// (e.g. DGX Spark aranea-memory-hub at http://192.168.1.79:8101/v1/crossmodal/embeddings)
// supporting both text and inline base64 images in one shared vector space.
type HTTPCrossModalEmbedder struct {
	endpoint string
	model    string
	client   *http.Client
}

var _ biz.CrossModalEmbedder = (*HTTPCrossModalEmbedder)(nil)
var _ biz.VisualPatchEmbedder = (*HTTPCrossModalEmbedder)(nil)

// NewHTTPCrossModalEmbedder builds a client for an explicit endpoint URL.
func NewHTTPCrossModalEmbedder(endpoint, model string, timeout time.Duration) *HTTPCrossModalEmbedder {
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		return nil
	}
	if !strings.HasSuffix(ep, "/embeddings") {
		ep = strings.TrimRight(ep, "/") + "/v1/crossmodal/embeddings"
	}
	if strings.TrimSpace(model) == "" {
		model = defaultCrossModalModel
	}
	if timeout <= 0 {
		timeout = defaultCrossModalTimout
	}
	return &HTTPCrossModalEmbedder{
		endpoint: ep,
		model:    strings.TrimSpace(model),
		client:   outboundguard.NewClient(timeout),
	}
}

// NewHTTPCrossModalEmbedderFromEnv constructs a client when
// ARANEA_CROSSMODAL_EMBED_URL is set, or nil otherwise.
func NewHTTPCrossModalEmbedderFromEnv() *HTTPCrossModalEmbedder {
	return NewHTTPCrossModalEmbedder(
		os.Getenv(envCrossModalEmbedURL),
		os.Getenv(envCrossModalEmbedModel),
		defaultCrossModalTimout,
	)
}

func (e *HTTPCrossModalEmbedder) CrossModalModelID() string {
	if e == nil {
		return ""
	}
	return e.model
}

type crossModalEmbedReq struct {
	Model  string            `json:"model"`
	Inputs []crossModalInput `json:"inputs"`
}

type crossModalInput struct {
	Type     string `json:"type"` // "text" | "image_url"
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
}

type crossModalEmbedResp struct {
	Data []struct {
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

func (e *HTTPCrossModalEmbedder) EmbedCrossModalText(ctx context.Context, text string) ([]float32, error) {
	q := strings.TrimSpace(text)
	if e == nil || q == "" {
		return nil, nil
	}
	return e.callSingle(ctx, crossModalInput{Type: "text", Text: q})
}

func (e *HTTPCrossModalEmbedder) EmbedCrossModalImage(ctx context.Context, imgBytes []byte, mime string) ([]float32, error) {
	if e == nil || len(imgBytes) == 0 {
		return nil, nil
	}
	m := strings.ToLower(strings.TrimSpace(mime))
	if m == "" {
		m = "image/png"
	}
	dataURI := "data:" + m + ";base64," + base64.StdEncoding.EncodeToString(imgBytes)
	return e.callSingle(ctx, crossModalInput{Type: "image_url", ImageURL: dataURI})
}

func (e *HTTPCrossModalEmbedder) callSingle(ctx context.Context, item crossModalInput) ([]float32, error) {
	body, err := json.Marshal(crossModalEmbedReq{
		Model:  e.model,
		Inputs: []crossModalInput{item},
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("crossmodal embed status %d: %s", resp.StatusCode, string(raw))
	}
	var parsed crossModalEmbedResp
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Data) == 0 || len(parsed.Data[0].Embedding) == 0 {
		return nil, fmt.Errorf("crossmodal embed returned empty vector")
	}
	return parsed.Data[0].Embedding, nil
}

type crossModalPatchReq struct {
	Model      string            `json:"model"`
	Inputs     []crossModalInput `json:"inputs"`
	MaxPatches int               `json:"max_patches,omitempty"`
}

type crossModalPatchResp struct {
	Data []struct {
		Bits []string `json:"bits"`
	} `json:"data"`
}

func (e *HTTPCrossModalEmbedder) patchesEndpoint() string {
	if strings.HasSuffix(e.endpoint, "/v1/crossmodal/embeddings") {
		return strings.TrimSuffix(e.endpoint, "/embeddings") + "/patches"
	}
	return strings.TrimRight(e.endpoint, "/") + "/patches"
}

// EmbedVisualPatches requests binary-quantized multi-vector visual patches from
// DGX Spark /v1/crossmodal/patches for PG-native MaxSim indexing.
func (e *HTTPCrossModalEmbedder) EmbedVisualPatches(ctx context.Context, imgBytes []byte, mime string) ([]string, error) {
	if e == nil || len(imgBytes) == 0 {
		return nil, nil
	}
	m := strings.ToLower(strings.TrimSpace(mime))
	if m == "" {
		m = "image/png"
	}
	dataURI := "data:" + m + ";base64," + base64.StdEncoding.EncodeToString(imgBytes)
	return e.callPatches(ctx, crossModalInput{Type: "image_url", ImageURL: dataURI})
}

// EmbedTextPatches requests binary-quantized text token bitstrings for PG MaxSim queries.
func (e *HTTPCrossModalEmbedder) EmbedTextPatches(ctx context.Context, text string) ([]string, error) {
	q := strings.TrimSpace(text)
	if e == nil || q == "" {
		return nil, nil
	}
	return e.callPatches(ctx, crossModalInput{Type: "text", Text: q})
}

func (e *HTTPCrossModalEmbedder) callPatches(ctx context.Context, item crossModalInput) ([]string, error) {
	body, err := json.Marshal(crossModalPatchReq{
		Model:      e.model,
		Inputs:     []crossModalInput{item},
		MaxPatches: 64,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.patchesEndpoint(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("crossmodal patches status %d: %s", resp.StatusCode, string(raw))
	}
	var parsed crossModalPatchResp
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Data) == 0 {
		return nil, nil
	}
	return parsed.Data[0].Bits, nil
}

// RerankArtifactLoader fetches original binary bytes for a candidate image artifact
// so stage-2 multimodal reranking scores actual pixels instead of captions alone.
type RerankArtifactLoader func(ctx context.Context, artifactID string, version int) (mime string, data []byte, err error)

// HTTPCrossModalReranker calls a stage-2 multimodal reranker endpoint
// (Qwen3-VL-Reranker / hybrid pixel+text fusion hosted on DGX Spark /v1/crossmodal/rerank)
// implementing biz.CrossModalReranker with fail-open degradation.
type HTTPCrossModalReranker struct {
	endpoint       string
	model          string
	client         *http.Client
	artifactLoader RerankArtifactLoader
}

var _ biz.CrossModalReranker = (*HTTPCrossModalReranker)(nil)

// WithArtifactLoader binds an artifact loader so candidate hits transmit real
// base64 image pixels alongside captions to /v1/crossmodal/rerank (V2 Wave C).
func (r *HTTPCrossModalReranker) WithArtifactLoader(loader RerankArtifactLoader) *HTTPCrossModalReranker {
	if r != nil {
		r.artifactLoader = loader
	}
	return r
}

// NewHTTPCrossModalReranker builds a stage-2 visual reranker client.
func NewHTTPCrossModalReranker(endpoint, model string, timeout time.Duration) *HTTPCrossModalReranker {
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		return nil
	}
	if !strings.HasSuffix(ep, "/rerank") {
		ep = strings.TrimRight(ep, "/") + "/v1/crossmodal/rerank"
	}
	if strings.TrimSpace(model) == "" {
		model = defaultCrossModalRerank
	}
	if timeout <= 0 {
		timeout = defaultCrossModalTimout
	}
	return &HTTPCrossModalReranker{
		endpoint: ep,
		model:    strings.TrimSpace(model),
		client:   outboundguard.NewClient(timeout),
	}
}

// NewHTTPCrossModalRerankerFromEnv constructs a reranker when ARANEA_CROSSMODAL_RERANK_URL is set.
func NewHTTPCrossModalRerankerFromEnv() *HTTPCrossModalReranker {
	return NewHTTPCrossModalReranker(
		os.Getenv(envCrossModalRerankURL),
		os.Getenv(envCrossModalRerankModel),
		defaultCrossModalTimout,
	)
}

type crossModalRerankReq struct {
	Model     string                   `json:"model"`
	Query     crossModalInput          `json:"query"`
	Documents []crossModalRerankDocReq `json:"documents"`
}

type crossModalRerankDocReq struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	ImageURL string `json:"image_url,omitempty"`
}

type crossModalRerankResp struct {
	Results []struct {
		Index int     `json:"index"`
		Score float64 `json:"score"`
	} `json:"results"`
}

func (r *HTTPCrossModalReranker) RerankMultimodalHits(
	ctx context.Context,
	queryText string,
	queryImage []byte,
	queryImageMime string,
	hits []biz.MultimodalMemoryHit,
) ([]biz.MultimodalMemoryHit, error) {
	if r == nil || len(hits) <= 1 {
		return hits, nil
	}
	var qInput crossModalInput
	if len(queryImage) > 0 {
		m := strings.ToLower(strings.TrimSpace(queryImageMime))
		if m == "" {
			m = "image/png"
		}
		qInput = crossModalInput{
			Type:     "image_url",
			ImageURL: "data:" + m + ";base64," + base64.StdEncoding.EncodeToString(queryImage),
			Text:     strings.TrimSpace(queryText),
		}
	} else {
		qInput = crossModalInput{Type: "text", Text: strings.TrimSpace(queryText)}
	}
	docs := make([]crossModalRerankDocReq, len(hits))
	for i, h := range hits {
		doc := crossModalRerankDocReq{ID: h.ID, Text: h.Statement}
		if r.artifactLoader != nil && strings.TrimSpace(h.MetadataJSON) != "" {
			env := biz.ParseFactMetadataEnvelope(h.MetadataJSON)
			for _, m := range env.Media {
				if m.ArtifactID == "" || (m.Type != "" && m.Type != "image") {
					continue
				}
				if mime, raw, err := r.artifactLoader(ctx, m.ArtifactID, 0); err == nil && len(raw) > 0 && len(raw) <= maxRerankImageBytes {
					if strings.TrimSpace(mime) == "" {
						mime = "image/png"
					}
					doc.ImageURL = "data:" + strings.ToLower(strings.TrimSpace(mime)) + ";base64," + base64.StdEncoding.EncodeToString(raw)
					break
				}
			}
		}
		docs[i] = doc
	}
	body, err := json.Marshal(crossModalRerankReq{Model: r.model, Query: qInput, Documents: docs})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("crossmodal rerank status %d: %s", resp.StatusCode, string(raw))
	}
	var parsed crossModalRerankResp
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Results) == 0 {
		return hits, nil
	}
	out := make([]biz.MultimodalMemoryHit, 0, len(parsed.Results))
	seen := make(map[int]struct{}, len(parsed.Results))
	for _, item := range parsed.Results {
		if item.Index < 0 || item.Index >= len(hits) {
			continue
		}
		if _, dup := seen[item.Index]; dup {
			continue
		}
		seen[item.Index] = struct{}{}
		h := hits[item.Index]
		h.Score = item.Score
		out = append(out, h)
	}
	if len(out) == 0 {
		return hits, nil
	}
	return out, nil
}

// HTTPAudioTranscriber calls DGX Spark /v1/audio/transcribe for offline ASR
// transcription of voice/audio attachments into searchable audio_transcript facts.
type HTTPAudioTranscriber struct {
	endpoint string
	client   *http.Client
}

// AudioTranscriptSegment is one timestamped utterance from /v1/audio/transcribe.
type AudioTranscriptSegment struct {
	Start float64 `json:"start,omitempty"`
	End   float64 `json:"end,omitempty"`
	Text  string  `json:"text"`
}

// AudioTranscriptResult is the normalized output from /v1/audio/transcribe.
type AudioTranscriptResult struct {
	Model    string                   `json:"model"`
	Text     string                   `json:"text"`
	Segments []AudioTranscriptSegment `json:"segments,omitempty"`
}

// TranscribeAudio satisfies service.AudioByteTranscriber.
func (t *HTTPAudioTranscriber) TranscribeAudio(ctx context.Context, raw []byte, mime, language string) (string, string, error) {
	res, err := t.Transcribe(ctx, raw, mime, language)
	if err != nil {
		return "", "", err
	}
	return res.Model, res.Text, nil
}

// NewHTTPAudioTranscriberFromEnv constructs an offline ASR client when
// ARANEA_AUDIO_TRANSCRIBE_URL is configured.
func NewHTTPAudioTranscriberFromEnv() *HTTPAudioTranscriber {
	ep := strings.TrimSpace(os.Getenv(envAudioTranscribeURL))
	if ep == "" {
		return nil
	}
	if !strings.HasSuffix(ep, "/transcribe") {
		ep = strings.TrimRight(ep, "/") + "/v1/audio/transcribe"
	}
	return &HTTPAudioTranscriber{
		endpoint: ep,
		client:   outboundguard.NewClient(30 * time.Second),
	}
}

// Transcribe submits raw audio bytes to /v1/audio/transcribe.
func (t *HTTPAudioTranscriber) Transcribe(ctx context.Context, audioBytes []byte, mime, language string) (AudioTranscriptResult, error) {
	if t == nil || len(audioBytes) == 0 {
		return AudioTranscriptResult{}, nil
	}
	if strings.TrimSpace(mime) == "" {
		mime = "audio/wav"
	}
	payload := map[string]any{
		"audio_base64": base64.StdEncoding.EncodeToString(audioBytes),
		"mime":         mime,
	}
	if strings.TrimSpace(language) != "" {
		payload["language"] = strings.TrimSpace(language)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return AudioTranscriptResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(body))
	if err != nil {
		return AudioTranscriptResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := t.client.Do(req)
	if err != nil {
		return AudioTranscriptResult{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return AudioTranscriptResult{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return AudioTranscriptResult{}, fmt.Errorf("audio transcribe status %d: %s", resp.StatusCode, string(raw))
	}
	var out AudioTranscriptResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return AudioTranscriptResult{}, err
	}
	return out, nil
}
