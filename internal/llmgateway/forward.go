package llmgateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"aranea-agents/pkg/loggateway"
)

func (g *Gateway) clientFor(m UpstreamMember) *http.Client {
	if m.AuthKind == AuthLocalModel || g.allowLoopback {
		return g.localClient
	}
	return g.remoteClient
}

func (g *Gateway) dispatchCandidates(
	w http.ResponseWriter, r *http.Request, vk *VirtualKey,
	protoIn Protocol, origModel, requestedModel, scopeKey string,
	routeReq *CanonicalRequest, routeRes RouteResult, mctx *MiddlewareContext,
	started time.Time, redactedCount int, reservedMicro int64,
) bool {
	var lastStatus int
	var lastPublicMsg string
	for tryIdx, member := range routeRes.Candidates {
		if !g.router.AllowCandidate(r.Context(), member) {
			lastStatus = http.StatusTooManyRequests
			lastPublicMsg = "upstream candidate rate limit reached"
			continue
		}
		mctx.SetMember(&member)
		resp, statusCode, ttft, wroteStream, callErr := g.forwardMember(r.Context(), member, routeReq, protoIn, origModel, scopeKey, mctx, w)
		if callErr != nil {
			lastStatus = statusCode
			lastPublicMsg = sanitizedUpstreamError(statusCode, callErr)
			g.lg.Warn("gateway upstream attempt failed",
				loggateway.Str("member_id", member.ID),
				loggateway.Int("status", statusCode),
				loggateway.Err(callErr))
			if f, ok := classifyUpstreamFailure(member, callErr); ok {
				// 认得出的上游错误：额度用完写读数并冷却到重置，余额不足长冷却，都不走指数退避。
				lastPublicMsg = f.publicMsg
				if f.exhausted {
					g.router.UpdateQuota(member.WorkspaceID, member.ID, 0, f.resetAt)
				}
				g.router.coolDownFor(member.WorkspaceID, member.ID, f.cooldown)
			} else {
				g.router.RecordFailureForWorkspace(member.WorkspaceID, member.ID, statusCode, 0)
			}
			if wroteStream {
				cost := int64(0)
				if resp != nil {
					cost = computeCostMicroUSD(member, resp.Usage)
				}
				g.keys.SettleBudget(vk.ID, reservedMicro, cost)
				return true
			}
			if statusCode == http.StatusTooManyRequests || statusCode >= 500 || statusCode == 0 {
				continue
			}
			writeGatewayError(w, protoIn, statusCode, "upstream_error", lastPublicMsg)
			return false
		}

		g.router.RecordSuccess(vk.WorkspaceID, routeRes.GroupID, routeReq, member)
		cost := computeCostMicroUSD(member, resp.Usage)
		g.keys.SettleBudget(vk.ID, reservedMicro, cost)
		g.router.recordMemberUsage(member, resp.Usage, cost)
		ev := UsageEvent{
			Timestamp:    time.Now().UTC(),
			WorkspaceID:  vk.WorkspaceID,
			TaskID:       vk.TaskID,
			AgentKey:     routeReq.ClientAgent,
			Requested:    requestedModel,
			ServedMember: member.ID,
			ServedModel:  member.Model,
			ProtocolIn:   protoIn,
			ProtocolOut:  member.Protocol,
			Usage:        resp.Usage,
			CostMicroUSD: cost,
			Timing: UsageTiming{
				LatencyMs:     time.Since(started).Milliseconds(),
				TTFTMs:        ttft.Milliseconds(),
				RedactedCount: redactedCount,
				FallbackTries: tryIdx,
				IntentLabel:   routeRes.IntentLabel,
				ProviderName:  member.ProviderName,
			},
			StatusCode: http.StatusOK,
		}
		g.populateSavingsTiming(vk.WorkspaceID, routeRes, member, resp.Usage, cost, &ev.Timing)
		g.recordUsage(r.Context(), ev)

		if !routeReq.Stream {
			if g.middleware != nil {
				resp = g.middleware.RunResponse(r.Context(), resp, mctx)
			}
			if g.redactor != nil {
				resp.Content = g.redactor.Restore(scopeKey, resp.Content)
				resp.Reasoning = g.redactor.Restore(scopeKey, resp.Reasoning)
				for i := range resp.ToolCalls {
					resp.ToolCalls[i].Arguments = g.redactor.RestoreToolArguments(scopeKey, resp.ToolCalls[i].Arguments)
				}
			}
			encoded, encErr := EncodeResponse(protoIn, resp)
			if encErr != nil {
				writeGatewayError(w, protoIn, http.StatusBadGateway, "encode_error", "failed to encode response")
				return true
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(encoded)
		}
		return true
	}

	if lastStatus == 0 {
		lastStatus = http.StatusBadGateway
	}
	if lastPublicMsg == "" {
		lastPublicMsg = "all upstream candidates failed"
	}
	writeGatewayError(w, protoIn, lastStatus, "upstream_unavailable", lastPublicMsg)
	return false
}

func (g *Gateway) forwardMember(
	ctx context.Context, m UpstreamMember, req *CanonicalRequest,
	protoIn Protocol, displayModel, scopeKey string, mctx *MiddlewareContext, w http.ResponseWriter,
) (*CanonicalResponse, int, time.Duration, bool, error) {
	payload, err := EncodeRequest(m.Protocol, req, m.Model)
	if err != nil {
		return nil, http.StatusBadRequest, 0, false, err
	}
	targetURL := upstreamEndpointURL(m, req.Stream)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(payload))
	if err != nil {
		return nil, http.StatusBadRequest, 0, false, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	applyUpstreamAuthHeaders(httpReq, m)

	t0 := time.Now()
	resp, err := g.clientFor(m).Do(httpReq)
	if err != nil {
		return nil, 0, 0, false, err
	}
	defer resp.Body.Close()
	ttft := time.Since(t0)

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, http.StatusBadGateway, ttft, false, fmt.Errorf("upstream redirect %d rejected by SSRF policy", resp.StatusCode)
	}
	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, resp.StatusCode, ttft, false, fmt.Errorf("upstream %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}

	if !req.Stream {
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, g.maxBody))
		if readErr != nil {
			return nil, http.StatusBadGateway, ttft, false, readErr
		}
		decoded, decErr := DecodeResponse(m.Protocol, raw)
		if decErr != nil {
			return nil, http.StatusBadGateway, ttft, false, decErr
		}
		if decoded.Model == "" {
			decoded.Model = displayModel
		}
		return decoded, resp.StatusCode, ttft, false, nil
	}

	return g.streamMember(ctx, m, protoIn, displayModel, scopeKey, mctx, resp.Body, ttft, w)
}

