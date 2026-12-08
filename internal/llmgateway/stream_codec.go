package llmgateway

import (
	"bytes"
	"encoding/json"
	"strings"
)

type streamToolState struct {
	id        string
	name      string
	args      strings.Builder
	openaiIdx int
	emitted   bool
}

// StreamEncoder maintains per-stream SSE lifecycle state so Anthropic, OpenAI
// Chat, OpenAI Responses, and Gemini clients receive spec-compliant frames
// including message_start, content_block_start/stop, dense tool indices,
// and buffered Gemini functionCall parts (P1-1, P1-3, P1-5, P2-3).
type StreamEncoder struct {
	proto           Protocol
	model           string
	id              string
	started         bool
	activeBlockKind string // "" | "thinking" | "text" | "tool_use"
	blockIndex      int
	activeToolIdx   int
	nextToolIdx     int
	tools           map[int]*streamToolState
	toolOrder       []int
}

// NewStreamEncoder creates a stateful SSE encoder for caller protocol proto.
func NewStreamEncoder(proto Protocol, model string) *StreamEncoder {
	return &StreamEncoder{proto: proto, model: model, activeToolIdx: -1, tools: make(map[int]*streamToolState)}
}

func (e *StreamEncoder) isNewToolForIndex(st *streamToolState, tc CanonicalToolCall) bool {
	if st == nil {
		return true
	}
	if tc.ID != "" && st.id != "" && tc.ID != st.id {
		return true
	}
	if tc.ID == "" && tc.Name != "" && st.name != "" && (st.id == "" || tc.Name != st.name) {
		return true
	}
	return false
}

func (e *StreamEncoder) ensureToolState(tc CanonicalToolCall) (*streamToolState, bool) {
	if e.tools == nil {
		e.tools = make(map[int]*streamToolState)
	}
	st := e.tools[tc.Index]
	isNew := e.isNewToolForIndex(st, tc)
	if isNew {
		st = &streamToolState{id: tc.ID, name: tc.Name, openaiIdx: e.nextToolIdx}
		e.nextToolIdx++
		e.tools[tc.Index] = st
		e.toolOrder = append(e.toolOrder, tc.Index)
		return st, true
	}
	if st.id == "" && tc.ID != "" {
		st.id = tc.ID
	}
	if st.name == "" && tc.Name != "" {
		st.name = tc.Name
	}
	return st, false
}

// Encode emits one or more SSE events for a normalized StreamChunk.
func (e *StreamEncoder) Encode(chunk StreamChunk) []byte {
	if chunk.Model == "" {
		chunk.Model = e.model
	}
	// Retain the stream's first non-empty ID and backfill subsequent chunks
	// (e.g. Anthropic content_block_delta, flushChunk, doneChunk) so strict
	// accumulators like openai-go ChatCompletionAccumulator never reject chunks
	// due to ID mismatch.
	if chunk.ID != "" && e.id == "" {
		e.id = chunk.ID
	} else if chunk.ID == "" && e.id != "" {
		chunk.ID = e.id
	}
	switch e.proto {
	case ProtoAnthropic:
		return e.encodeAnthropic(chunk)
	case ProtoOpenAIResponses:
		return e.encodeResponses(chunk)
	case ProtoGemini:
		return e.encodeGemini(chunk)
	default:
		return e.encodeOpenAIChat(chunk)
	}
}

func (e *StreamEncoder) encodeOpenAIChat(chunk StreamChunk) []byte {
	if chunk.Done {
		var buf bytes.Buffer
		if chunk.FinishReason != "" || chunk.Usage != nil {
			choice := map[string]any{"index": 0, "delta": map[string]any{}}
			if chunk.FinishReason != "" {
				choice["finish_reason"] = chunk.FinishReason
			}
			payload := map[string]any{"id": chunk.ID, "object": "chat.completion.chunk", "model": chunk.Model, "choices": []any{choice}}
			if chunk.Usage != nil {
				payload["usage"] = map[string]any{
					"prompt_tokens": chunk.Usage.InputTokens, "completion_tokens": chunk.Usage.OutputTokens,
					"total_tokens": chunk.Usage.InputTokens + chunk.Usage.OutputTokens,
				}
			}
			b, _ := json.Marshal(payload)
			buf.WriteString("data: " + string(b) + "\n\n")
		}
		buf.WriteString("data: [DONE]\n\n")
		return buf.Bytes()
	}
	delta := map[string]any{}
	if chunk.DeltaText != "" {
		delta["content"] = chunk.DeltaText
	}
	if chunk.DeltaReason != "" {
		delta["reasoning_content"] = chunk.DeltaReason
	}
	if len(chunk.ToolCalls) > 0 {
		tcs := make([]map[string]any, 0, len(chunk.ToolCalls))
		for _, tc := range chunk.ToolCalls {
			st, _ := e.ensureToolState(tc)
			fn := map[string]any{}
			entry := map[string]any{"index": st.openaiIdx, "function": fn}
			if !st.emitted {
				st.emitted = true
				if st.id != "" {
					entry["id"] = st.id
					entry["type"] = "function"
				}
				if st.name != "" {
					fn["name"] = st.name
				}
			}
			if len(tc.Arguments) > 0 {
				fn["arguments"] = string(tc.Arguments)
			}
			tcs = append(tcs, entry)
		}
		delta["tool_calls"] = tcs
	}
	if len(delta) == 0 && chunk.FinishReason == "" && chunk.Usage == nil {
		return nil
	}
	choice := map[string]any{"index": 0, "delta": delta}
	if chunk.FinishReason != "" {
		choice["finish_reason"] = chunk.FinishReason
	}
	payload := map[string]any{"id": chunk.ID, "object": "chat.completion.chunk", "model": chunk.Model, "choices": []any{choice}}
	if chunk.Usage != nil {
		payload["usage"] = map[string]any{
			"prompt_tokens": chunk.Usage.InputTokens, "completion_tokens": chunk.Usage.OutputTokens,
			"total_tokens": chunk.Usage.InputTokens + chunk.Usage.OutputTokens,
		}
	}
	b, _ := json.Marshal(payload)
	return []byte("data: " + string(b) + "\n\n")
}

