package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// llmClient talks to a local OpenAI-compatible endpoint (vLLM on the Spark
// host). Thinking is disabled and temperature is 0 for repeatability.
type llmClient struct {
	base, model, key string
	client           *http.Client
	sem              chan struct{}
	calls            atomic.Int64
	promptTokens     atomic.Int64
	completionTokens atomic.Int64
}

func newLLMClient(base, model, key string, parallel int) *llmClient {
	if parallel <= 0 {
		parallel = 4
	}
	return &llmClient{
		base: strings.TrimRight(base, "/"), model: model, key: key,
		client: &http.Client{Timeout: 180 * time.Second},
		sem:    make(chan struct{}, parallel),
	}
}

func (c *llmClient) chat(ctx context.Context, system, user string, maxTokens int) (string, error) {
	c.sem <- struct{}{}
	defer func() { <-c.sem }()
	body, _ := json.Marshal(map[string]any{
		"model": c.model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
		"max_tokens":           maxTokens,
		"temperature":          0,
		"chat_template_kwargs": map[string]any{"enable_thinking": false},
	})
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/chat/completions", bytes.NewReader(body))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		if c.key != "" {
			req.Header.Set("Authorization", "Bearer "+c.key)
		}
		resp, err := c.client.Do(req)
		if err != nil {
			lastErr = err
			time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
			continue
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("llm HTTP %d: %s", resp.StatusCode, truncate(string(raw), 200))
			time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
			continue
		}
		var out struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
			Usage struct {
				PromptTokens     int64 `json:"prompt_tokens"`
				CompletionTokens int64 `json:"completion_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
			lastErr = fmt.Errorf("llm: bad response: %s", truncate(string(raw), 200))
			continue
		}
		c.calls.Add(1)
		c.promptTokens.Add(out.Usage.PromptTokens)
		c.completionTokens.Add(out.Usage.CompletionTokens)
		return strings.TrimSpace(out.Choices[0].Message.Content), nil
	}
	return "", lastErr
}

// httpEmbedder calls an OpenAI-compatible /v1/embeddings endpoint (bge-m3).
type httpEmbedder struct {
	base, model, key string
	client           *http.Client
}

func (e *httpEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	body, _ := json.Marshal(map[string]any{"model": e.model, "input": text})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(e.base, "/")+"/v1/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if e.key != "" {
		req.Header.Set("Authorization", "Bearer "+e.key)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Data) == 0 {
		return nil, fmt.Errorf("embeddings: empty response (HTTP %d)", resp.StatusCode)
	}
	return out.Data[0].Embedding, nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
