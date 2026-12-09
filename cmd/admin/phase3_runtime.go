package main

import (
	"context"
	"time"

	"aranea-agents/internal/agent"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/fleet"
	"aranea-agents/internal/data"
	knowledgesync "aranea-agents/internal/knowledge/sourcesync"
	"aranea-agents/internal/llmgateway"
	"aranea-agents/internal/mcphub"
	"aranea-agents/internal/server"
	"aranea-agents/internal/service"
	"aranea-agents/internal/tools"
	"aranea-agents/pkg/loggateway"
)

const (
	phase3FleetHibernateInterval     = 5 * time.Minute
	phase3EvolutionRollbackInterval  = 15 * time.Minute
	phase3PeriodicSweepTimeout       = 30 * time.Second
	phase3BootstrapTimeout           = 15 * time.Second
	phase3BootstrapMaxAttempts       = 3
)

var phase3BootstrapBackoffs = []time.Duration{
	500 * time.Millisecond,
	1500 * time.Millisecond,
}

// phase3Runtime bootstraps durable Phase 3 integrations (PostgreSQL-backed
// llmgateway persistence + catalog/usage/savings bridge, live platform MCP Hub
// bridge, optional Redis /healthz probe) and runs periodic idle hibernation and
// agent evolution quality-decline auto-rollback sweeps.
type phase3Runtime struct {
	data          *data.Data
	rdb           *data.RedisClient
	modelRepo     biz.LlmProviderModelRepo
	mcpReader     biz.MCPServerReader
	credCrypto    *biz.CredentialCrypto
	usageUC       *biz.UsageUsecase
	fleetUC         *fleet.Usecase
	agentSvc        *service.AgentService
	knowledgeSvc    *service.KnowledgeService
	sourceSyncAdmin *knowledgesync.AdminService
	lg                loggateway.Logger
	hibInterval       time.Duration
	evoInterval       time.Duration
	bootstrapBackoffs []time.Duration
}

func providePhase3Runtime(
	d *data.Data,
	rdb *data.RedisClient,
	modelRepo biz.LlmProviderModelRepo,
	mcpReader biz.MCPServerReader,
	credCrypto *biz.CredentialCrypto,
	usageUC *biz.UsageUsecase,
	fleetUC *fleet.Usecase,
	agentSvc *service.AgentService,
	knowledgeSvc *service.KnowledgeService,
	sourceSyncAdmin *knowledgesync.AdminService,
	lg loggateway.Logger,
) *phase3Runtime {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	if knowledgeSvc != nil && sourceSyncAdmin != nil {
		knowledgeSvc.SetSourceSyncAdmin(sourceSyncAdmin)
	}
	return &phase3Runtime{
		data:            d,
		rdb:             rdb,
		modelRepo:       modelRepo,
		mcpReader:       mcpReader,
		credCrypto:      credCrypto,
		usageUC:         usageUC,
		fleetUC:         fleetUC,
		agentSvc:        agentSvc,
		knowledgeSvc:    knowledgeSvc,
		sourceSyncAdmin: sourceSyncAdmin,
		lg:              lg.With(loggateway.Domain("phase3_runtime")),
		hibInterval:     phase3FleetHibernateInterval,
		evoInterval:     phase3EvolutionRollbackInterval,
	}
}

// Start runs one-time post-readiness bootstrapping and then blocks on periodic
// maintenance ticks until ctx is cancelled.
func (r *phase3Runtime) Start(ctx context.Context) {
	if r == nil {
		return
	}
	r.registerHealthProbes()
	r.bootstrapBridges(ctx)
	r.runLoop(ctx)
}

func (r *phase3Runtime) registerHealthProbes() {
	if r.rdb == nil || !r.rdb.IsEnabled() {
		return
	}
	server.RegisterHealthCheck("redis", false, func(ctx context.Context) error {
		return r.rdb.Ping(ctx).Err()
	})
}

