package agent

import (
	"context"
	"testing"
	"time"

	"aranea-agents/pkg/loggateway"

	trpcevent "trpc.group/trpc-go/trpc-agent-go/event"
	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
)

func TestAccumulateStreamUsage_multiLLMRounds(t *testing.T) {
	var result EventStreamResult
	meta := ProjectMeta{SessionID: "s1"}
	accumulateStreamUsage(&result, &trpcevent.Event{}, meta, 100, 50, 40, 0, 0)
	accumulateStreamUsage(&result, &trpcevent.Event{}, meta, 200, 30, 150, 0, 0)
	// Billing semantics: every round is a separately billed API call, so
	// prompt/cached/completion are summed across rounds.
	if result.PromptTok != 300 || result.CompletionTok != 80 {
		t.Fatalf("multi-round tokens: prompt=%d completion=%d", result.PromptTok, result.CompletionTok)
	}
	if result.CachedTok != 190 {
		t.Fatalf("CachedTok = %d, want 190 (sum across rounds)", result.CachedTok)
	}
	// Context occupancy reflects the final round only.
	if result.LastRoundPromptTok != 200 || result.LastRoundCompletionTok != 30 {
		t.Fatalf("last-round tokens: prompt=%d completion=%d", result.LastRoundPromptTok, result.LastRoundCompletionTok)
	}
	// A chunk with the same prompt is the SAME round (cumulative streaming):
	// take the per-round max for completion/cached, not another sum step.
	accumulateStreamUsage(&result, &trpcevent.Event{}, meta, 200, 35, 100, 0, 0)
	if result.PromptTok != 300 {
		t.Fatalf("PromptTok = %d, want 300 (same-round chunk must not double count)", result.PromptTok)
	}
	if result.CompletionTok != 85 {
		t.Fatalf("CompletionTok = %d, want 85 (50 + max(30,35))", result.CompletionTok)
	}
	if result.CachedTok != 190 {
		t.Fatalf("CachedTok = %d, want 190 (40 + max(150,100))", result.CachedTok)
	}
	// Prompt shrink (mid-run compaction) also starts a new billed round.
	accumulateStreamUsage(&result, &trpcevent.Event{}, meta, 60, 10, 0, 0, 0)
	if result.PromptTok != 360 || result.LastRoundPromptTok != 60 {
		t.Fatalf("post-compaction: prompt=%d lastRound=%d, want 360/60", result.PromptTok, result.LastRoundPromptTok)
	}
}

// F7 回归（2026-10-20）：write/reasoning 必须与 cached 同语义累计——
// 轮内流式取最大（cumulative 重报），跨轮独立计费求和；成员维度同步入账。
func TestAccumulateStreamUsage_cacheWriteAndReasoning(t *testing.T) {
	var result EventStreamResult
	meta := ProjectMeta{
		TeamID:          "team-1",
		MemberAgentKeys: map[string]struct{}{"worker-a": {}},
	}
	ev := &trpcevent.Event{Author: "worker-a"}
	// Round 1: prompt=100, write=20, reasoning=15.
	accumulateStreamUsage(&result, ev, meta, 100, 50, 40, 20, 15)
	// Same-round cumulative resend with smaller write/reasoning: keep max.
	accumulateStreamUsage(&result, ev, meta, 100, 55, 40, 10, 5)
	// Round 2 (prompt grows): lock round-1 maxima into prev sums.
	accumulateStreamUsage(&result, ev, meta, 200, 30, 150, 25, 8)
	if result.CacheWriteTok != 45 {
		t.Fatalf("CacheWriteTok = %d, want 45 (max(20,10) + 25)", result.CacheWriteTok)
	}
	if result.ReasoningTok != 23 {
		t.Fatalf("ReasoningTok = %d, want 23 (max(15,5) + 8)", result.ReasoningTok)
	}
	u, ok := result.MemberUsage["worker-a"]
	if !ok {
		t.Fatalf("member usage missing: %+v", result.MemberUsage)
	}
	if u.CacheWriteTokens != 45 || u.ReasoningTokens != 23 {
		t.Fatalf("member write/reasoning = %d/%d, want 45/23", u.CacheWriteTokens, u.ReasoningTokens)
	}
}

