package llmgateway

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/fleet"
	"aranea-agents/internal/biz/usage"
	"aranea-agents/pkg/loggateway"

	"github.com/google/uuid"
)

// UsageSink receives completed gateway inference events with request context
// so callers can persist token usage and record small-model / cache savings.
type UsageSink func(ctx context.Context, ev UsageEvent)

// SetUsageSink attaches an optional callback invoked for every completed request.
func (g *Gateway) SetUsageSink(sink UsageSink) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.usageSink = sink
	g.mu.Unlock()
}

// UsageEventRecorder is the narrow write port satisfied by *usage.Usecase.
type UsageEventRecorder interface {
	RecordTokenUsageEvent(ctx context.Context, e usage.TokenUsageEvent) (usage.TokenUsageEvent, error)
}

// NewUsageAndSavingsSink returns a UsageSink that persists completed gateway
// requests into Aranea's token usage ledger AND records quantified savings in
// SmallModelSavingsLedger whenever a cheaper/local route or cache hit beats
// the primary route's cost.
func NewUsageAndSavingsSink(
	recorder UsageEventRecorder,
	savings *fleet.SmallModelSavingsLedger,
	lg loggateway.Logger,
) UsageSink {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	logger := lg.With(loggateway.Domain("llmgateway"))
	return func(ctx context.Context, ev UsageEvent) {
		if recorder != nil {
			now := ev.Timestamp
			if now.IsZero() {
				now = time.Now().UTC()
			}
			providerCode := strings.TrimSpace(ev.Timing.ProviderName)
			if providerCode == "" {
				providerCode = string(ev.ProtocolOut)
			}
			meta, _ := json.Marshal(map[string]any{
				"source":          "llm_gateway",
				"requested_model": ev.Requested,
				"served_member":   ev.ServedMember,
				"protocol_in":     string(ev.ProtocolIn),
				"protocol_out":    string(ev.ProtocolOut),
				"route_tier":      ev.Timing.RouteTier,
				"intent_label":    ev.Timing.IntentLabel,
				"redacted_count":  ev.Timing.RedactedCount,
				"fallback_tries":  ev.Timing.FallbackTries,
			})
			status := "ok"
			if ev.StatusCode >= 400 {
				status = "error"
			}
			recCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			_, err := recorder.RecordTokenUsageEvent(recCtx, usage.TokenUsageEvent{
				ID:                 uuid.NewString(),
				OccurredAt:         now.Format(time.RFC3339),
				DateKey:            now.Format("2006-01-02"),
				HourKey:            now.Format("2006-01-02T15"),
				WorkspaceID:        ev.WorkspaceID,
				AgentKey:           ev.AgentKey,
				MessageID:          ev.TaskID,
				ProviderCode:       providerCode,
				ModelAPIID:         ev.ServedModel,
				ModelDisplayName:   ev.ServedModel,
				UsageKind:          usage.KindChatTurn,
				CallCount:          1,
				InputTokens:        int(ev.Usage.InputTokens),
				OutputTokens:       int(ev.Usage.OutputTokens),
				CachedInputTokens:  int(ev.Usage.CacheReadTokens),
				CacheWriteTokens:   int(ev.Usage.CacheWriteTokens),
				ReasoningTokens:    int(ev.Usage.ReasoningTokens),
				TotalTokens:        int(ev.Usage.InputTokens + ev.Usage.OutputTokens),
				TotalCostMicroUSD:  ev.CostMicroUSD,
				LatencyMS:          int(ev.Timing.LatencyMs),
				TimeToFirstTokenMS: int(ev.Timing.TTFTMs),
				Status:             status,
				MetadataJSON:       string(meta),
			})
			cancel()
			if err != nil {
				logger.Warn("gateway usage sink record failed",
					loggateway.Str("served_member", ev.ServedMember),
					loggateway.Err(err))
			}
		}

		if savings != nil && shouldRecordSavings(ev) {
			purpose := strings.TrimSpace(ev.Timing.IntentLabel)
			if purpose == "" {
				purpose = ev.Timing.RouteTier
			}
			if purpose == "" {
				purpose = "routing"
			}
			mainModel := ev.Timing.PrimaryModel
			if mainModel == "" {
				mainModel = ev.Requested
			}
			savings.Record(fleet.SmallModelJob{
				ID:                    uuid.NewString(),
				WorkspaceID:           ev.WorkspaceID,
				Purpose:               purpose,
				SmallModel:            ev.ServedModel,
				MainModel:             mainModel,
				InputTokens:           ev.Usage.InputTokens,
				OutputTokens:          ev.Usage.OutputTokens,
				MainContextTokens:     ev.Usage.CacheReadTokens,
				SmallCostMicroUSD:     ev.CostMicroUSD,
				MainEquivCostMicroUSD: ev.Timing.PrimaryEquivCostMicro,
				RecordedAt:            ev.Timestamp,
			}, ev.Timing.PrimaryCacheReadMicro, ev.Timing.RouteTier != "cache_hit" && ev.Usage.CacheReadTokens > 0)
		}
	}
}