func (r *phase3Runtime) bootstrapBridges(ctx context.Context) {
	if gw := server.ActiveLLMGateway(); gw != nil {
		var store llmgateway.PersistenceStore
		if r.data != nil {
			store = data.NewLLMGatewayStore(r.data, r.credCrypto)
		}
		var savings *fleet.SmallModelSavingsLedger
		if ext := server.ActiveExtensionsEndpoints(); ext != nil {
			savings = ext.SavingsLedger()
		}
		backoffs := r.bootstrapBackoffs
		if len(backoffs) == 0 {
			backoffs = phase3BootstrapBackoffs
		}
		var lastErr error
		for attempt := 0; attempt < phase3BootstrapMaxAttempts; attempt++ {
			if attempt > 0 {
				delay := backoffs[len(backoffs)-1]
				if attempt-1 < len(backoffs) {
					delay = backoffs[attempt-1]
				}
				timer := time.NewTimer(delay)
				select {
				case <-ctx.Done():
					timer.Stop()
					lastErr = ctx.Err()
					break
				case <-timer.C:
				}
				if ctx.Err() != nil {
					break
				}
			}
			bootCtx, cancel := context.WithTimeout(ctx, phase3BootstrapTimeout)
			err := llmgateway.BootstrapGateway(
				bootCtx,
				gw,
				store,
				r.modelRepo,
				r.credCrypto,
				r.usageUC,
				savings,
				r.lg,
			)
			cancel()
			if err == nil {
				lastErr = nil
				r.lg.Info("llmgateway persistence and catalog/usage bridge initialized",
					loggateway.StepID("phase3.llmgateway_bootstrap"),
					loggateway.Int("attempt", attempt+1))
				break
			}
			lastErr = err
			r.lg.Warn("llmgateway bootstrap attempt failed",
				loggateway.StepID("phase3.llmgateway_bootstrap"),
				loggateway.Int("attempt", attempt+1),
				loggateway.Err(err))
		}
		if lastErr != nil {
			r.lg.Warn("llmgateway bootstrap degraded after retries",
				loggateway.StepID("phase3.llmgateway_bootstrap"),
				loggateway.Err(lastErr))
		}
		// 编码套餐额度：后台定时读智谱官方额度接口，写给 pace / smart 选路与额度冷却。
		gw.StartQuotaRefresher(ctx, 5*time.Minute)
	}

	if hub := server.ActiveMCPHub(); hub != nil && r.mcpReader != nil {
		bridge := mcphub.NewMCPPoolBridge(
			r.mcpReader,
			tools.GetGlobalMCPToolSetPool(),
			r.credCrypto,
			r.lg,
		)
		bridge.SetTokenResolver(agent.ResolveMCPAuthToken)
		hub.AddToolSource(bridge)
		service.SetMCPHubCacheInvalidator(hub.InvalidateCaches)
		r.lg.Info("mcphub platform MCP server pool bridge wired",
			loggateway.StepID("phase3.mcphub_bridge"))
	}
}

func (r *phase3Runtime) runLoop(ctx context.Context) {
	hibInterval := r.hibInterval
	if hibInterval <= 0 {
		hibInterval = phase3FleetHibernateInterval
	}
	evoInterval := r.evoInterval
	if evoInterval <= 0 {
		evoInterval = phase3EvolutionRollbackInterval
	}
	hibTicker := time.NewTicker(hibInterval)
	evoTicker := time.NewTicker(evoInterval)
	defer hibTicker.Stop()
	defer evoTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-hibTicker.C:
			r.sweepFleetHibernation(ctx)
		case <-evoTicker.C:
			r.sweepEvolutionAutoRollback(ctx)
		}
	}
}

func (r *phase3Runtime) sweepFleetHibernation(ctx context.Context) {
	if r.fleetUC == nil {
		return
	}
	sweepCtx, cancel := context.WithTimeout(ctx, phase3PeriodicSweepTimeout)
	defer cancel()
	hibernated, err := r.fleetUC.SweepIdleTerminals(sweepCtx)
	if err != nil {
		r.lg.Warn("fleet idle hibernation sweep failed",
			loggateway.StepID("phase3.fleet_hibernate"),
			loggateway.Err(err))
		return
	}
	if len(hibernated) > 0 {
		r.lg.Info("fleet idle terminals hibernated",
			loggateway.StepID("phase3.fleet_hibernate"),
			loggateway.Int("count", len(hibernated)))
	}
}

func (r *phase3Runtime) sweepEvolutionAutoRollback(ctx context.Context) {
	if r.agentSvc == nil {
		return
	}
	sweepCtx, cancel := context.WithTimeout(ctx, phase3PeriodicSweepTimeout)
	defer cancel()
	results, err := r.agentSvc.CheckAndAutoRollbackDeclinedSuggestions(sweepCtx)
	if err != nil {
		r.lg.Warn("agent evolution auto-rollback sweep failed",
			loggateway.StepID("phase3.evolution_rollback"),
			loggateway.Err(err))
		return
	}
	rolledBackCount := 0
	for _, item := range results {
		if item.RolledBack {
			rolledBackCount++
		}
	}
	if rolledBackCount > 0 {
		r.lg.Warn("agent evolution suggestions auto-rolled back on quality decline",
			loggateway.StepID("phase3.evolution_rollback"),
			loggateway.Int("count", rolledBackCount))
	}
}
