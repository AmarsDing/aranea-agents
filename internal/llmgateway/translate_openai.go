package llmgateway

import (
	"encoding/json"
	"strings"
)

func decodeOpenAIChatRequest(body []byte) (*CanonicalRequest, error) {
	var raw struct {
		Model       string            `json:"model"`
		Stream      bool              `json:"stream"`
		MaxTokens   int               `json:"max_tokens"`
		MaxComp     int               `json:"max_completion_tokens"`
		Temperature *float64          `json:"temperature"`
		TopP        *float64          `json:"top_p"`
		Reasoning   string            `json:"reasoning_effort"`
		Messages    []json.RawMessage `json:"messages"`
		Tools       []struct {
			Function struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parameters"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	maxTok := raw.MaxTokens
	if maxTok == 0 {
		maxTok = raw.MaxComp
	}
	req := &CanonicalRequest{
		Model: raw.Model, Stream: raw.Stream, MaxTokens: maxTok,
		Temperature: raw.Temperature, TopP: raw.TopP, ReasoningLevel: raw.Reasoning,
	}
	var sysParts []string
	for _, rm := range raw.Messages {
		var m struct {
			Role       string          `json:"role"`
			Content    json.RawMessage `json:"content"`
			ToolCallID string          `json:"tool_call_id"`
			Name       string          `json:"name"`
			ToolCalls  []struct {
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		}
		if err := json.Unmarshal(rm, &m); err != nil {
			continue
		}
		text := extractContentText(m.Content)
		if m.Role == "system" || m.Role == "developer" {
			if text != "" {
				sysParts = append(sysParts, text)
			}
			continue
		}
		cm := CanonicalMessage{Role: m.Role, Content: text, ToolCallID: m.ToolCallID, ToolName: m.Name}
		for _, tc := range m.ToolCalls {
			cm.ToolCalls = append(cm.ToolCalls, CanonicalToolCall{
				ID: tc.ID, Name: tc.Function.Name, Arguments: json.RawMessage(tc.Function.Arguments),
			})
		}
		req.Messages = append(req.Messages, cm)
	}
	req.System = strings.Join(sysParts, "\n\n")
	for _, t := range raw.Tools {
		if t.Function.Name != "" {
			req.Tools = append(req.Tools, CanonicalToolDef{
				Name: t.Function.Name, Description: t.Function.Description, Parameters: t.Function.Parameters,
			})
		}
	}
	return req, nil
}

func encodeOpenAIChatRequest(req *CanonicalRequest) ([]byte, error) {
	msgs := make([]map[string]any, 0, len(req.Messages)+1)
	if req.System != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": req.System})
	}
	for _, m := range req.Messages {
		item := map[string]any{"role": m.Role, "content": m.Content}
		if m.ToolCallID != "" {
			item["tool_call_id"] = m.ToolCallID
		}
		if len(m.ToolCalls) > 0 {
			tcs := make([]map[string]any, 0, len(m.ToolCalls))
			for _, tc := range m.ToolCalls {
				tcs = append(tcs, map[string]any{
					"id": tc.ID, "type": "function",
					"function": map[string]any{"name": tc.Name, "arguments": string(tc.Arguments)},
				})
			}
			item["tool_calls"] = tcs
		}
		msgs = append(msgs, item)
	}
	body := map[string]any{"model": req.Model, "messages": msgs, "stream": req.Stream}
	if req.Stream {
		body["stream_options"] = map[string]any{"include_usage": true}
	}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
	}
	if req.TopP != nil {
		body["top_p"] = *req.TopP
	}
	if req.ReasoningLevel != "" {
		body["reasoning_effort"] = req.ReasoningLevel
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			tools = append(tools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name": t.Name, "description": t.Description, "parameters": jsonRawOrEmptyObj(t.Parameters),
				},
			})
		}
		body["tools"] = tools
	}
	return json.Marshal(body)
}