func TestAccumulateStreamUsage_memberByAgentKey(t *testing.T) {
	var result EventStreamResult
	meta := ProjectMeta{
		TeamID:          "team-1",
		MemberAgentKeys: map[string]struct{}{"worker-a": {}, "worker-b": {}},
	}
	ev := &trpcevent.Event{
		Author: "worker-b",
		Response: &trpcmodel.Response{
			Usage: &trpcmodel.Usage{
				PromptTokens:     100,
				CompletionTokens: 50,
			},
		},
	}
	accumulateStreamUsage(&result, ev, meta, 100, 50, 30, 0, 0)
	if result.PromptTok != 100 || result.CompletionTok != 50 {
		t.Fatalf("aggregate tokens: in=%d out=%d", result.PromptTok, result.CompletionTok)
	}
	u, ok := result.MemberUsage["worker-b"]
	if !ok || u.PromptTokens != 100 || u.CompletionTokens != 50 {
		t.Fatalf("member usage: %+v ok=%v", result.MemberUsage, ok)
	}
	if u.CachedTokens != 30 {
		t.Fatalf("member CachedTokens = %d, want 30", u.CachedTokens)
	}
}

func TestAccumulateStreamUsage_skipsTeamRootAuthor(t *testing.T) {
	var result EventStreamResult
	meta := ProjectMeta{TeamID: "team-1", MemberAgentKeys: map[string]struct{}{"worker-a": {}}}
	ev := &trpcevent.Event{
		Author: "team-parallel",
		Response: &trpcmodel.Response{
			Usage: &trpcmodel.Usage{PromptTokens: 10, CompletionTokens: 5},
		},
	}
	accumulateStreamUsage(&result, ev, meta, 10, 5, 0, 0, 0)
	if len(result.MemberUsage) != 0 {
		t.Fatalf("expected no member usage for team root author, got %+v", result.MemberUsage)
	}
}

func TestAccumulateStreamUsage_memberMultiRoundSums(t *testing.T) {
	var result EventStreamResult
	meta := ProjectMeta{
		TeamID:          "team-1",
		MemberAgentKeys: map[string]struct{}{"worker-b": {}},
	}
	usageEv := func(p, c, cached int) *trpcevent.Event {
		return &trpcevent.Event{
			Author: "worker-b",
			Response: &trpcmodel.Response{
				Usage: &trpcmodel.Usage{PromptTokens: p, CompletionTokens: c},
			},
		}
	}
	// Two rounds for worker-b: billing totals must sum across rounds.
	accumulateStreamUsage(&result, usageEv(100, 50, 0), meta, 100, 50, 10, 0, 0)
	accumulateStreamUsage(&result, usageEv(200, 30, 0), meta, 200, 30, 20, 0, 0)
	u, ok := result.MemberUsage["worker-b"]
	if !ok {
		t.Fatalf("member usage missing: %+v", result.MemberUsage)
	}
	if u.PromptTokens != 300 || u.CompletionTokens != 80 || u.CachedTokens != 30 {
		t.Fatalf("member multi-round: got %+v, want prompt=300 completion=80 cached=30", u)
	}
}

// TestAccumulateStreamUsage_parallelMemberInterleave 回归（2026-08-27）：并行
// 成员的累计 usage 在单条 consume 流上交错时，轮次边界必须按 author 分轨——
// A(10k)→B(8k)→A(10k 同轮重报） 不得把 A 的第一轮再计一次（虚增 10k 会经
// OnPromptTokensAccumulated 误触 run 预算闸）。
func TestAccumulateStreamUsage_parallelMemberInterleave(t *testing.T) {
	var result EventStreamResult
	meta := ProjectMeta{
		TeamID:          "team-1",
		MemberAgentKeys: map[string]struct{}{"worker-a": {}, "worker-b": {}},
	}
	usageEv := func(author string, p, c int) *trpcevent.Event {
		return &trpcevent.Event{
			Author: author,
			Response: &trpcmodel.Response{
				Usage: &trpcmodel.Usage{PromptTokens: p, CompletionTokens: c},
			},
		}
	}
	accumulateStreamUsage(&result, usageEv("worker-a", 10000, 100), meta, 10000, 100, 0, 0, 0)
	accumulateStreamUsage(&result, usageEv("worker-b", 8000, 80), meta, 8000, 80, 0, 0, 0)
	// A 同轮累计重报（provider 流式重发同轮 usage）：不得触发新轮。
	accumulateStreamUsage(&result, usageEv("worker-a", 10000, 120), meta, 10000, 120, 0, 0, 0)
	if result.PromptTok != 18000 {
		t.Fatalf("PromptTok = %d, want 18000 (A 同轮重报不得双计)", result.PromptTok)
	}
	if result.CompletionTok != 200 {
		t.Fatalf("CompletionTok = %d, want 200 (max(100,120) + 80)", result.CompletionTok)
	}
	ua := result.MemberUsage["worker-a"]
	if ua.PromptTokens != 10000 || ua.CompletionTokens != 120 {
		t.Fatalf("worker-a usage = %+v, want prompt=10000 completion=120", ua)
	}
	ub := result.MemberUsage["worker-b"]
	if ub.PromptTokens != 8000 || ub.CompletionTokens != 80 {
		t.Fatalf("worker-b usage = %+v, want prompt=8000 completion=80", ub)
	}
	// A 进入第二轮（prompt 增长）后再与 B 交错：A 两轮 + B 一轮。
	accumulateStreamUsage(&result, usageEv("worker-a", 12000, 50), meta, 12000, 50, 0, 0, 0)
	accumulateStreamUsage(&result, usageEv("worker-b", 8000, 90), meta, 8000, 90, 0, 0, 0)
	if result.PromptTok != 30000 {
		t.Fatalf("PromptTok = %d, want 30000 (10000+12000+8000)", result.PromptTok)
	}
	if result.CompletionTok != 260 {
		t.Fatalf("CompletionTok = %d, want 260 (120+50+90)", result.CompletionTok)
	}
}