func (g *Gateway) streamMember(
	ctx context.Context, m UpstreamMember,
	protoIn Protocol, displayModel, scopeKey string, mctx *MiddlewareContext,
	body io.Reader, ttft time.Duration, w http.ResponseWriter,
) (*CanonicalResponse, int, time.Duration, bool, error) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)

	enc := NewStreamEncoder(protoIn, displayModel)
	var textRestorer, reasonRestorer *StreamRestorer
	toolRestorers := map[int]*StreamRestorer{}
	if g.redactor != nil {
		textRestorer = g.redactor.NewStreamRestorer(scopeKey)
		reasonRestorer = g.redactor.NewStreamRestorer(scopeKey)
	}
	getToolRestorer := func(idx int) *StreamRestorer {
		if g.redactor == nil {
			return nil
		}
		sr := toolRestorers[idx]
		if sr == nil {
			sr = g.redactor.NewJSONStringStreamRestorer(scopeKey)
			toolRestorers[idx] = sr
		}
		return sr
	}
	var totalUsage Usage
	var lastFinish string

	emit := func(ch StreamChunk) error {
		out := enc.Encode(ch)
		if len(out) == 0 {
			return nil
		}
		if _, werr := w.Write(out); werr != nil {
			return werr
		}
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	}

	var streamID string
	activeToolIdx := -1
	activeToolID := ""
	flushActiveTool := func() error {
		if activeToolIdx < 0 {
			return nil
		}
		var outTCs []CanonicalToolCall
		if g.middleware != nil {
			mwFlush, _ := g.middleware.RunEvent(ctx, StreamChunk{ID: streamID, Model: displayModel, FlushToolCalls: true}, mctx)
			for _, tc := range mwFlush.ToolCalls {
				args := string(tc.Arguments)
				if sr := getToolRestorer(tc.Index); sr != nil && args != "" {
					args = sr.Push(args)
				}
				if args != "" {
					outTCs = append(outTCs, CanonicalToolCall{Index: tc.Index, Arguments: json.RawMessage(args)})
				}
			}
		}
		if rem := flushRestorer(toolRestorers[activeToolIdx]); rem != "" {
			merged := false
			for i := range outTCs {
				if outTCs[i].Index == activeToolIdx {
					outTCs[i].Arguments = json.RawMessage(string(outTCs[i].Arguments) + rem)
					merged = true
					break
				}
			}
			if !merged {
				outTCs = append(outTCs, CanonicalToolCall{Index: activeToolIdx, Arguments: json.RawMessage(rem)})
			}
		}
		activeToolIdx = -1
		activeToolID = ""
		if len(outTCs) == 0 {
			return nil
		}
		return emit(StreamChunk{ID: streamID, Model: displayModel, ToolCalls: outTCs})
	}

	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		chunk, ok := parseUpstreamStreamData(m.Protocol, data)
		if !ok {
			continue
		}
		if chunk.ID != "" && streamID == "" {
			streamID = chunk.ID
		} else if chunk.ID == "" && streamID != "" {
			chunk.ID = streamID
		}
		mergeUsage(&totalUsage, chunk.Usage)
		if chunk.FinishReason != "" {
			lastFinish = chunk.FinishReason
		}
		// Close and flush any previously active tool block before switching to text/reasoning
		// or to a new tool call so continuation bytes stay inside their own block (P1-2, P2-2).
		if activeToolIdx >= 0 && (chunk.DeltaText != "" || chunk.DeltaReason != "" ||
			(len(chunk.ToolCalls) > 0 && isNewStreamTool(chunk.ToolCalls[0], activeToolIdx, activeToolID))) {
			if werr := flushActiveTool(); werr != nil {
				return &CanonicalResponse{Model: displayModel, Usage: totalUsage}, http.StatusBadGateway, ttft, true, werr
			}
		}
		if g.middleware != nil {
			var keep bool
			chunk, keep = g.middleware.RunEvent(ctx, chunk, mctx)
			if !keep {
				continue
			}
		}
		chunk.FinishReason = ""
		chunk.Usage = nil
		if chunk.DeltaText != "" && textRestorer != nil {
			chunk.DeltaText = textRestorer.Push(chunk.DeltaText)
		}
		if chunk.DeltaReason != "" && reasonRestorer != nil {
			chunk.DeltaReason = reasonRestorer.Push(chunk.DeltaReason)
		}
		if len(chunk.ToolCalls) > 0 {
			// Append buffered text/reasoning tails onto chunk (after Push) so text order is preserved
			// before StreamEncoder emits reasoning -> text -> tool_calls (P1-2).
			chunk.DeltaText += flushRestorer(textRestorer)
			chunk.DeltaReason += flushRestorer(reasonRestorer)
			for i := range chunk.ToolCalls {
				idx := chunk.ToolCalls[i].Index
				if isNewStreamTool(chunk.ToolCalls[i], activeToolIdx, activeToolID) {
					activeToolIdx = idx
					activeToolID = chunk.ToolCalls[i].ID
				} else if activeToolID == "" && chunk.ToolCalls[i].ID != "" {
					activeToolID = chunk.ToolCalls[i].ID
				}
				if g.redactor != nil && len(chunk.ToolCalls[i].Arguments) > 0 {
					chunk.ToolCalls[i].Arguments = json.RawMessage(getToolRestorer(idx).Push(string(chunk.ToolCalls[i].Arguments)))
				}
				// If another distinct tool call follows in this same chunk, finalize this tool's
				// restorer inline so its suffix stays attached to its own ID/Name (P1-2).
				if i+1 < len(chunk.ToolCalls) && isNewStreamTool(chunk.ToolCalls[i+1], activeToolIdx, activeToolID) {
					if rem := flushRestorer(toolRestorers[idx]); rem != "" {
						chunk.ToolCalls[i].Arguments = json.RawMessage(string(chunk.ToolCalls[i].Arguments) + rem)
					}
					activeToolIdx = -1
					activeToolID = ""
				}
			}
		}
		if werr := emit(chunk); werr != nil {
			return &CanonicalResponse{Model: displayModel, Usage: totalUsage}, http.StatusBadGateway, ttft, true, werr
		}
	}
	if serr := scanner.Err(); serr != nil {
		return &CanonicalResponse{Model: displayModel, Usage: totalUsage}, http.StatusBadGateway, ttft, true, serr
	}

	// Flush active tool middleware + restorer first (while its block is open), then flush text/reason tails.
	if werr := flushActiveTool(); werr != nil {
		return &CanonicalResponse{Model: displayModel, Usage: totalUsage}, http.StatusBadGateway, ttft, true, werr
	}
	flushChunk := StreamChunk{ID: streamID, Model: displayModel, Done: true}
	if g.middleware != nil {
		flushChunk, _ = g.middleware.RunEvent(ctx, flushChunk, mctx)
	}
	if textRestorer != nil {
		if flushChunk.DeltaText != "" {
			flushChunk.DeltaText = textRestorer.Push(flushChunk.DeltaText)
		}
		flushChunk.DeltaText += textRestorer.Flush()
	}
	if reasonRestorer != nil {
		if flushChunk.DeltaReason != "" {
			flushChunk.DeltaReason = reasonRestorer.Push(flushChunk.DeltaReason)
		}
		flushChunk.DeltaReason += reasonRestorer.Flush()
	}
	flushChunk.Done = false
	if flushChunk.DeltaText != "" || flushChunk.DeltaReason != "" || len(flushChunk.ToolCalls) > 0 {
		if werr := emit(flushChunk); werr != nil {
			return &CanonicalResponse{Model: displayModel, Usage: totalUsage}, http.StatusBadGateway, ttft, true, werr
		}
	}
	doneChunk := StreamChunk{ID: streamID, Model: displayModel, Done: true, FinishReason: lastFinish, Usage: &totalUsage}
	if werr := emit(doneChunk); werr != nil {
		return &CanonicalResponse{Model: displayModel, Usage: totalUsage}, http.StatusBadGateway, ttft, true, werr
	}
	return &CanonicalResponse{Model: displayModel, Usage: totalUsage, FinishReason: lastFinish}, http.StatusOK, ttft, true, nil
}

