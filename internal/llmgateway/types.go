package llmgateway

import (
	"encoding/json"
	"time"
)

// Protocol identifies an LLM wire API dialect supported by the unified gateway.
type Protocol string

const (
	ProtoOpenAIChat      Protocol = "openai-chat"
	ProtoOpenAIResponses Protocol = "openai-responses"
	ProtoAnthropic       Protocol = "anthropic"
	ProtoGemini          Protocol = "gemini"
)

// AuthSourceKind classifies an upstream provider's credential source.
// Compliance red line (ADR-88 D3 / credits.go): only compliant API keys,
// enterprise coding plans, and self-hosted local models are permitted.
type AuthSourceKind string

const (
	AuthAPIKey     AuthSourceKind = "api_key"
	AuthCodingPlan AuthSourceKind = "coding_plan"
	AuthLocalModel AuthSourceKind = "local_model"
)

// RoutingStrategy determines how a routing group orders healthy members.
type RoutingStrategy string

const (
	StrategyOrder  RoutingStrategy = "order"
	StrategyRotate RoutingStrategy = "rotate"
	StrategyUsage  RoutingStrategy = "usage"
	StrategyPace   RoutingStrategy = "pace"
	// StrategySmart 先用额度最快重置的套餐（过期作废的先花），额度未知的其次，按量计费的放最后。
	StrategySmart RoutingStrategy = "smart"
)

// UsageScope 说一个上游成员能给谁用（由条款决定，调用方不能放宽）。
type UsageScope string

const (
	// ScopeAny：API Key 与本地模型，平台 Agent 与编码工具都能用。
	ScopeAny UsageScope = ""
	// ScopeCodingCLI：编码套餐，条款只允许在编码工具里用（aranea 自己的 Agent 不能用）。
	ScopeCodingCLI UsageScope = "coding_cli"
)

// KeyPurpose 说一把虚拟密钥替谁调用模型。
type KeyPurpose string

const (
	// PurposePlatform：aranea 自己的 Agent 与后台（默认；加这一列之前发的旧密钥也按它算）。
	PurposePlatform KeyPurpose = ""
	// PurposeCodingCLI：运行台/派活里启动的编码命令行（Claude Code、Codex、Gemini CLI）。
	PurposeCodingCLI KeyPurpose = "coding_cli"
	// PurposeLAN：分享给局域网里的其他人或设备。
	PurposeLAN KeyPurpose = "lan"
)

// MemberPolicy 收拢一个成员的合规与额度事实（让 UpstreamMember 不超过 15 个字段）。
// Scope 与 Personal 在登记时由 AuthKind 推出，调用方传什么都会被覆盖。
type MemberPolicy struct {
	Scope          UsageScope `json:"scope,omitempty"`
	Personal       bool       `json:"personal,omitempty"`         // 个人套餐：不对局域网共享
	QuotaSource    string     `json:"quota_source,omitempty"`     // zhipu = 官方额度接口；self = 网关自己记
	QuotaUpdatedAt time.Time  `json:"quota_updated_at,omitempty"` // 零值 = 额度未知
}

// CanonicalToolCall represents a single model-invoked tool call across protocols.
type CanonicalToolCall struct {
	Index     int             `json:"index,omitempty"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// CanonicalMessage is the normalized conversation turn shared by all translators.
type CanonicalMessage struct {
	Role       string              `json:"role"` // system | user | assistant | tool
	Content    string              `json:"content,omitempty"`
	Reasoning  string              `json:"reasoning,omitempty"`
	ToolCalls  []CanonicalToolCall `json:"tool_calls,omitempty"`
	ToolCallID string              `json:"tool_call_id,omitempty"`
	ToolName   string              `json:"tool_name,omitempty"`
}

// CanonicalToolDef describes an available tool function across protocols.
type CanonicalToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// CanonicalRequest is the protocol-agnostic representation of an LLM call.
type CanonicalRequest struct {
	Model          string             `json:"model"`
	System         string             `json:"system,omitempty"`
	Messages       []CanonicalMessage `json:"messages"`
	Tools          []CanonicalToolDef `json:"tools,omitempty"`
	Stream         bool               `json:"stream,omitempty"`
	MaxTokens      int                `json:"max_tokens,omitempty"`
	Temperature    *float64           `json:"temperature,omitempty"`
	TopP           *float64           `json:"top_p,omitempty"`
	ReasoningLevel string             `json:"reasoning_effort,omitempty"`
	SessionID      string             `json:"-"`
	ClientAgent    string             `json:"-"`
}

// Usage captures normalized six-dimensional token counts for Aranea's micro-USD ledger.
type Usage struct {
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	CacheReadTokens  int64 `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int64 `json:"cache_write_tokens,omitempty"`
	ReasoningTokens  int64 `json:"reasoning_tokens,omitempty"`
}

