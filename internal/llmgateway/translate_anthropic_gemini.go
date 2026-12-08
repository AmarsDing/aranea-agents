package llmgateway

import (
	"encoding/json"
	"strings"
)

func decodeAnthropicRequest(body []byte) (*CanonicalRequest, error) {
	var raw struct {
		Model       string          `json:"model"`
		System      json.RawMessage `json:"system"`
		MaxTokens   int             `json:"max_tokens"`
		Stream      bool            `json:"stream"`
		Temperature *float64        `json:"temperature"`
		Messages    []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"input_schema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	req := &CanonicalRequest{
		Model: raw.Model, System: extractContentText(raw.System),
		MaxTokens: raw.MaxTokens, Stream: raw.Stream, Temperature: raw.Temperature,
	}
	for _, m := range raw.Messages {
		var blocks []struct {
			Type      string          `json:"type"`
			Text      string          `json:"text"`
			Thinking  string          `json:"thinking"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Input     json.RawMessage `json:"input"`
			ToolUseID string          `json:"tool_use_id"`
			Content   json.RawMessage `json:"content"`
		}
		if json.Unmarshal(m.Content, &blocks) != nil {
			req.Messages = append(req.Messages, CanonicalMessage{Role: m.Role, Content: extractContentText(m.Content)})
			continue
		}
		// Split each tool_result into its own CanonicalMessage so multi-tool turns never overwrite ToolCallID (P1-1 #4).
		var texts []string
		var reasoning strings.Builder
		var toolCalls []CanonicalToolCall
		var toolResults []CanonicalMessage
		for _, b := range blocks {
			switch b.Type {
			case "text":
				texts = append(texts, b.Text)
			case "thinking":
				reasoning.WriteString(b.Thinking)
			case "tool_use":
				toolCalls = append(toolCalls, CanonicalToolCall{ID: b.ID, Name: b.Name, Arguments: b.Input})
			case "tool_result":
				toolResults = append(toolResults, CanonicalMessage{
					Role: "tool", ToolCallID: b.ToolUseID, Content: extractContentText(b.Content),
				})
			}
		}
		if len(toolResults) > 0 {
			req.Messages = append(req.Messages, toolResults...)
		}
		if len(texts) > 0 || reasoning.Len() > 0 || len(toolCalls) > 0 || len(toolResults) == 0 {
			req.Messages = append(req.Messages, CanonicalMessage{
				Role: m.Role, Content: strings.Join(texts, "\n"), Reasoning: reasoning.String(), ToolCalls: toolCalls,
			})
		}
	}
	for _, t := range raw.Tools {
		req.Tools = append(req.Tools, CanonicalToolDef{Name: t.Name, Description: t.Description, Parameters: t.InputSchema})
	}
	return req, nil
}

func encodeAnthropicRequest(req *CanonicalRequest) ([]byte, error) {
	maxTok := req.MaxTokens
	if maxTok <= 0 {
		maxTok = 4096
	}
	// Merge consecutive tool messages into a single user message containing multiple tool_result blocks
	// so Anthropic's strict alternating user/assistant role requirement is always satisfied (P1-1 #4).
	msgs := make([]map[string]any, 0, len(req.Messages))
	i := 0
	for i < len(req.Messages) {
		m := req.Messages[i]
		if m.Role == "tool" {
			var blocks []any
			for i < len(req.Messages) && req.Messages[i].Role == "tool" {
				tm := req.Messages[i]
				blocks = append(blocks, map[string]any{
					"type": "tool_result", "tool_use_id": tm.ToolCallID, "content": tm.Content,
				})
				i++
			}
			msgs = append(msgs, map[string]any{"role": "user", "content": blocks})
			continue
		}
		if len(m.ToolCalls) > 0 {
			var blocks []any
			if m.Content != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": m.Content})
			}
			for _, tc := range m.ToolCalls {
				blocks = append(blocks, map[string]any{
					"type": "tool_use", "id": tc.ID, "name": tc.Name, "input": jsonRawOrEmptyObj(tc.Arguments),
				})
			}
			msgs = append(msgs, map[string]any{"role": "assistant", "content": blocks})
		} else {
			msgs = append(msgs, map[string]any{"role": m.Role, "content": m.Content})
		}
		i++
	}
	body := map[string]any{"model": req.Model, "max_tokens": maxTok, "messages": msgs, "stream": req.Stream}
	if req.System != "" {
		body["system"] = req.System
	}
	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			tools = append(tools, map[string]any{
				"name": t.Name, "description": t.Description, "input_schema": jsonRawOrEmptyObj(t.Parameters),
			})
		}
		body["tools"] = tools
	}
	return json.Marshal(body)
}

func decodeAnthropicResponse(body []byte) (*CanonicalResponse, error) {
	var raw struct {
		ID         string `json:"id"`
		Model      string `json:"model"`
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type     string          `json:"type"`
			Text     string          `json:"text"`
			Thinking string          `json:"thinking"`
			ID       string          `json:"id"`
			Name     string          `json:"name"`
			Input    json.RawMessage `json:"input"`
		} `json:"content"`
		Usage struct {
			InputTokens              int64 `json:"input_tokens"`
			OutputTokens             int64 `json:"output_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	out := &CanonicalResponse{
		ID: raw.ID, Model: raw.Model, FinishReason: raw.StopReason,
		Usage: Usage{
			InputTokens:      raw.Usage.InputTokens,
			OutputTokens:     raw.Usage.OutputTokens,
			CacheReadTokens:  raw.Usage.CacheReadInputTokens,
			CacheWriteTokens: raw.Usage.CacheCreationInputTokens,
		},
	}
	var texts []string
	for _, b := range raw.Content {
		switch b.Type {
		case "text":
			texts = append(texts, b.Text)
		case "thinking":
			out.Reasoning += b.Thinking
		case "tool_use":
			out.ToolCalls = append(out.ToolCalls, CanonicalToolCall{ID: b.ID, Name: b.Name, Arguments: b.Input})
		}
	}
	out.Content = strings.Join(texts, "")
	return out, nil
}

func encodeAnthropicResponse(resp *CanonicalResponse) ([]byte, error) {
	var blocks []any
	if resp.Reasoning != "" {
		blocks = append(blocks, map[string]any{"type": "thinking", "thinking": resp.Reasoning})
	}
	if resp.Content != "" {
		blocks = append(blocks, map[string]any{"type": "text", "text": resp.Content})
	}
	for _, tc := range resp.ToolCalls {
		blocks = append(blocks, map[string]any{"type": "tool_use", "id": tc.ID, "name": tc.Name, "input": jsonRawOrEmptyObj(tc.Arguments)})
	}
	stop := resp.FinishReason
	if stop == "" || stop == "stop" {
		stop = "end_turn"
	}
	if len(resp.ToolCalls) > 0 {
		stop = "tool_use"
	}
	return json.Marshal(map[string]any{
		"id": resp.ID, "type": "message", "role": "assistant", "model": resp.Model,
		"content": blocks, "stop_reason": stop,
		"usage": map[string]any{
			"input_tokens":                resp.Usage.InputTokens,
			"output_tokens":               resp.Usage.OutputTokens,
			"cache_read_input_tokens":     resp.Usage.CacheReadTokens,
			"cache_creation_input_tokens": resp.Usage.CacheWriteTokens,
		},
	})
}

func decodeGeminiRequest(body []byte, pathModel string) (*CanonicalRequest, error) {
	var raw struct {
		SystemInstruction *struct {
			Parts []struct{ Text string `json:"text"` } `json:"parts"`
		} `json:"systemInstruction"`
		Contents []struct {
			Role  string `json:"role"`
			Parts []struct {
				Text         string `json:"text"`
				FunctionCall *struct {
					Name string          `json:"name"`
					Args json.RawMessage `json:"args"`
				} `json:"functionCall"`
				FunctionResponse *struct {
					Name     string          `json:"name"`
					Response json.RawMessage `json:"response"`
				} `json:"functionResponse"`
			} `json:"parts"`
		} `json:"contents"`
		Tools []struct {
			FunctionDeclarations []struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parameters"`
			} `json:"functionDeclarations"`
		} `json:"tools"`
		GenerationConfig *struct {
			MaxOutputTokens int      `json:"maxOutputTokens"`
			Temperature     *float64 `json:"temperature"`
		} `json:"generationConfig"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	req := &CanonicalRequest{Model: pathModel}
	if raw.SystemInstruction != nil {
		var sp []string
		for _, p := range raw.SystemInstruction.Parts {
			if p.Text != "" {
				sp = append(sp, p.Text)
			}
		}
		req.System = strings.Join(sp, "\n")
	}
	if raw.GenerationConfig != nil {
		req.MaxTokens = raw.GenerationConfig.MaxOutputTokens
		req.Temperature = raw.GenerationConfig.Temperature
	}
	for _, tg := range raw.Tools {
		for _, fd := range tg.FunctionDeclarations {
			if fd.Name != "" {
				req.Tools = append(req.Tools, CanonicalToolDef{Name: fd.Name, Description: fd.Description, Parameters: fd.Parameters})
			}
		}
	}
	for _, c := range raw.Contents {
		role := c.Role
		if role == "model" {
			role = "assistant"
		}
		var texts []string
		var calls []CanonicalToolCall
		for _, p := range c.Parts {
			if p.Text != "" {
				texts = append(texts, p.Text)
			}
			if p.FunctionCall != nil {
				calls = append(calls, CanonicalToolCall{Name: p.FunctionCall.Name, Arguments: p.FunctionCall.Args})
			}
			if p.FunctionResponse != nil {
				req.Messages = append(req.Messages, CanonicalMessage{
					Role: "tool", ToolName: p.FunctionResponse.Name, Content: string(p.FunctionResponse.Response),
				})
			}
		}
		if len(texts) > 0 || len(calls) > 0 {
			req.Messages = append(req.Messages, CanonicalMessage{Role: role, Content: strings.Join(texts, "\n"), ToolCalls: calls})
		}
	}
	return req, nil
}

func encodeGeminiRequest(req *CanonicalRequest) ([]byte, error) {
	contents := make([]map[string]any, 0, len(req.Messages))
	for _, m := range req.Messages {
		if m.Role == "tool" {
			name := m.ToolName
			if name == "" {
				name = "tool"
			}
			contents = append(contents, map[string]any{
				"role": "user",
				"parts": []any{map[string]any{
					"functionResponse": map[string]any{"name": name, "response": map[string]any{"result": m.Content}},
				}},
			})
			continue
		}
		role := m.Role
		if role == "assistant" {
			role = "model"
		}
		var parts []any
		if m.Content != "" {
			parts = append(parts, map[string]any{"text": m.Content})
		}
		for _, tc := range m.ToolCalls {
			parts = append(parts, map[string]any{
				"functionCall": map[string]any{"name": tc.Name, "args": jsonRawOrEmptyObj(tc.Arguments)},
			})
		}
		contents = append(contents, map[string]any{"role": role, "parts": parts})
	}
	body := map[string]any{"contents": contents}
	if req.System != "" {
		body["systemInstruction"] = map[string]any{"parts": []any{map[string]any{"text": req.System}}}
	}
	if len(req.Tools) > 0 {
		decls := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			decls = append(decls, map[string]any{
				"name": t.Name, "description": t.Description, "parameters": jsonRawOrEmptyObj(t.Parameters),
			})
		}
		body["tools"] = []any{map[string]any{"functionDeclarations": decls}}
	}
	if req.MaxTokens > 0 || req.Temperature != nil {
		cfg := map[string]any{}
		if req.MaxTokens > 0 {
			cfg["maxOutputTokens"] = req.MaxTokens
		}
		if req.Temperature != nil {
			cfg["temperature"] = *req.Temperature
		}
		body["generationConfig"] = cfg
	}
	return json.Marshal(body)
}

func decodeGeminiResponse(body []byte) (*CanonicalResponse, error) {
	var raw struct {
		Candidates []struct {
			FinishReason string `json:"finishReason"`
			Content      struct {
				Parts []struct {
					Text         string `json:"text"`
					Thought      bool   `json:"thought"`
					FunctionCall *struct {
						Name string          `json:"name"`
						Args json.RawMessage `json:"args"`
					} `json:"functionCall"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata struct {
			PromptTokenCount        int64 `json:"promptTokenCount"`
			CandidatesTokenCount    int64 `json:"candidatesTokenCount"`
			CachedContentTokenCount int64 `json:"cachedContentTokenCount"`
			ThoughtsTokenCount      int64 `json:"thoughtsTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	out := &CanonicalResponse{
		Usage: Usage{
			InputTokens:     raw.UsageMetadata.PromptTokenCount,
			OutputTokens:    raw.UsageMetadata.CandidatesTokenCount,
			CacheReadTokens: raw.UsageMetadata.CachedContentTokenCount,
			ReasoningTokens: raw.UsageMetadata.ThoughtsTokenCount,
		},
	}
	if len(raw.Candidates) > 0 {
		c := raw.Candidates[0]
		out.FinishReason = strings.ToLower(c.FinishReason)
		var texts []string
		for _, p := range c.Content.Parts {
			if p.Thought {
				out.Reasoning += p.Text
			} else if p.Text != "" {
				texts = append(texts, p.Text)
			}
			if p.FunctionCall != nil {
				out.ToolCalls = append(out.ToolCalls, CanonicalToolCall{Name: p.FunctionCall.Name, Arguments: p.FunctionCall.Args})
			}
		}
		out.Content = strings.Join(texts, "")
	}
	return out, nil
}

func encodeGeminiResponse(resp *CanonicalResponse) ([]byte, error) {
	var parts []any
	if resp.Reasoning != "" {
		parts = append(parts, map[string]any{"text": resp.Reasoning, "thought": true})
	}
	if resp.Content != "" {
		parts = append(parts, map[string]any{"text": resp.Content})
	}
	for _, tc := range resp.ToolCalls {
		parts = append(parts, map[string]any{
			"functionCall": map[string]any{"name": tc.Name, "args": jsonRawOrEmptyObj(tc.Arguments)},
		})
	}
	reason := "STOP"
	switch strings.ToLower(resp.FinishReason) {
	case "length", "max_tokens":
		reason = "MAX_TOKENS"
	case "content_filter", "safety":
		reason = "SAFETY"
	}
	return json.Marshal(map[string]any{
		"candidates": []any{map[string]any{
			"content": map[string]any{"role": "model", "parts": parts}, "finishReason": reason,
		}},
		"usageMetadata": map[string]any{
			"promptTokenCount":        resp.Usage.InputTokens,
			"candidatesTokenCount":    resp.Usage.OutputTokens,
			"cachedContentTokenCount": resp.Usage.CacheReadTokens,
			"thoughtsTokenCount":      resp.Usage.ReasoningTokens,
		},
	})
}