func decodeOpenAIChatResponse(body []byte) (*CanonicalResponse, error) {
	var raw struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content   string `json:"content"`
				Reasoning string `json:"reasoning_content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens         int64 `json:"prompt_tokens"`
			CompletionTokens     int64 `json:"completion_tokens"`
			PromptCacheHitTokens int64 `json:"prompt_cache_hit_tokens"`
			PromptDetails        struct{ CachedTokens int64 `json:"cached_tokens"` } `json:"prompt_tokens_details"`
			CompletionDetails    struct{ ReasoningTokens int64 `json:"reasoning_tokens"` } `json:"completion_tokens_details"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	cachedTokens := raw.Usage.PromptDetails.CachedTokens
	if cachedTokens == 0 && raw.Usage.PromptCacheHitTokens > 0 {
		cachedTokens = raw.Usage.PromptCacheHitTokens
	}
	out := &CanonicalResponse{
		ID: raw.ID, Model: raw.Model,
		Usage: Usage{
			InputTokens:     raw.Usage.PromptTokens,
			OutputTokens:    raw.Usage.CompletionTokens,
			CacheReadTokens: cachedTokens,
			ReasoningTokens: raw.Usage.CompletionDetails.ReasoningTokens,
		},
	}
	if len(raw.Choices) > 0 {
		c := raw.Choices[0]
		out.Content = c.Message.Content
		out.Reasoning = c.Message.Reasoning
		out.FinishReason = c.FinishReason
		for _, tc := range c.Message.ToolCalls {
			out.ToolCalls = append(out.ToolCalls, CanonicalToolCall{
				ID: tc.ID, Name: tc.Function.Name, Arguments: json.RawMessage(tc.Function.Arguments),
			})
		}
	}
	return out, nil
}

func encodeOpenAIChatResponse(resp *CanonicalResponse) ([]byte, error) {
	msg := map[string]any{"role": "assistant", "content": resp.Content}
	if resp.Reasoning != "" {
		msg["reasoning_content"] = resp.Reasoning
	}
	if len(resp.ToolCalls) > 0 {
		tcs := make([]map[string]any, 0, len(resp.ToolCalls))
		for _, tc := range resp.ToolCalls {
			tcs = append(tcs, map[string]any{
				"id": tc.ID, "type": "function",
				"function": map[string]any{"name": tc.Name, "arguments": string(tc.Arguments)},
			})
		}
		msg["tool_calls"] = tcs
	}
	finish := resp.FinishReason
	if finish == "" {
		finish = "stop"
	}
	return json.Marshal(map[string]any{
		"id": resp.ID, "object": "chat.completion", "model": resp.Model,
		"choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": finish}},
		"usage": map[string]any{
			"prompt_tokens":             resp.Usage.InputTokens,
			"completion_tokens":         resp.Usage.OutputTokens,
			"total_tokens":              resp.Usage.InputTokens + resp.Usage.OutputTokens,
			"prompt_tokens_details":     map[string]any{"cached_tokens": resp.Usage.CacheReadTokens},
			"completion_tokens_details": map[string]any{"reasoning_tokens": resp.Usage.ReasoningTokens},
		},
	})
}