// CanonicalResponse is the normalized non-streaming response.
type CanonicalResponse struct {
	ID           string              `json:"id"`
	Model        string              `json:"model"`
	Content      string              `json:"content,omitempty"`
	Reasoning    string              `json:"reasoning,omitempty"`
	ToolCalls    []CanonicalToolCall `json:"tool_calls,omitempty"`
	FinishReason string              `json:"finish_reason,omitempty"`
	Usage        Usage               `json:"usage"`
}

// StreamChunk is one normalized incremental SSE event.
type StreamChunk struct {
	ID             string              `json:"id,omitempty"`
	Model          string              `json:"model,omitempty"`
	DeltaText      string              `json:"delta_text,omitempty"`
	DeltaReason    string              `json:"delta_reasoning,omitempty"`
	ToolCalls      []CanonicalToolCall `json:"tool_calls,omitempty"`
	FinishReason   string              `json:"finish_reason,omitempty"`
	Usage          *Usage              `json:"usage,omitempty"`
	Done           bool                `json:"done,omitempty"`
	FlushToolCalls bool                `json:"-"`
}

// MemberPricing holds per-1M-token micro-USD pricing for an UpstreamMember.
type MemberPricing struct {
	InputMicroUSD   int64 `json:"input_micro_usd,omitempty"`
	OutputMicroUSD  int64 `json:"output_micro_usd,omitempty"`
	CacheReadMicro  int64 `json:"cache_read_micro,omitempty"`
	CacheWriteMicro int64 `json:"cache_write_micro,omitempty"`
}

// UpstreamMember describes one compliant upstream model endpoint (<=15 fields, AS-COG-01).
type UpstreamMember struct {
	ID             string         `json:"id"`
	WorkspaceID    string         `json:"workspace_id,omitempty"` // "" = platform shared; non-empty = tenant scoped
	ProviderName   string         `json:"provider_name"`
	Protocol       Protocol       `json:"protocol"`
	BaseURL        string         `json:"base_url"`
	APIKey         string         `json:"-"`
	Model          string         `json:"model"`
	AuthKind       AuthSourceKind `json:"auth_kind"`
	Unredacted     bool           `json:"unredacted,omitempty"`
	RPM            int            `json:"rpm,omitempty"`
	RemainingRatio float64        `json:"remaining_ratio,omitempty"`
	WindowResetAt  time.Time      `json:"window_reset_at,omitempty"`
	Pricing        MemberPricing  `json:"pricing,omitempty"`
	Policy         MemberPolicy   `json:"policy,omitempty"`
}

// RoutingGroup pools multiple compliant UpstreamMembers behind one logical model ID.
type RoutingGroup struct {
	ID            string          `json:"id"`
	WorkspaceID   string          `json:"workspace_id,omitempty"`
	Strategy      RoutingStrategy `json:"strategy"`
	Members       []string        `json:"members"`
	CacheSticky   bool            `json:"cache_sticky"`
	StickyTTL     time.Duration   `json:"sticky_ttl,omitempty"`
	IntentRouting bool            `json:"intent_routing,omitempty"`
	FastMemberID  string          `json:"fast_member_id,omitempty"`
	StrongMember  string          `json:"strong_member_id,omitempty"`
}

// UsageTiming groups latency and routing telemetry inside UsageEvent (keeps UsageEvent <=15 fields).
type UsageTiming struct {
	LatencyMs             int64  `json:"latency_ms"`
	TTFTMs                int64  `json:"ttft_ms"`
	RedactedCount         int    `json:"redacted_count"`
	FallbackTries         int    `json:"fallback_tries"`
	IntentLabel           string `json:"intent_label,omitempty"`
	ProviderName          string `json:"provider_name,omitempty"`
	RouteTier             string `json:"route_tier,omitempty"`
	PrimaryModel          string `json:"primary_model,omitempty"`
	PrimaryEquivCostMicro int64  `json:"primary_equiv_cost_micro,omitempty"`
	PrimaryCacheReadMicro int64  `json:"primary_cache_read_micro,omitempty"`
}

// UsageEvent records one completed gateway request for metering and audit (<=15 fields, AS-COG-01).
type UsageEvent struct {
	Timestamp    time.Time   `json:"timestamp"`
	WorkspaceID  string      `json:"workspace_id"`
	TaskID       string      `json:"task_id,omitempty"`
	AgentKey     string      `json:"agent_key,omitempty"`
	Requested    string      `json:"requested_model"`
	ServedMember string      `json:"served_member"`
	ServedModel  string      `json:"served_model"`
	ProtocolIn   Protocol    `json:"protocol_in"`
	ProtocolOut  Protocol    `json:"protocol_out"`
	Usage        Usage       `json:"usage"`
	CostMicroUSD int64       `json:"cost_micro_usd"`
	Timing       UsageTiming `json:"timing"`
	StatusCode   int         `json:"status_code"`
}
