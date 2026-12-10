package webresearch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDeepSeekProvider_SearchAndTestConnection(t *testing.T) {
	var gotAuth string
	var gotBody deepseekSearchRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"query": "aranea deepseek search",
			"results": [
				{
					"title": "DeepSeek Search Docs",
					"url": "https://api-docs.deepseek.com/guides/tools",
					"summary": "Official Web Search and Fetch API",
					"content": "# DeepSeek Tools\nSearch and Fetch API documentation.",
					"rerank_score": 0.96
				}
			]
		}`))
	}))
	defer srv.Close()

	cfg := ConfigFromMap(map[string]any{
		"provider":            "deepseek",
		"api_key":             "sk-test-ds",
		"max_results":         5,
		"include_raw_content": true,
	})
	cfg.DeepSeekSearchURL = srv.URL

	prov, err := newSearchProvider(cfg, nil)
	if err != nil {
		t.Fatalf("newSearchProvider: %v", err)
	}
	resp, err := prov.search(context.Background(), "aranea deepseek search")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if gotAuth != "Bearer sk-test-ds" {
		t.Fatalf("auth header = %q", gotAuth)
	}
	if gotBody.Count != 5 || !gotBody.NeedContent {
		t.Fatalf("unexpected request body: %+v", gotBody)
	}
	if resp.Provider != ProviderDeepSeek || len(resp.Results) != 1 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if resp.Results[0].Title != "DeepSeek Search Docs" || resp.Results[0].Score != 0.96 {
		t.Fatalf("unexpected hit: %+v", resp.Results[0])
	}

	testRes, err := TestConnection(context.Background(), cfg, nil)
	if err != nil || !testRes.OK || testRes.ResultCount != 1 {
		t.Fatalf("TestConnection failed: res=%+v err=%v", testRes, err)
	}
}

func TestDeepSeekFetchPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-fetch" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"url":"https://example.com/doc","markdown":"# Clean Markdown Body"}`))
	}))
	defer srv.Close()

	cfg := Config{
		Provider:         ProviderDeepSeek,
		APIKey:           "sk-fetch",
		DeepSeekFetchURL: srv.URL,
	}
	body, err := deepseekFetchPage(context.Background(), srv.Client(), cfg, "https://example.com/doc")
	if err != nil {
		t.Fatalf("deepseekFetchPage: %v", err)
	}
	if body != "# Clean Markdown Body" {
		t.Fatalf("got body %q", body)
	}
}