func (e *StreamEncoder) encodeAnthropic(chunk StreamChunk) []byte {
	var buf bytes.Buffer
	writeSSE := func(event string, payload any) {
		b, _ := json.Marshal(payload)
		buf.WriteString("event: " + event + "\ndata: " + string(b) + "\n\n")
	}
	if !e.started {
		e.started = true
		writeSSE("message_start", map[string]any{
			"type": "message_start",
			"message": map[string]any{
				"id": chunk.ID, "type": "message", "role": "assistant", "model": chunk.Model, "content": []any{},
			},
		})
	}
	closeBlock := func() {
		if e.activeBlockKind != "" {
			writeSSE("content_block_stop", map[string]any{"type": "content_block_stop", "index": e.blockIndex})
			e.blockIndex++
			e.activeBlockKind = ""
			e.activeToolIdx = -1
		}
	}
	if chunk.DeltaReason != "" {
		if e.activeBlockKind != "thinking" {
			closeBlock()
			e.activeBlockKind = "thinking"
			writeSSE("content_block_start", map[string]any{
				"type": "content_block_start", "index": e.blockIndex,
				"content_block": map[string]any{"type": "thinking", "thinking": ""},
			})
		}
		writeSSE("content_block_delta", map[string]any{
			"type": "content_block_delta", "index": e.blockIndex,
			"delta": map[string]any{"type": "thinking_delta", "thinking": chunk.DeltaReason},
		})
	}
	if chunk.DeltaText != "" {
		if e.activeBlockKind != "text" {
			closeBlock()
			e.activeBlockKind = "text"
			writeSSE("content_block_start", map[string]any{
				"type": "content_block_start", "index": e.blockIndex,
				"content_block": map[string]any{"type": "text", "text": ""},
			})
		}
		writeSSE("content_block_delta", map[string]any{
			"type": "content_block_delta", "index": e.blockIndex,
			"delta": map[string]any{"type": "text_delta", "text": chunk.DeltaText},
		})
	}
	for _, tc := range chunk.ToolCalls {
		st, isNew := e.ensureToolState(tc)
		// Open a new tool_use block only when entering tool_use, switching tool index,
		// or starting a genuinely new tool (never duplicate when upstream repeats ID/Name, P2-3).
		needNewBlock := e.activeBlockKind != "tool_use" || isNew || !st.emitted || (e.activeToolIdx >= 0 && tc.Index != e.activeToolIdx)
		if needNewBlock {
			closeBlock()
			e.activeBlockKind = "tool_use"
			e.activeToolIdx = tc.Index
			st.emitted = true
			writeSSE("content_block_start", map[string]any{
				"type": "content_block_start", "index": e.blockIndex,
				"content_block": map[string]any{"type": "tool_use", "id": st.id, "name": st.name, "input": map[string]any{}},
			})
		}
		if len(tc.Arguments) > 0 {
			writeSSE("content_block_delta", map[string]any{
				"type": "content_block_delta", "index": e.blockIndex,
				"delta": map[string]any{"type": "input_json_delta", "partial_json": string(tc.Arguments)},
			})
		}
	}
	if chunk.Done {
		closeBlock()
		stopReason := "end_turn"
		if chunk.FinishReason == "tool_calls" || chunk.FinishReason == "tool_use" {
			stopReason = "tool_use"
		}
		md := map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stopReason}}
		if chunk.Usage != nil {
			md["usage"] = map[string]any{"output_tokens": chunk.Usage.OutputTokens}
		}
		writeSSE("message_delta", md)
		writeSSE("message_stop", map[string]any{"type": "message_stop"})
	}
	return buf.Bytes()
}