func shouldRecordSavings(ev UsageEvent) bool {
	if ev.Timing.PrimaryEquivCostMicro > ev.CostMicroUSD {
		return true
	}
	return ev.Timing.RouteTier != "" && ev.Timing.RouteTier != "primary" &&
		ev.Usage.CacheReadTokens > 0 && ev.Timing.PrimaryCacheReadMicro > 0
}

func (g *Gateway) populateSavingsTiming(
	workspaceID string,
	routeRes RouteResult,
	served UpstreamMember,
	u Usage,
	actualCost int64,
	timing *UsageTiming,
) {
	if timing == nil {
		return
	}
	if routeRes.RedirectedTo != "" {
		timing.RouteTier = "local_redirect"
	}
	if routeRes.GroupID != "" {
		if primary, ok := g.router.PrimaryMemberForGroup(workspaceID, routeRes.GroupID); ok && primary.ID != served.ID {
			equiv := computeCostMicroUSD(primary, u)
			if equiv > actualCost {
				timing.PrimaryModel = primary.Model
				timing.PrimaryEquivCostMicro = equiv
				timing.PrimaryCacheReadMicro = primary.Pricing.CacheReadMicro
				if timing.RouteTier == "" {
					timing.RouteTier = "fast"
				}
				return
			}
		}
	}
	// Cache hit savings against uncached primary input pricing.
	if u.CacheReadTokens > 0 && served.Pricing.InputMicroUSD > served.Pricing.CacheReadMicro {
		uncachedEquiv := computeUncachedCostMicroUSD(served, u)
		if uncachedEquiv > actualCost {
			timing.PrimaryModel = served.Model
			timing.PrimaryEquivCostMicro = uncachedEquiv
			timing.PrimaryCacheReadMicro = served.Pricing.CacheReadMicro
			if timing.RouteTier == "" {
				timing.RouteTier = "cache_hit"
			}
			return
		}
	}
	if timing.RouteTier == "" {
		timing.RouteTier = "primary"
	}
}

func computeUncachedCostMicroUSD(m UpstreamMember, u Usage) int64 {
	totalInput := u.InputTokens
	if m.Protocol == ProtoAnthropic {
		totalInput += u.CacheReadTokens
	}
	total := (totalInput * m.Pricing.InputMicroUSD) +
		(u.OutputTokens * m.Pricing.OutputMicroUSD) +
		(u.CacheWriteTokens * m.Pricing.CacheWriteMicro)
	return total / 1_000_000
}

// ModelCatalogBridge synchronizes DB-backed llm_provider_models into llmgateway.Router.
type ModelCatalogBridge struct {
	router *Router
	reader biz.LlmProviderModelReader
	crypto *biz.CredentialCrypto
	lg     loggateway.Logger
}

// NewModelCatalogBridge constructs a catalog-to-gateway sync bridge.
func NewModelCatalogBridge(
	router *Router,
	reader biz.LlmProviderModelReader,
	crypto *biz.CredentialCrypto,
	lg loggateway.Logger,
) *ModelCatalogBridge {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &ModelCatalogBridge{
		router: router,
		reader: reader,
		crypto: crypto,
		lg:     lg.With(loggateway.Domain("llmgateway")),
	}
}

// Sync reads enabled provider models from the catalog and registers compliant members.
func (b *ModelCatalogBridge) Sync(ctx context.Context) (registered int, skipped int, err error) {
	if b == nil || b.router == nil || b.reader == nil {
		return 0, 0, nil
	}
	return syncFromModelCatalog(ctx, b.router, b.reader, b.crypto, b.lg)
}

// SyncFromModelCatalog translates enabled DB llm_provider_models rows into compliant
// llmgateway.UpstreamMember entries and registers them on router.
func SyncFromModelCatalog(
	ctx context.Context,
	router *Router,
	reader biz.LlmProviderModelReader,
	crypto *biz.CredentialCrypto,
) (registered int, skipped int, err error) {
	return syncFromModelCatalog(ctx, router, reader, crypto, loggateway.NewNoop())
}