func TestConsumeEventStream_skipsToolResponseInReply(t *testing.T) {
	events := make(chan *trpcevent.Event, 4)
	go func() {
		defer close(events)
		events <- chatChunkEvent("hello", "", true)
		events <- toolResponseEvent(`{"exit_code":1,"output":"fail"}`)
		events <- chatChunkEvent(" world", "", true)
		events <- runnerCompletionEvent()
	}()

	result := ConsumeEventStream(context.Background(), events, ProjectMeta{SessionID: "s1"}, nil, loggateway.NewNoop())
	if got := result.Reply.String(); got != "hello world" {
		t.Fatalf("reply = %q, want %q", got, "hello world")
	}
}

func TestConsumeEventStream_accumulatesDeltaReasoning(t *testing.T) {
	events := make(chan *trpcevent.Event, 3)
	go func() {
		defer close(events)
		events <- chatChunkEvent("", "think-a", true)
		events <- chatChunkEvent("", "think-b", true)
		events <- runnerCompletionEvent()
	}()

	result := ConsumeEventStream(context.Background(), events, ProjectMeta{SessionID: "s1"}, nil, loggateway.NewNoop())
	if got := result.Reasoning.String(); got != "think-athink-b" {
		t.Fatalf("reasoning = %q", got)
	}
}

// S3-fix verification: final (non-partial) aggregated response carries the
// FULL reasoning/content — it must replace, not append to, the accumulated deltas.
func TestConsumeEventStream_finalResponseReplacesReasoning(t *testing.T) {
	events := make(chan *trpcevent.Event, 4)
	go func() {
		defer close(events)
		events <- chatChunkEvent("", "think-a", true)
		events <- chatChunkEvent("", "think-b", true)
		// Final aggregated response carries the complete reasoning.
		events <- finalChatCompletionEvent("", "think-athink-b")
		events <- runnerCompletionEvent()
	}()

	result := ConsumeEventStream(context.Background(), events, ProjectMeta{SessionID: "s1"}, nil, loggateway.NewNoop())
	if got := result.Reasoning.String(); got != "think-athink-b" {
		t.Fatalf("reasoning = %q, want %q", got, "think-athink-b")
	}
}

func TestConsumeEventStream_finalResponseReplacesText(t *testing.T) {
	events := make(chan *trpcevent.Event, 4)
	go func() {
		defer close(events)
		events <- chatChunkEvent("hello", "", true)
		events <- chatChunkEvent(" world", "", true)
		// Final aggregated response carries the complete content.
		events <- finalChatCompletionEvent("hello world", "")
		events <- runnerCompletionEvent()
	}()

	result := ConsumeEventStream(context.Background(), events, ProjectMeta{SessionID: "s1"}, nil, loggateway.NewNoop())
	if got := result.Reply.String(); got != "hello world" {
		t.Fatalf("reply = %q, want %q", got, "hello world")
	}
}

func finalChatCompletionEvent(text, reasoning string) *trpcevent.Event {
	return &trpcevent.Event{
		Author: "agent",
		Response: &trpcmodel.Response{
			Object:    trpcmodel.ObjectTypeChatCompletionChunk,
			IsPartial: false,
			Choices: []trpcmodel.Choice{{
				Message: trpcmodel.Message{
					Content:          text,
					ReasoningContent: reasoning,
				},
			}},
		},
	}
}