func (e *StreamEncoder) encodeResponses(chunk StreamChunk) []byte {
	var buf bytes.Buffer
	writeSSE := func(event string, payload any) {
		b, _ := json.Marshal(payload)
		buf.WriteString("event: " + event + "\ndata: " + string(b) + "\n\n")
	}
	if !e.started {
		e.started = true
		writeSSE("response.created", map[string]any{
			"type": "response.created", "response": map[string]any{"id": chunk.ID, "model": chunk.Model, "status": "in_progress"},
		})
	}
	if chunk.DeltaReason != "" {
		writeSSE("response.reasoning.delta", map[string]any{"type": "response.reasoning.delta", "delta": chunk.DeltaReason})
	}
	if chunk.DeltaText != "" {
		writeSSE("response.output_text.delta", map[string]any{"type": "response.output_text.delta", "delta": chunk.DeltaText})
	}
	for _, tc := range chunk.ToolCalls {
		st, _ := e.ensureToolState(tc)
		if !st.emitted {
			st.emitted = true
			writeSSE("response.output_item.added", map[string]any{
				"type":         "response.output_item.added",
				"output_index": st.openaiIdx,
				"item":         map[string]any{"type": "function_call", "call_id": st.id, "name": st.name},
			})
		}
		if len(tc.Arguments) > 0 {
			writeSSE("response.function_call_arguments.delta", map[string]any{
				"type":         "response.function_call_arguments.delta",
				"output_index": st.openaiIdx,
				"call_id":      st.id,
				"delta":        string(tc.Arguments),
			})
		}
	}
	if chunk.Done {
		respObj := map[string]any{"id": chunk.ID, "model": chunk.Model, "status": "completed"}
		if chunk.Usage != nil {
			respObj["usage"] = map[string]any{"input_tokens": chunk.Usage.InputTokens, "output_tokens": chunk.Usage.OutputTokens}
		}
		writeSSE("response.completed", map[string]any{"type": "response.completed", "response": respObj})
	}
	return buf.Bytes()
}

func (e *StreamEncoder) flushGeminiTools(parts *[]any) {
	if len(e.toolOrder) == 0 {
		return
	}
	seen := make(map[int]bool, len(e.toolOrder))
	for _, idx := range e.toolOrder {
		if seen[idx] {
			continue
		}
		seen[idx] = true
		st := e.tools[idx]
		if st == nil || st.emitted || (st.name == "" && st.args.Len() == 0) {
			continue
		}
		st.emitted = true
		*parts = append(*parts, map[string]any{
			"functionCall": map[string]any{
				"name": st.name,
				"args": jsonRawOrEmptyObj([]byte(st.args.String())),
			},
		})
	}
	e.toolOrder = nil
}

func (e *StreamEncoder) encodeGemini(chunk StreamChunk) []byte {
	var parts []any
	// If text/reasoning arrives after buffered tool calls, flush pending tool calls first.
	if (chunk.DeltaReason != "" || chunk.DeltaText != "") && len(e.toolOrder) > 0 {
		e.flushGeminiTools(&parts)
	}
	if chunk.DeltaReason != "" {
		parts = append(parts, map[string]any{"text": chunk.DeltaReason, "thought": true})
	}
	if chunk.DeltaText != "" {
		parts = append(parts, map[string]any{"text": chunk.DeltaText})
	}
	// Buffer incremental tool-call JSON fragments until the tool finishes or stream ends (P1-3).
	for _, tc := range chunk.ToolCalls {
		existing := e.tools[tc.Index]
		if existing != nil && !existing.emitted && e.isNewToolForIndex(existing, tc) {
			existing.emitted = true
			parts = append(parts, map[string]any{
				"functionCall": map[string]any{
					"name": existing.name,
					"args": jsonRawOrEmptyObj([]byte(existing.args.String())),
				},
			})
		}
		st, _ := e.ensureToolState(tc)
		if len(tc.Arguments) > 0 {
			st.args.Write(tc.Arguments)
		}
	}
	if chunk.Done {
		e.flushGeminiTools(&parts)
		cand := map[string]any{"finishReason": geminiFinishReason(chunk.FinishReason)}
		if len(parts) > 0 {
			cand["content"] = map[string]any{"role": "model", "parts": parts}
		}
		payload := map[string]any{"candidates": []any{cand}}
		if chunk.Usage != nil {
			payload["usageMetadata"] = map[string]any{
				"promptTokenCount":     chunk.Usage.InputTokens,
				"candidatesTokenCount": chunk.Usage.OutputTokens,
				"totalTokenCount":      chunk.Usage.InputTokens + chunk.Usage.OutputTokens,
			}
		}
		b, _ := json.Marshal(payload)
		return []byte("data: " + string(b) + "\n\n")
	}
	if len(parts) == 0 {
		return nil
	}
	b, _ := json.Marshal(map[string]any{
		"candidates": []any{map[string]any{"content": map[string]any{"role": "model", "parts": parts}}},
	})
	return []byte("data: " + string(b) + "\n\n")
}

func geminiFinishReason(reason string) string {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "length", "max_tokens":
		return "MAX_TOKENS"
	case "content_filter", "safety":
		return "SAFETY"
	default:
		return "STOP"
	}
}