func computeCostMicroUSD(m UpstreamMember, u Usage) int64 {
	uncachedInput := u.InputTokens
	if m.Protocol != ProtoAnthropic && u.CacheReadTokens > 0 {
		cached := u.CacheReadTokens
		if cached > uncachedInput {
			cached = uncachedInput
		}
		uncachedInput -= cached
	}
	total := (uncachedInput * m.Pricing.InputMicroUSD) +
		(u.OutputTokens * m.Pricing.OutputMicroUSD) +
		(u.CacheReadTokens * m.Pricing.CacheReadMicro) +
		(u.CacheWriteTokens * m.Pricing.CacheWriteMicro)
	return total / 1_000_000
}

func sanitizedUpstreamError(statusCode int, err error) string {
	if statusCode == http.StatusTooManyRequests {
		return "upstream provider rate limited"
	}
	if statusCode >= 500 {
		return fmt.Sprintf("upstream provider unavailable (HTTP %d)", statusCode)
	}
	if statusCode >= 400 {
		return fmt.Sprintf("upstream provider rejected request (HTTP %d)", statusCode)
	}
	if err != nil && strings.Contains(err.Error(), "SSRF") {
		return "upstream target blocked by security policy"
	}
	return "upstream provider communication failed"
}

func allMembersUnredacted(list []UpstreamMember) bool {
	if len(list) == 0 {
		return false
	}
	for _, m := range list {
		if !m.Unredacted {
			return false
		}
	}
	return true
}

func parseGeminiPath(rest string) (model string, stream bool) {
	if idx := strings.Index(rest, ":"); idx >= 0 {
		return rest[:idx], strings.HasPrefix(rest[idx+1:], "stream")
	}
	return rest, false
}

func firstNonEmptyHeader(r *http.Request, names ...string) string {
	for _, n := range names {
		if v := strings.TrimSpace(r.Header.Get(n)); v != "" {
			return v
		}
	}
	return ""
}

func writeGatewayError(w http.ResponseWriter, proto Protocol, status int, errType, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	switch proto {
	case ProtoAnthropic:
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type": "error", "error": map[string]any{"type": errType, "message": msg},
		})
	default:
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"type": errType, "message": msg},
		})
	}
}
