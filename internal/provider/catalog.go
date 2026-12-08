package provider

import (
	"encoding/json"
	"fmt"
	"strings"

	"aranea-agents/internal/biz"
)

// ModelCatalogInput is the provider-model slice needed to build a runtime model config (no biz import).
type ModelCatalogInput struct {
	Model      string
	ConfigJSON string
}

// RetryConfig holds retry configuration for provider HTTP calls.
type RetryConfig struct {
	MaxAttempts int // default -1 (infinite). 0 = disabled, -1 = infinite, >0 = finite attempts
	BaseDelayMs int // default 1000
	MaxDelayMs  int // default 30000
}

// CBConfig holds circuit-breaker configuration for provider HTTP calls.
type CBConfig struct {
	Enabled          bool // default false
	FailureThreshold int  // default 3
	RecoverySec      int  // default 30
}

// HAConfig holds high-availability configuration for provider models.
type HAConfig struct {
	Mode         string
	Candidates   []HACandidateConfig
	HedgeDelayMs int
}

// CacheConfig holds prompt-caching configuration for provider models.
// For provider_type=="anthropic" rows, unset flags default to true
// (ADR cache-anthropic-default-on); every other provider defaults to false.
type CacheConfig struct {
	SystemPrompt bool
	Tools        bool
	Messages     bool
}

// ProviderModelConfig holds the resolved connection parameters parsed from a
// provider-model catalog row. It is NOT "the config of the catalog" — it is
// "the model config derived from a catalog entry".
type ProviderModelConfig struct {
	ProviderType         string
	Variant              string
	BaseURL              string
	APIKey               string
	ModelAPI             string
	SecretID             string
	SecretKey            string
	AWSRegion            string
	EnableTokenTailoring bool
	// TokenTailoringStrategy selects the tailoring strategy: "middle-out" (default), "head-out", "tail-out".
	// Underscore form ("middle_out") is also accepted.
	TokenTailoringStrategy string
	// TokenTailoringSafetyMargin is the safety margin ratio (0.0–1.0) for token counting inaccuracies.
	TokenTailoringSafetyMargin float64
	ContextWindow              int
	MaxInputTokens             int
	OptimizeForCache           bool
	ReasoningBackfill          bool
	ShowToolCallDelta          bool
	Cache                      CacheConfig
	KeepAliveMinutes           int
	ChannelBufferSize          int
	HA                         HAConfig
	RateLimitRPM               int
	Capabilities               biz.ModelCapabilities
	Retry                      RetryConfig
	CB                         CBConfig
}

type HACandidateConfig struct {
	Name         string `json:"name"`
	ProviderType string `json:"provider_type"`
	BaseURL      string `json:"base_url"`
	APIKey       string `json:"api_key"`
}

type catalogConfigJSON struct {
	ProviderType                   string                `json:"provider_type"`
	Variant                        string                `json:"variant"`
	APIBaseURL                     string                `json:"api_base_url"`
	APIKey                         string                `json:"api_key"`
	SecretID                       string                `json:"secret_id"`
	SecretKey                      string                `json:"secret_key"`
	AWSRegion                      string                `json:"aws_region"`
	EnableTokenTailoring           *bool                 `json:"enable_token_tailoring"`
	TokenTailoringStrategy         string                `json:"token_tailoring_strategy"`
	TokenTailoringSafetyMargin     float64               `json:"token_tailoring_safety_margin"`
	ContextWindowK                 int                   `json:"context_window_k"`
	MaxInputTokens                 int                   `json:"max_input_tokens"`
	OptimizeForCache               *bool                 `json:"optimize_for_cache"`
	ReasoningBackfill              *bool                 `json:"reasoning_content_backfill"`
	ShowToolCallDelta              *bool                 `json:"show_tool_call_delta"`
	CacheSystemPrompt              *bool                 `json:"cache_system_prompt"`
	CacheTools                     *bool                 `json:"cache_tools"`
	CacheMessages                  *bool                 `json:"cache_messages"`
	KeepAliveMinutes               int                   `json:"keep_alive_minutes"`
	ChannelBufferSize              int                   `json:"channel_buffer_size"`
	HAMode                         string                `json:"ha_mode"`
	HACandidates                   []HACandidateConfig   `json:"ha_candidates"`
	HAHedgeDelayMs                 int                   `json:"ha_hedge_delay_ms"`
	RateLimitRPM                   int                   `json:"rate_limit_rpm"`
	Capabilities                   biz.ModelCapabilities `json:"capabilities"`
	RetryMaxAttempts               *int                  `json:"retry_max_attempts"`
	RetryBaseDelayMs               int                   `json:"retry_base_delay_ms"`
	RetryMaxDelayMs                int                   `json:"retry_max_delay_ms"`
	CircuitBreakerEnabled          bool                  `json:"circuit_breaker_enabled"`
	CircuitBreakerFailureThreshold int                   `json:"circuit_breaker_failure_threshold"`
	CircuitBreakerRecoverySec      int                   `json:"circuit_breaker_recovery_sec"`
}

func ResolveModelConfig(in ModelCatalogInput) (ProviderModelConfig, error) {
	base := strings.TrimSpace(in.Model)
	if base == "" {
		return ProviderModelConfig{}, fmt.Errorf("provider model: empty model id")
	}
	raw := strings.TrimSpace(in.ConfigJSON)
	if raw == "" {
		return ProviderModelConfig{ModelAPI: base}, nil
	}
	var c catalogConfigJSON
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return ProviderModelConfig{}, fmt.Errorf("%w: %w", ErrInvalidConfigJSON, err)
	}
	return catalogConfigToConfig(c, base), nil
}