func chatChunkEvent(text, reasoning string, partial bool) *trpcevent.Event {
	return &trpcevent.Event{
		Author: "agent",
		Response: &trpcmodel.Response{
			Object:    trpcmodel.ObjectTypeChatCompletionChunk,
			IsPartial: partial,
			Choices: []trpcmodel.Choice{{
				Delta: trpcmodel.Message{
					Content:          text,
					ReasoningContent: reasoning,
				},
			}},
			Timestamp: time.Now(),
		},
	}
}

func toolResponseEvent(content string) *trpcevent.Event {
	return &trpcevent.Event{
		Author: "tool",
		Response: &trpcmodel.Response{
			Object: trpcmodel.ObjectTypeToolResponse,
			Choices: []trpcmodel.Choice{{
				Message: trpcmodel.Message{
					ToolID:  "tc1",
					Content: content,
				},
			}},
		},
	}
}

func runnerCompletionEvent() *trpcevent.Event {
	return &trpcevent.Event{
		Response: &trpcmodel.Response{
			Object: trpcmodel.ObjectTypeRunnerCompletion,
			Done:   true,
		},
	}
}

// runnerCompletionWithUsageEvent builds a RunnerCompletion event carrying the
// authoritative final usage payload (most accurate source).
func runnerCompletionWithUsageEvent(promptTok, completionTok int) *trpcevent.Event {
	return &trpcevent.Event{
		Response: &trpcmodel.Response{
			Object: trpcmodel.ObjectTypeRunnerCompletion,
			Done:   true,
			Usage: &trpcmodel.Usage{
				PromptTokens:     promptTok,
				CompletionTokens: completionTok,
			},
		},
	}
}

// streamingUsageEvent builds a partial chat.completion chunk carrying interim usage.
func streamingUsageEvent(promptTok, completionTok int) *trpcevent.Event {
	return &trpcevent.Event{
		Author: "agent",
		Response: &trpcmodel.Response{
			Object:    trpcmodel.ObjectTypeChatCompletionChunk,
			IsPartial: true,
			Usage: &trpcmodel.Usage{
				PromptTokens:     promptTok,
				CompletionTokens: completionTok,
			},
		},
	}
}

// responseErrorEvent simulates the framework's mid-flight error path which
// suppresses the final chat.completion event (TECH-DEBT(usage-source)).
func responseErrorEvent(msg string) *trpcevent.Event {
	return &trpcevent.Event{
		Response: &trpcmodel.Response{
			Object: trpcmodel.ObjectTypeChatCompletionChunk,
			Error:  &trpcmodel.ResponseError{Message: msg},
		},
	}
}

// --- UsageSource tracking tests (Problem 5) ---

// TestConsumeEventStream_usageSourceRunnerCompletion verifies that when the
// RunnerCompletion event carries the final usage payload, UsageSource is set
// to "runner_completion" (authoritative source).
func TestConsumeEventStream_usageSourceRunnerCompletion(t *testing.T) {
	events := make(chan *trpcevent.Event, 2)
	go func() {
		defer close(events)
		events <- streamingUsageEvent(10, 5) // interim streaming usage
		events <- runnerCompletionWithUsageEvent(100, 50)
	}()

	result := ConsumeEventStream(context.Background(), events, ProjectMeta{SessionID: "s1"}, nil, loggateway.NewNoop())
	if result.UsageSource != "runner_completion" {
		t.Fatalf("UsageSource=%q want %q", result.UsageSource, "runner_completion")
	}
	if result.PromptTok != 100 || result.CompletionTok != 50 {
		t.Fatalf("tokens: prompt=%d completion=%d want 100/50", result.PromptTok, result.CompletionTok)
	}
}

// TestConsumeEventStream_usageSourceStreaming verifies that when only streaming
// usage is observed (no RunnerCompletion usage), UsageSource="streaming".
func TestConsumeEventStream_usageSourceStreaming(t *testing.T) {
	events := make(chan *trpcevent.Event, 2)
	go func() {
		defer close(events)
		events <- streamingUsageEvent(20, 8)
		events <- runnerCompletionEvent() // no usage payload
	}()

	result := ConsumeEventStream(context.Background(), events, ProjectMeta{SessionID: "s1"}, nil, loggateway.NewNoop())
	if result.UsageSource != "streaming" {
		t.Fatalf("UsageSource=%q want %q", result.UsageSource, "streaming")
	}
	if result.PromptTok != 20 || result.CompletionTok != 8 {
		t.Fatalf("tokens: prompt=%d completion=%d want 20/8", result.PromptTok, result.CompletionTok)
	}
}

