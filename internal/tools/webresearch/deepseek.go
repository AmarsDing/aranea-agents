package webresearch

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
)

const (
	deepseekSearchEndpoint = "https://api.deepseek.com/v1/tools/search"
	deepseekFetchEndpoint  = "https://api.deepseek.com/v1/tools/fetch"
)

type deepseekProvider struct {
	client *http.Client
	apiKey string
	cfg    Config
}

func newDeepSeekProvider(cfg Config, lg loggateway.Logger) (*deepseekProvider, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "web_research: deepseek api_key is required (platform DeepSeek model key, system settings, or DEEPSEEK_API_KEY)")
	}
	return &deepseekProvider{
		client: buildHTTPClient(cfg, lg),
		apiKey: strings.TrimSpace(cfg.APIKey),
		cfg:    cfg,
	}, nil
}

type deepseekSearchRequest struct {
	Query       string `json:"query"`
	Count       int    `json:"count,omitempty"`
	NeedContent bool   `json:"need_content,omitempty"`
}

type deepseekSearchHit struct {
	Title       string  `json:"title"`
	URL         string  `json:"url"`
	Link        string  `json:"link"`
	Snippet     string  `json:"snippet"`
	Summary     string  `json:"summary"`
	Description string  `json:"description"`
	Content     string  `json:"content"`
	Markdown    string  `json:"markdown"`
	RawContent  string  `json:"raw_content"`
	RerankScore float64 `json:"rerank_score"`
	Score       float64 `json:"score"`
}

type deepseekSearchResponse struct {
	Query   string              `json:"query"`
	Answer  string              `json:"answer"`
	Results []deepseekSearchHit `json:"results"`
	Data    []deepseekSearchHit `json:"data"`
}

func (p *deepseekProvider) search(ctx context.Context, query string) (*SearchResponse, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "web_research: query is required")
	}
	count := p.cfg.MaxResults
	if count <= 0 {
		count = defaultMaxResults
	}
	if count > 20 {
		count = 20
	}

	body, err := json.Marshal(deepseekSearchRequest{
		Query:       query,
		Count:       count,
		NeedContent: p.cfg.IncludeRawContent,
	})
	if err != nil {
		return nil, err
	}

	endpoint := deepseekSearchEndpoint
	if u := strings.TrimSpace(p.cfg.DeepSeekSearchURL); u != "" {
		endpoint = u
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)

	started := time.Now()
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, apierror.Internal(apierror.DomainTool, "web_research: deepseek search request failed: %v", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSearchResponseBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, apierror.Internal(apierror.DomainTool, "web_research: deepseek search status %d: %s", resp.StatusCode, truncateUTF8(string(raw), 512))
	}

	var parsed deepseekSearchResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, apierror.Internal(apierror.DomainTool, "web_research: deepseek search decode: %v", err)
	}

	items := parsed.Results
	if len(items) == 0 {
		items = parsed.Data
	}

	out := &SearchResponse{
		Query:        firstNonEmpty(parsed.Query, query),
		Answer:       strings.TrimSpace(parsed.Answer),
		Provider:     ProviderDeepSeek,
		ResponseTime: time.Since(started).Seconds(),
	}
	for _, r := range items {
		u := firstNonEmpty(r.URL, r.Link)
		if u == "" {
			continue
		}
		snippet := firstNonEmpty(r.Snippet, r.Summary, r.Description)
		content := firstNonEmpty(r.Content, r.Markdown, r.RawContent)
		score := r.RerankScore
		if score == 0 {
			score = r.Score
		}
		out.Results = append(out.Results, Hit{
			Title:   strings.TrimSpace(r.Title),
			URL:     u,
			Snippet: snippet,
			Content: content,
			Score:   score,
		})
	}
	return out, nil
}

type deepseekFetchRequest struct {
	URL string `json:"url"`
}

type deepseekFetchResponse struct {
	URL      string `json:"url"`
	Title    string `json:"title"`
	Content  string `json:"content"`
	Markdown string `json:"markdown"`
	Text     string `json:"text"`
	Data     *struct {
		Content  string `json:"content"`
		Markdown string `json:"markdown"`
		Text     string `json:"text"`
	} `json:"data,omitempty"`
}

func deepseekFetchPage(ctx context.Context, client *http.Client, cfg Config, targetURL string) (string, error) {
	endpoint := deepseekFetchEndpoint
	if u := strings.TrimSpace(cfg.DeepSeekFetchURL); u != "" {
		endpoint = u
	}
	body, err := json.Marshal(deepseekFetchRequest{URL: targetURL})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSearchResponseBytes))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", apierror.Internal(apierror.DomainTool, "deepseek fetch status %d: %s", resp.StatusCode, truncateUTF8(string(raw), 256))
	}
	var parsed deepseekFetchResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", err
	}
	content := firstNonEmpty(parsed.Content, parsed.Markdown, parsed.Text)
	if content == "" && parsed.Data != nil {
		content = firstNonEmpty(parsed.Data.Content, parsed.Data.Markdown, parsed.Data.Text)
	}
	return content, nil
}