func catalogConfigToConfig(c catalogConfigJSON, modelAPI string) ProviderModelConfig {
	cfg := ProviderModelConfig{
		ProviderType:      strings.TrimSpace(c.ProviderType),
		Variant:           strings.TrimSpace(c.Variant),
		BaseURL:           strings.TrimRight(strings.TrimSpace(c.APIBaseURL), "/"),
		APIKey:            strings.TrimSpace(c.APIKey),
		ModelAPI:          modelAPI,
		SecretID:          strings.TrimSpace(c.SecretID),
		SecretKey:         strings.TrimSpace(c.SecretKey),
		AWSRegion:         strings.TrimSpace(c.AWSRegion),
		MaxInputTokens:    c.MaxInputTokens,
		KeepAliveMinutes:  c.KeepAliveMinutes,
		ChannelBufferSize: c.ChannelBufferSize,
		RateLimitRPM:      c.RateLimitRPM,
		Capabilities:      c.Capabilities,
		// HA
		HA: HAConfig{
			Mode:         strings.TrimSpace(c.HAMode),
			Candidates:   c.HACandidates,
			HedgeDelayMs: c.HAHedgeDelayMs,
		},
		// Retry
		Retry: RetryConfig{
			MaxAttempts: resolveRetryMaxAttempts(c.RetryMaxAttempts),
			BaseDelayMs: c.RetryBaseDelayMs,
			MaxDelayMs:  c.RetryMaxDelayMs,
		},
		// Circuit breaker
		CB: CBConfig{
			Enabled:          c.CircuitBreakerEnabled,
			FailureThreshold: c.CircuitBreakerFailureThreshold,
			RecoverySec:      c.CircuitBreakerRecoverySec,
		},
	}
	// 显式配置优先；未配置但有窗口数据时默认启用 tailoring（截断优于 API 上下文溢出硬错误）。
	if c.EnableTokenTailoring != nil {
		cfg.EnableTokenTailoring = *c.EnableTokenTailoring
	} else {
		cfg.EnableTokenTailoring = c.ContextWindowK > 0
	}
	cfg.TokenTailoringStrategy = strings.TrimSpace(c.TokenTailoringStrategy)
	cfg.TokenTailoringSafetyMargin = c.TokenTailoringSafetyMargin
	if c.ContextWindowK > 0 {
		cfg.ContextWindow = c.ContextWindowK * 1000
	}
	if c.OptimizeForCache != nil {
		cfg.OptimizeForCache = *c.OptimizeForCache
	}
	if c.ReasoningBackfill != nil {
		cfg.ReasoningBackfill = *c.ReasoningBackfill
	}
	if c.ShowToolCallDelta != nil {
		cfg.ShowToolCallDelta = *c.ShowToolCallDelta
	}
	if c.CacheSystemPrompt != nil {
		cfg.Cache.SystemPrompt = *c.CacheSystemPrompt
	} else if isAnthropicProviderType(c.ProviderType) {
		cfg.Cache.SystemPrompt = true
	}
	if c.CacheTools != nil {
		cfg.Cache.Tools = *c.CacheTools
	} else if isAnthropicProviderType(c.ProviderType) {
		cfg.Cache.Tools = true
	}
	if c.CacheMessages != nil {
		cfg.Cache.Messages = *c.CacheMessages
	} else if isAnthropicProviderType(c.ProviderType) {
		cfg.Cache.Messages = true
	}
	return cfg
}

// isAnthropicProviderType reports whether the catalog row targets the
// Anthropic Messages API. Anthropic prompt caching (cache_breakpoints on
// system/tools/messages) defaults ON for such rows when the flags are unset
// (P1 cache-enable, ADR cache-anthropic-default-on, 2026-10-20): long
// multi-turn prompts otherwise pay full input price every turn. Operators
// can opt out per model via cache_system_prompt=false etc. — e.g. legacy
// Claude 2.x endpoints that reject cache_control.
func isAnthropicProviderType(pt string) bool {
	return strings.EqualFold(strings.TrimSpace(pt), "anthropic")
}

// defaultRetryMaxAttempts returns the effective MaxAttempts value. When the
// catalog config doesn't specify retry_max_attempts (0), we default to -1
// (infinite retry) per the No-Timeout principle: LLM transient failures
// (5xx / 429 / network) should be retried with exponential backoff until
// success or user-initiated cancel. Callers who want to disable retry can
// explicitly set retry_max_attempts=0 in the model config JSON.
//
// 前提条件：无限重试依赖调用方设置 context 超时（通过 TimeoutPolicy 或
// http.Client.Timeout）。所有调用路径（wire.go 中所有 RoundTrip 均设置了
// http.Client.Timeout；buildProviderOptions 中 timeoutTransport 注入超时）
// 都满足此前提条件。若新增调用路径未设置超时，将导致 goroutine 永久阻塞。
func resolveRetryMaxAttempts(configured *int) int {
	if configured == nil {
		return -1
	}
	return *configured
}

func defaultRetryMaxAttempts(configured int) int {
	if configured == 0 {
		return -1
	}
	return configured
}

func hasExplicitCapabilities(c biz.ModelCapabilities) bool {
	return c.Text || c.Vision || c.Audio || c.File || c.ToolCall || c.Cache || c.Thinking || c.TextOnly
}
