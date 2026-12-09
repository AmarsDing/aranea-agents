package main

// Agentic (multi-round) retrieval experiment: an LLM drives search / open / answer
// over the same production retrieval stack, and its cited documents are scored
// the same way as single-shot retrieval (plan 6.C C1/C2: does tool-style multi-round
// retrieval beat a single search?). Only reads; the LLM is an OpenAI-compatible
// chat endpoint (the local Spark vLLM in this workspace).

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/knowledge"
)

type agenticConfig struct {
	llmURL, llmKey, llmModel string
	maxSteps                 int
}

type chatMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type agenticTrace struct {
	Steps            int      `json:"steps"`
	Actions          []string `json:"actions"`
	PromptTokens     int      `json:"prompt_tokens"`
	CompletionTokens int      `json:"completion_tokens"`
	Fallback         bool     `json:"fallback"`
}

func (c agenticConfig) chat(ctx context.Context, msgs []chatMsg) (string, int, int, error) {
	body, _ := json.Marshal(map[string]any{
		"model": c.llmModel, "messages": msgs, "temperature": 0, "max_tokens": 400,
		"chat_template_kwargs": map[string]any{"enable_thinking": false},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.llmURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", 0, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.llmKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.llmKey)
	}
	resp, err := (&http.Client{Timeout: 120 * time.Second}).Do(req)
	if err != nil {
		return "", 0, 0, err
	}
	defer resp.Body.Close()
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", 0, 0, err
	}
	if resp.StatusCode != http.StatusOK || len(out.Choices) == 0 {
		return "", 0, 0, fmt.Errorf("llm status %d", resp.StatusCode)
	}
	return out.Choices[0].Message.Content, out.Usage.PromptTokens, out.Usage.CompletionTokens, nil
}

const agenticSystem = `你是知识库检索助手，目标是找出能回答用户问题的文档，不需要回答问题本身。
每一步只输出一行 JSON，不要输出其他文字。可用动作：
{"action":"search","query":"检索词"}   —— 换个说法或用关键词再搜一次
{"action":"open","path":"文档路径"}     —— 读一篇候选文档的开头
{"action":"answer","docs":["路径1","路径2"]} —— 结束，按相关度从高到低列出最多 5 篇能回答问题的文档路径（路径必须来自检索结果）
最多 %d 步；第一步的检索结果已经给出。`

var jsonObjRe = regexp.MustCompile(`\{[^{}]*\}`)

// runAgentic answers one question through the LLM loop and returns the cited doc paths in order.
func runAgentic(ctx context.Context, cfg agenticConfig, router *knowledge.AdaptiveRouter, db *sql.DB, docPath map[string]string,
	collectionID, question string, topK int) ([]string, agenticTrace, error) {
	var tr agenticTrace
	seen := []string{} // fallback ranking: docs in the order they were first shown
	seenSet := map[string]bool{}
	search := func(q string) string {
		hits, err := router.Search(ctx, biz.KnowledgeSearchQuery{CollectionID: collectionID, Query: q, TopK: topK}, nil, knowledge.HybridAuto)
		if err != nil {
			return "检索失败：" + err.Error()
		}
		var b strings.Builder
		shown := map[string]bool{}
		for _, h := range hits {
			p := docPath[h.DocID]
			if p == "" || shown[p] {
				continue
			}
			shown[p] = true
			if !seenSet[p] {
				seenSet[p] = true
				seen = append(seen, p)
			}
			snippet := strings.Join(strings.Fields(h.Content), " ")
			if r := []rune(snippet); len(r) > 120 {
				snippet = string(r[:120])
			}
			fmt.Fprintf(&b, "- %s ｜ %s\n", p, snippet)
		}
		if b.Len() == 0 {
			return "没有结果"
		}
		return b.String()
	}
	open := func(path string) string {
		var text string
		if err := db.QueryRowContext(ctx, `SELECT content_text FROM knowledge_documents WHERE collection_id = $1 AND rel_path = $2`,
			collectionID, path).Scan(&text); err != nil {
			return "打不开：" + path
		}
		if r := []rune(text); len(r) > 1500 {
			text = string(r[:1500])
		}
		return text
	}

	msgs := []chatMsg{
		{Role: "system", Content: fmt.Sprintf(agenticSystem, cfg.maxSteps)},
		{Role: "user", Content: "问题：" + question + "\n\n第一步检索结果：\n" + search(question)},
	}
	tr.Actions = append(tr.Actions, "search")
	for step := 1; step <= cfg.maxSteps; step++ {
		tr.Steps = step
		reply, pt, ct, err := cfg.chat(ctx, msgs)
		tr.PromptTokens += pt
		tr.CompletionTokens += ct
		if err != nil {
			return nil, tr, err
		}
		msgs = append(msgs, chatMsg{Role: "assistant", Content: reply})
		var act struct {
			Action string   `json:"action"`
			Query  string   `json:"query"`
			Path   string   `json:"path"`
			Docs   []string `json:"docs"`
		}
		raw := jsonObjRe.FindString(strings.ReplaceAll(reply, "\n", " "))
		if raw == "" || json.Unmarshal([]byte(raw), &act) != nil {
			msgs = append(msgs, chatMsg{Role: "user", Content: "请只输出一行 JSON 动作。"})
			continue
		}
		tr.Actions = append(tr.Actions, act.Action)
		switch act.Action {
		case "answer":
			var out []string
			dup := map[string]bool{}
			for _, d := range act.Docs {
				d = strings.TrimSpace(d)
				if d != "" && !dup[d] {
					dup[d] = true
					out = append(out, d)
				}
			}
			return out, tr, nil
		case "search":
			msgs = append(msgs, chatMsg{Role: "user", Content: "检索结果：\n" + search(act.Query)})
		case "open":
			msgs = append(msgs, chatMsg{Role: "user", Content: "文档开头：\n" + open(act.Path)})
		default:
			msgs = append(msgs, chatMsg{Role: "user", Content: "未知动作，请用 search / open / answer。"})
		}
	}
	// Out of steps: fall back to the order documents were first shown.
	tr.Fallback = true
	if len(seen) > 5 {
		seen = seen[:5]
	}
	return seen, tr, nil
}

// rankOf returns the 1-based rank of the first expected doc in cited, or 0.
func rankOf(cited, expect []string) int {
	want := map[string]bool{}
	for _, e := range expect {
		want[e] = true
	}
	for i, c := range cited {
		if want[c] {
			return i + 1
		}
	}
	return 0
}

func agenticConfigFromFlags(url, model string, steps int) agenticConfig {
	return agenticConfig{llmURL: url, llmKey: os.Getenv("KNOWLEDGE_RULER_LLM_KEY"), llmModel: model, maxSteps: steps}
}