// TestConsumeEventStream_usageSourceEmptyOnError covers the TECH-DEBT path:
// when the stream errors mid-flight, the framework suppresses the final
// chat.completion event carrying usage. UsageSource remains "" to signal
// the missing usage for observability/diagnostics. Downstream
// EstimateTokensIfMissing will estimate from text (UsageSource="estimated").
func TestConsumeEventStream_usageSourceEmptyOnError(t *testing.T) {
	events := make(chan *trpcevent.Event, 2)
	go func() {
		defer close(events)
		events <- chatChunkEvent("partial reply", "", true)
		events <- responseErrorEvent("context deadline exceeded")
	}()

	result := ConsumeEventStream(context.Background(), events, ProjectMeta{SessionID: "s1"}, nil, loggateway.NewNoop())
	if result.UsageSource != "" {
		t.Fatalf("UsageSource=%q want empty (TECH-DEBT path: framework suppresses usage on error)", result.UsageSource)
	}
	if !result.HasError {
		t.Fatal("HasError should be true on error event")
	}
	if result.Reply.String() != "partial reply" {
		t.Fatalf("reply=%q want %q", result.Reply.String(), "partial reply")
	}
}

func TestConsumeEventStream_RunnerCompletionPreservesMultiRoundTotalsAndAnthropicCacheOccupancy(t *testing.T) {
	events := make(chan *trpcevent.Event, 4)
	go func() {
		defer close(events)
		// Round 1 (e.g. tool call): 1000 input + 500 cache_read + 200 cache_write = 1700 normalized input, 100 out
		events <- &trpcevent.Event{
			Author: "agent",
			Response: &trpcmodel.Response{
				Object: trpcmodel.ObjectTypeChatCompletion,
				Usage: &trpcmodel.Usage{
					PromptTokens:     1000,
					CompletionTokens: 100,
					PromptTokensDetails: trpcmodel.PromptTokensDetails{
						CachedTokens:        500,
						CacheReadTokens:     500,
						CacheCreationTokens: 200,
					},
				},
			},
		}
		// Round 2 (final answer): 400 input + 1800 cache_read = 2200 normalized input, 80 out
		// (PromptTokens dropped 1000 -> 400 or normalized 1700 -> 2200; distinct round via new usage)
		events <- &trpcevent.Event{
			Author: "agent",
			Response: &trpcmodel.Response{
				Object: trpcmodel.ObjectTypeChatCompletion,
				Usage: &trpcmodel.Usage{
					PromptTokens:     400,
					CompletionTokens: 80,
					PromptTokensDetails: trpcmodel.PromptTokensDetails{
						CachedTokens:    1800,
						CacheReadTokens: 1800,
					},
				},
			},
		}
		// RunnerCompletion carries only final round usage (Anthropic shape: PromptTokens=400, CacheReadTokens=1800)
		events <- &trpcevent.Event{
			Author: "agent",
			Response: &trpcmodel.Response{
				Object: trpcmodel.ObjectTypeRunnerCompletion,
				Done:   true,
				Usage: &trpcmodel.Usage{
					PromptTokens:     400,
					CompletionTokens: 80,
					PromptTokensDetails: trpcmodel.PromptTokensDetails{
						CachedTokens:    1800,
						CacheReadTokens: 1800,
					},
				},
			},
		}
	}()

	result := ConsumeEventStream(context.Background(), events, ProjectMeta{SessionID: "s-anth"}, nil, loggateway.NewNoop())
	// Multi-round totals must NOT be clobbered by single-round RunnerCompletion!
	if result.PromptTok != 3900 {
		t.Fatalf("PromptTok=%d, want 3900 (1700 + 2200)", result.PromptTok)
	}
	if result.CompletionTok != 180 {
		t.Fatalf("CompletionTok=%d, want 180 (100 + 80)", result.CompletionTok)
	}
	if result.CachedTok != 2300 {
		t.Fatalf("CachedTok=%d, want 2300 (500 + 1800)", result.CachedTok)
	}
	if result.CacheWriteTok != 200 {
		t.Fatalf("CacheWriteTok=%d, want 200", result.CacheWriteTok)
	}
	// Context occupancy must include Anthropic cache_read (400 + 1800 = 2200), not raw 400!
	if result.LastRoundPromptTok != 2200 {
		t.Fatalf("LastRoundPromptTok=%d, want 2200 (normalized Anthropic final round)", result.LastRoundPromptTok)
	}
	if result.LastRoundCompletionTok != 80 {
		t.Fatalf("LastRoundCompletionTok=%d, want 80", result.LastRoundCompletionTok)
	}
}