func decodeOpenAIResponsesRequest(body []byte) (*CanonicalRequest, error) {
	var raw struct {
		Model        string          `json:"model"`
		Instructions string          `json:"instructions"`
		Input        json.RawMessage `json:"input"`
		Stream       bool            `json:"stream"`
		MaxOutput    int             `json:"max_output_tokens"`
		Temperature  *float64        `json:"temperature"`
		Tools        []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			Parameters  json.RawMessage `json:"parameters"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	req := &CanonicalRequest{
		Model: raw.Model, System: raw.Instructions, Stream: raw.Stream,
		MaxTokens: raw.MaxOutput, Temperature: raw.Temperature,
	}
	for _, t := range raw.Tools {
		if t.Name != "" {
			req.Tools = append(req.Tools, CanonicalToolDef{Name: t.Name, Description: t.Description, Parameters: t.Parameters})
		}
	}
	var s string
	if json.Unmarshal(raw.Input, &s) == nil {
		req.Messages = []CanonicalMessage{{Role: "user", Content: s}}
		return req, nil
	}
	var items []struct {
		Type      string          `json:"type"`
		Role      string          `json:"role"`
		CallID    string          `json:"call_id"`
		Name      string          `json:"name"`
		Arguments string          `json:"arguments"`
		Output    string          `json:"output"`
		Content   json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw.Input, &items) == nil {
		for _, it := range items {
			switch it.Type {
			case "function_call":
				req.Messages = append(req.Messages, CanonicalMessage{
					Role: "assistant",
					ToolCalls: []CanonicalToolCall{{ID: it.CallID, Name: it.Name, Arguments: json.RawMessage(it.Arguments)}},
				})
			case "function_call_output":
				req.Messages = append(req.Messages, CanonicalMessage{Role: "tool", ToolCallID: it.CallID, Content: it.Output})
			default:
				role := it.Role
				if role == "" {
					role = "user"
				}
				req.Messages = append(req.Messages, CanonicalMessage{Role: role, Content: extractContentText(it.Content)})
			}
		}
	}
	return req, nil
}

func encodeOpenAIResponsesRequest(req *CanonicalRequest) ([]byte, error) {
	input := make([]map[string]any, 0, len(req.Messages))
	for _, m := range req.Messages {
		switch {
		case m.Role == "tool":
			input = append(input, map[string]any{"type": "function_call_output", "call_id": m.ToolCallID, "output": m.Content})
		case len(m.ToolCalls) > 0:
			for _, tc := range m.ToolCalls {
				input = append(input, map[string]any{
					"type": "function_call", "call_id": tc.ID, "name": tc.Name, "arguments": string(tc.Arguments),
				})
			}
		default:
			input = append(input, map[string]any{"role": m.Role, "content": m.Content})
		}
	}
	body := map[string]any{"model": req.Model, "input": input, "stream": req.Stream}
	if req.System != "" {
		body["instructions"] = req.System
	}
	if req.MaxTokens > 0 {
		body["max_output_tokens"] = req.MaxTokens
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			tools = append(tools, map[string]any{
				"type": "function", "name": t.Name, "description": t.Description, "parameters": jsonRawOrEmptyObj(t.Parameters),
			})
		}
		body["tools"] = tools
	}
	return json.Marshal(body)
}

func decodeOpenAIResponsesResponse(body []byte) (*CanonicalResponse, error) {
	var raw struct {
		ID         string `json:"id"`
		Model      string `json:"model"`
		OutputText string `json:"output_text"`
		Output     []struct {
			Type      string `json:"type"`
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
			Content   []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
		Usage struct {
			InputTokens        int64 `json:"input_tokens"`
			OutputTokens       int64 `json:"output_tokens"`
			InputTokensDetails struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"input_tokens_details"`
			OutputTokensDetails struct {
				ReasoningTokens int64 `json:"reasoning_tokens"`
			} `json:"output_tokens_details"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	out := &CanonicalResponse{
		ID: raw.ID, Model: raw.Model, Content: raw.OutputText, FinishReason: "stop",
		Usage: Usage{
			InputTokens:     raw.Usage.InputTokens,
			OutputTokens:    raw.Usage.OutputTokens,
			CacheReadTokens: raw.Usage.InputTokensDetails.CachedTokens,
			ReasoningTokens: raw.Usage.OutputTokensDetails.ReasoningTokens,
		},
	}
	var parts []string
	for _, o := range raw.Output {
		if o.Type == "function_call" {
			out.ToolCalls = append(out.ToolCalls, CanonicalToolCall{
				ID: o.CallID, Name: o.Name, Arguments: json.RawMessage(o.Arguments),
			})
		}
		for _, c := range o.Content {
			if c.Text != "" {
				parts = append(parts, c.Text)
			}
		}
	}
	if out.Content == "" {
		out.Content = strings.Join(parts, "")
	}
	return out, nil
}

func encodeOpenAIResponsesResponse(resp *CanonicalResponse) ([]byte, error) {
	output := make([]any, 0, 1+len(resp.ToolCalls))
	if resp.Content != "" {
		output = append(output, map[string]any{
			"type": "message", "role": "assistant",
			"content": []any{map[string]any{"type": "output_text", "text": resp.Content}},
		})
	}
	for _, tc := range resp.ToolCalls {
		output = append(output, map[string]any{
			"type": "function_call", "call_id": tc.ID, "name": tc.Name, "arguments": string(tc.Arguments),
		})
	}
	return json.Marshal(map[string]any{
		"id": resp.ID, "object": "response", "model": resp.Model, "status": "completed",
		"output_text": resp.Content, "output": output,
		"usage": map[string]any{"input_tokens": resp.Usage.InputTokens, "output_tokens": resp.Usage.OutputTokens},
	})
}