func syncFromModelCatalog(
	ctx context.Context,
	router *Router,
	reader biz.LlmProviderModelReader,
	crypto *biz.CredentialCrypto,
	lg loggateway.Logger,
) (registered int, skipped int, err error) {
	if router == nil || reader == nil {
		return 0, 0, nil
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	models, err := reader.ListProviderModels(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("llmgateway list catalog models: %w", err)
	}
	for _, pm := range models {
		if !pm.Enabled || strings.EqualFold(strings.TrimSpace(pm.Status), "disabled") || strings.TrimSpace(pm.DeletedAt) != "" {
			skipped++
			continue
		}
		member, ok := providerModelToMember(ctx, pm, crypto, lg)
		if !ok {
			skipped++
			continue
		}
		if err := router.RegisterMember(member); err != nil {
			skipped++
			continue
		}
		registered++
	}
	return registered, skipped, nil
}

type catalogModelConfig struct {
	ProviderType                  string `json:"provider_type"`
	APIBaseURL                    string `json:"api_base_url"`
	BaseURL                       string `json:"base_url"`
	APIKey                        string `json:"api_key"`
	APIKeyEnc                     string `json:"api_key_enc"`
	AuthKind                      string `json:"auth_kind"`
	RPM                           int    `json:"rpm"`
	InputPriceMicroUSDPer1K       int64  `json:"input_price_micro_usd_per_1k"`
	OutputPriceMicroUSDPer1K      int64  `json:"output_price_micro_usd_per_1k"`
	CachedInputPriceMicroUSDPer1K int64  `json:"cached_input_price_micro_usd_per_1k"`
	Cost                          struct {
		InputUSDPer1M      float64 `json:"input_usd_per_1m"`
		OutputUSDPer1M     float64 `json:"output_usd_per_1m"`
		CacheReadUSDPer1M  float64 `json:"cache_read_usd_per_1m"`
		CacheWriteUSDPer1M float64 `json:"cache_write_usd_per_1m"`
	} `json:"cost"`
}

func providerModelToMember(ctx context.Context, pm biz.ProviderModel, crypto *biz.CredentialCrypto, lg loggateway.Logger) (UpstreamMember, bool) {
	var cfg catalogModelConfig
	if raw := strings.TrimSpace(pm.ConfigJSON); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	baseURL := strings.TrimSpace(cfg.APIBaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(cfg.BaseURL)
	}
	modelName := strings.TrimSpace(pm.Model)
	if baseURL == "" || modelName == "" {
		return UpstreamMember{}, false
	}

	apiKey := strings.TrimSpace(cfg.APIKey)
	if strings.HasPrefix(apiKey, "enc:") {
		if crypto == nil {
			if lg != nil {
				lg.Warn("llmgateway catalog model skipped: credential codec unavailable for encrypted api_key",
					loggateway.Str("model_key", pm.Key),
					loggateway.Str("provider", pm.Provider))
			}
			return UpstreamMember{}, false
		}
		plain, decErr := crypto.DecryptSecret(ctx, strings.TrimPrefix(apiKey, "enc:"))
		if decErr != nil {
			if lg != nil {
				lg.Warn("llmgateway catalog model skipped: failed to decrypt api_key",
					loggateway.Str("model_key", pm.Key),
					loggateway.Str("provider", pm.Provider),
					loggateway.Err(decErr))
			}
			return UpstreamMember{}, false
		}
		apiKey = strings.TrimSpace(plain)
	}
	if apiKey == "" && strings.TrimSpace(cfg.APIKeyEnc) != "" {
		if crypto == nil {
			if lg != nil {
				lg.Warn("llmgateway catalog model skipped: credential codec unavailable for api_key_enc",
					loggateway.Str("model_key", pm.Key),
					loggateway.Str("provider", pm.Provider))
			}
			return UpstreamMember{}, false
		}
		plain, decErr := crypto.DecryptSecret(ctx, cfg.APIKeyEnc)
		if decErr != nil {
			if lg != nil {
				lg.Warn("llmgateway catalog model skipped: failed to decrypt api_key_enc",
					loggateway.Str("model_key", pm.Key),
					loggateway.Str("provider", pm.Provider),
					loggateway.Err(decErr))
			}
			return UpstreamMember{}, false
		}
		apiKey = strings.TrimSpace(plain)
	}

	memberID := strings.TrimSpace(pm.Key)
	if memberID == "" {
		if strings.TrimSpace(pm.Provider) != "" {
			memberID = strings.TrimSpace(pm.Provider) + "/" + modelName
		} else {
			memberID = modelName
		}
	}

	authKind := AuthAPIKey
	if biz.ProviderChannelForcesLocal(pm.ChannelClass) {
		authKind = AuthLocalModel
	} else {
		switch strings.ToLower(strings.TrimSpace(cfg.AuthKind)) {
		case string(AuthCodingPlan):
			authKind = AuthCodingPlan
		case string(AuthLocalModel):
			authKind = AuthLocalModel
		}
	}

	// 智谱 / Z.ai 编码专用地址只认编码套餐的 Key：按编码套餐登记，网关只给编码命令行用（D1）。
	if _, path, isZhipu := zhipuEndpoint(baseURL); isZhipu && isZhipuCodingPath(path) && authKind != AuthCodingPlan {
		authKind = AuthCodingPlan
		if lg != nil {
			lg.Warn("llmgateway catalog model points at a coding-plan endpoint; gateway restricts it to coding CLIs, platform agents should use a pay-as-you-go key",
				loggateway.Str("model_key", pm.Key),
				loggateway.Str("provider", pm.Provider))
		}
	}

	pricing := MemberPricing{
		InputMicroUSD:  cfg.InputPriceMicroUSDPer1K * 1000,
		OutputMicroUSD: cfg.OutputPriceMicroUSDPer1K * 1000,
		CacheReadMicro: cfg.CachedInputPriceMicroUSDPer1K * 1000,
	}
	if pricing.InputMicroUSD == 0 && cfg.Cost.InputUSDPer1M > 0 {
		pricing.InputMicroUSD = int64(math.Round(cfg.Cost.InputUSDPer1M * 1_000_000))
	}
	if pricing.OutputMicroUSD == 0 && cfg.Cost.OutputUSDPer1M > 0 {
		pricing.OutputMicroUSD = int64(math.Round(cfg.Cost.OutputUSDPer1M * 1_000_000))
	}
	if pricing.CacheReadMicro == 0 && cfg.Cost.CacheReadUSDPer1M > 0 {
		pricing.CacheReadMicro = int64(math.Round(cfg.Cost.CacheReadUSDPer1M * 1_000_000))
	}
	if cfg.Cost.CacheWriteUSDPer1M > 0 {
		pricing.CacheWriteMicro = int64(math.Round(cfg.Cost.CacheWriteUSDPer1M * 1_000_000))
	}

	return UpstreamMember{
		ID:           memberID,
		ProviderName: strings.TrimSpace(pm.Provider),
		Protocol:     inferCatalogProtocol(pm.Provider, cfg.ProviderType),
		BaseURL:      baseURL,
		APIKey:       apiKey,
		Model:        modelName,
		AuthKind:     authKind,
		Unredacted:   authKind == AuthLocalModel,
		RPM:          cfg.RPM,
		Pricing:      pricing,
	}, true
}

func inferCatalogProtocol(provider, providerType string) Protocol {
	combined := strings.ToLower(strings.TrimSpace(providerType) + " " + strings.TrimSpace(provider))
	switch {
	case strings.Contains(combined, "anthropic") || strings.Contains(combined, "claude"):
		return ProtoAnthropic
	case strings.Contains(combined, "gemini") || strings.Contains(combined, "google"):
		return ProtoGemini
	case strings.Contains(combined, "responses"):
		return ProtoOpenAIResponses
	default:
		return ProtoOpenAIChat
	}
}

// BootstrapGateway wires persistence, catalog model sync, and usage/savings sinks
// onto an active Gateway in a single startup call.
func BootstrapGateway(
	ctx context.Context,
	gw *Gateway,
	store PersistenceStore,
	reader biz.LlmProviderModelReader,
	crypto *biz.CredentialCrypto,
	recorder UsageEventRecorder,
	savings *fleet.SmallModelSavingsLedger,
	lg loggateway.Logger,
) error {
	if gw == nil {
		return nil
	}
	if store != nil {
		if err := gw.HydrateFromStore(ctx, store); err != nil {
			return err
		}
	}
	if recorder != nil || savings != nil {
		gw.SetUsageSink(NewUsageAndSavingsSink(recorder, savings, lg))
	}
	if reader != nil {
		if _, _, err := syncFromModelCatalog(ctx, gw.Router(), reader, crypto, lg); err != nil && lg != nil {
			lg.Warn("llmgateway initial model catalog sync failed", loggateway.Err(err))
		}
	}
	return nil
}
