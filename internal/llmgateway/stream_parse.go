package llmgateway

import "encoding/json"

func parseUpstreamStreamData(proto Protocol, data string) (StreamChunk, bool) {
	switch proto {
	case ProtoOpenAIChat:
		var ev struct {
			ID      string `json:"id"`
			Model   string `json:"model"`
			Choices []struct {
				FinishReason string `json:"finish_reason"`
				Delta        struct {
					Content   string `json:"content"`
					Reasoning string `json:"reasoning_content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens        int64 `json:"prompt_tokens"`
				CompletionTokens    int64 `json:"completion_tokens"`
				PromptCacheHit      int64 `json:"prompt_cache_hit_tokens"`
				PromptTokensDetails *struct {
					CachedTokens int64 `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
				CompletionTokensDetails *struct {
					ReasoningTokens int64 `json:"reasoning_tokens"`
				} `json:"completion_tokens_details"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			return StreamChunk{}, false
		}
		ch := StreamChunk{ID: ev.ID, Model: ev.Model}
		if len(ev.Choices) > 0 {
			d := ev.Choices[0].Delta
			ch.DeltaText = d.Content
			ch.DeltaReason = d.Reasoning
			ch.FinishReason = ev.Choices[0].FinishReason
			for _, tc := range d.ToolCalls {
				ch.ToolCalls = append(ch.ToolCalls, CanonicalToolCall{
					Index: tc.Index, ID: tc.ID, Name: tc.Function.Name, Arguments: json.RawMessage(tc.Function.Arguments),
				})
			}
		}
		if ev.Usage != nil {
			cached := ev.Usage.PromptCacheHit
			if ev.Usage.PromptTokensDetails != nil && ev.Usage.PromptTokensDetails.CachedTokens > cached {
				cached = ev.Usage.PromptTokensDetails.CachedTokens
			}
			var reasoning int64
			if ev.Usage.CompletionTokensDetails != nil {
				reasoning = ev.Usage.CompletionTokensDetails.ReasoningTokens
			}
			ch.Usage = &Usage{
				InputTokens:     ev.Usage.PromptTokens,
				OutputTokens:    ev.Usage.CompletionTokens,
				CacheReadTokens: cached,
				ReasoningTokens: reasoning,
			}
		}
		return ch, ch.DeltaText != "" || ch.DeltaReason != "" || len(ch.ToolCalls) > 0 || ch.FinishReason != "" || ch.Usage != nil

	case ProtoAnthropic:
		var ev struct {
			Type         string `json:"type"`
			Index        int    `json:"index"`
			ContentBlock *struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"content_block"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Message *struct {
				ID    string `json:"id"`
				Model string `json:"model"`
				Usage *struct {
					InputTokens              int64 `json:"input_tokens"`
					OutputTokens             int64 `json:"output_tokens"`
					CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
					CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Usage *struct {
				InputTokens              int64 `json:"input_tokens"`
				OutputTokens             int64 `json:"output_tokens"`
				CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
				CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			return StreamChunk{}, false
		}
		switch ev.Type {
		case "content_block_start":
			if ev.ContentBlock != nil && ev.ContentBlock.Type == "tool_use" {
				return StreamChunk{ToolCalls: []CanonicalToolCall{{Index: ev.Index, ID: ev.ContentBlock.ID, Name: ev.ContentBlock.Name}}}, true
			}
		case "content_block_delta":
			if ev.Delta.PartialJSON != "" {
				return StreamChunk{ToolCalls: []CanonicalToolCall{{Index: ev.Index, Arguments: json.RawMessage(ev.Delta.PartialJSON)}}}, true
			}
			return StreamChunk{DeltaText: ev.Delta.Text, DeltaReason: ev.Delta.Thinking}, true
		case "message_start":
			if ev.Message != nil && ev.Message.Usage != nil {
				u := ev.Message.Usage
				return StreamChunk{
					ID: ev.Message.ID, Model: ev.Message.Model,
					Usage: &Usage{
						InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
						CacheReadTokens: u.CacheReadInputTokens, CacheWriteTokens: u.CacheCreationInputTokens,
					},
				}, true
			}
		case "message_delta":
			ch := StreamChunk{FinishReason: ev.Delta.StopReason}
			if ev.Usage != nil {
				ch.Usage = &Usage{
					InputTokens: ev.Usage.InputTokens, OutputTokens: ev.Usage.OutputTokens,
					CacheReadTokens: ev.Usage.CacheReadInputTokens, CacheWriteTokens: ev.Usage.CacheCreationInputTokens,
				}
			}
			return ch, ch.FinishReason != "" || ch.Usage != nil
		}
		return StreamChunk{}, false

	case ProtoGemini:
		resp, err := decodeGeminiResponse([]byte(data))
		if err != nil {
			return StreamChunk{}, false
		}
		return StreamChunk{DeltaText: resp.Content, DeltaReason: resp.Reasoning, ToolCalls: resp.ToolCalls, FinishReason: resp.FinishReason, Usage: &resp.Usage}, true

	default:
		var ev struct {
			Type        string `json:"type"`
			OutputIndex int    `json:"output_index"`
			CallID      string `json:"call_id"`
			Delta       string `json:"delta"`
			Item        *struct {
				Type      string `json:"type"`
				ID        string `json:"id"`
				CallID    string `json:"call_id"`
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			} `json:"item"`
			Response *struct {
				ID     string `json:"id"`
				Model  string `json:"model"`
				Output []struct {
					Type string `json:"type"`
				} `json:"output"`
				Usage *struct {
					InputTokens        int64 `json:"input_tokens"`
					OutputTokens       int64 `json:"output_tokens"`
					InputTokensDetails struct {
						CachedTokens int64 `json:"cached_tokens"`
					} `json:"input_tokens_details"`
					OutputTokensDetails struct {
						ReasoningTokens int64 `json:"reasoning_tokens"`
					} `json:"output_tokens_details"`
				} `json:"usage"`
			} `json:"response"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			return StreamChunk{}, false
		}
		switch ev.Type {
		case "response.created":
			if ev.Response != nil && (ev.Response.ID != "" || ev.Response.Model != "") {
				return StreamChunk{ID: ev.Response.ID, Model: ev.Response.Model}, true
			}
			return StreamChunk{}, false
		case "response.output_text.delta":
			if ev.Delta != "" {
				return StreamChunk{DeltaText: ev.Delta}, true
			}
			return StreamChunk{}, false
		case "response.reasoning.delta", "response.reasoning_summary_text.delta":
			if ev.Delta != "" {
				return StreamChunk{DeltaReason: ev.Delta}, true
			}
			return StreamChunk{}, false
		case "response.output_item.added":
			if ev.Item != nil && ev.Item.Type == "function_call" {
				callID := ev.Item.CallID
				if callID == "" {
					callID = ev.Item.ID
				}
				return StreamChunk{
					ToolCalls: []CanonicalToolCall{{
						Index: ev.OutputIndex, ID: callID, Name: ev.Item.Name, Arguments: json.RawMessage(ev.Item.Arguments),
					}},
				}, true
			}
			return StreamChunk{}, false
		case "response.function_call_arguments.delta":
			if ev.Delta != "" {
				return StreamChunk{
					ToolCalls: []CanonicalToolCall{{
						Index: ev.OutputIndex, ID: ev.CallID, Arguments: json.RawMessage(ev.Delta),
					}},
				}, true
			}
			return StreamChunk{}, false
		case "response.completed":
			finish := "stop"
			var usage *Usage
			var id, model string
			if ev.Response != nil {
				id, model = ev.Response.ID, ev.Response.Model
				for _, out := range ev.Response.Output {
					if out.Type == "function_call" {
						finish = "tool_calls"
						break
					}
				}
				if ev.Response.Usage != nil {
					u := ev.Response.Usage
					usage = &Usage{
						InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
						CacheReadTokens: u.InputTokensDetails.CachedTokens, ReasoningTokens: u.OutputTokensDetails.ReasoningTokens,
					}
				}
			}
			return StreamChunk{ID: id, Model: model, FinishReason: finish, Usage: usage}, true
		default:
			return StreamChunk{}, false
		}
	}
}

func isNewStreamTool(tc CanonicalToolCall, activeIdx int, activeID string) bool {
	if activeIdx < 0 {
		return true
	}
	if tc.Index != activeIdx {
		return true
	}
	if tc.ID != "" && activeID != "" && tc.ID != activeID {
		return true
	}
	if tc.ID == "" && tc.Name != "" && activeID == "" {
		return true
	}
	return false
}

func flushRestorer(sr *StreamRestorer) string {
	if sr == nil {
		return ""
	}
	return sr.Flush()
}

func mergeUsage(dst *Usage, src *Usage) {
	if src == nil {
		return
	}
	if src.InputTokens > 0 {
		dst.InputTokens = src.InputTokens
	}
	if src.OutputTokens > 0 {
		dst.OutputTokens = src.OutputTokens
	}
	if src.CacheReadTokens > 0 {
		dst.CacheReadTokens = src.CacheReadTokens
	}
	if src.CacheWriteTokens > 0 {
		dst.CacheWriteTokens = src.CacheWriteTokens
	}
	if src.ReasoningTokens > 0 {
		dst.ReasoningTokens = src.ReasoningTokens
	}
}
