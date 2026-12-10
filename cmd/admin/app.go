package main

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"

	chatagent "aranea-agents/internal/agent"
	"aranea-agents/internal/biz"
	artifactbiz "aranea-agents/internal/biz/artifact"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/internal/conf"
	"aranea-agents/internal/data"
	"aranea-agents/internal/decide"
	"aranea-agents/internal/event"
	"aranea-agents/internal/event/contract"
	"aranea-agents/internal/knowledge"
	"aranea-agents/internal/plugin/trpc"
	"aranea-agents/internal/provider"
	"aranea-agents/internal/runtime/lifecycle"
	"aranea-agents/internal/sandbox"
	"aranea-agents/internal/server"
	"aranea-agents/internal/service"
	loggateway "aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/logpipeline"
	"aranea-agents/pkg/safego"

	"aranea-agents/internal/cronrunner/jobs"
	"aranea-agents/internal/telemetry"
	"aranea-agents/pkg/auth"

	"github.com/go-kratos/kratos/v2"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/go-kratos/kratos/v2/transport"
	"github.com/go-kratos/kratos/v2/transport/grpc"
	"github.com/go-kratos/kratos/v2/transport/http"
)

const (
	commandDispatcherShutdownTimeout = 15 * time.Second
	postReadinessShutdownTimeout     = 15 * time.Second
)

// disabledKratosSignal is a non-OS os.Signal sentinel passed to kratos.Signal(...)
// so Kratos never calls signal.Notify(c) with an empty slice (which in Go subscribes
// to EVERY OS signal, including SIGCHLD and Go's runtime SIGURG, causing immediate
// spurious shutdown on Linux).
type disabledKratosSignal struct{}

func (disabledKratosSignal) String() string { return "disabled-kratos-signal" }
func (disabledKratosSignal) Signal()        {}

// unifiedMemoryRuntimeHooks bridges composition-root dependencies built inside
// newApp (KnowledgeService extractor registry, ArtifactUsecase, CrossModalRecall)
// onto wireOut workers (AutoMemoryWorker) without altering Wire signatures.
var unifiedMemoryHooks struct {
	mu              sync.RWMutex
	captioner       biz.MediaCaptioner
	captionCache    biz.MediaCaptionCache
	crossModalUC    *biz.CrossModalRecallUsecase
	artifacts       *artifactbiz.Usecase
	pendingDecider  *biz.MemoryFactPendingDecider
	fleetSvc        *service.FleetService
	sceneStore      biz.MemorySceneStore
	sceneFactLister biz.MemoryPreferenceLister
	entityBridge    biz.EntityFactBridgeStore
	gateRecaller    biz.MemoryL3Recaller
	evidence        *biz.EvidenceUsecase
}

func applyUnifiedMemoryWorkerHooks(w *jobs.AutoMemoryWorker, sleepW *jobs.MemorySleepTimeWorker, lg loggateway.Logger) {
	unifiedMemoryHooks.mu.RLock()
	capper := unifiedMemoryHooks.captioner
	cache := unifiedMemoryHooks.captionCache
	cmUC := unifiedMemoryHooks.crossModalUC
	arts := unifiedMemoryHooks.artifacts
	sceneStore := unifiedMemoryHooks.sceneStore
	sceneLister := unifiedMemoryHooks.sceneFactLister
	entityBridge := unifiedMemoryHooks.entityBridge
	gateRecaller := unifiedMemoryHooks.gateRecaller
	evidenceUC := unifiedMemoryHooks.evidence
	unifiedMemoryHooks.mu.RUnlock()

	if sleepW != nil && sceneStore != nil && sceneLister != nil {
		sleepW.SetSceneStore(sceneStore, sceneLister)
		if lg != nil {
			lg.Info("unified memory: MemorySleepTimeWorker MemScene curator wired",
				loggateway.StepID("startup.memory_scenes"))
		}
	}
	if w == nil {
		return
	}
	if entityBridge != nil {
		w.SetEntityFactBridge(entityBridge)
	}
	if sceneLister != nil {
		w.SetPredictionGateFactLister(sceneLister)
	}
	if gateRecaller != nil {
		w.SetPredictionGateRecaller(gateRecaller)
	}
	if evidenceUC != nil {
		w.SetEvidenceIndexer(evidenceUC)
	}

	if capper != nil || cache != nil {
		w.SetMultimodalBridge(biz.NewMultimodalMemoryBridge(capper, cache))
		if lg != nil {
			lg.Info("unified memory: AutoMemoryWorker multimodal bridge wired",
				loggateway.StepID("startup.memory_multimodal"),
				loggateway.Bool("captioner_enabled", capper != nil),
				loggateway.Bool("cache_enabled", cache != nil))
		}
	}
	if cmUC != nil && arts != nil {
		w.SetCrossModalIndexer(cmUC, arts.Load)
		if lg != nil {
			lg.Info("unified memory: AutoMemoryWorker cross-modal visual indexer wired",
				loggateway.StepID("startup.memory_crossmodal"))
		}
	}
}

func newApp(
	logger log.Logger,
	lg loggateway.Logger,
	pipeline logpipeline.Pipeline,
	loggingSinks []*conf.LoggingSink,
	gs *grpc.Server,
	hs *http.Server,
	wsSrv *server.WSServer,
	sideConsumers *biz.EventBusSideConsumers,
	eventInfra *event.Infra,
	memoryDataMigration *jobs.MemoryDataMigrationWorker,
	agentUC *biz.AgentUsecase,
	teamUC *biz.TeamUsecase,
	organizationUC *biz.OrganizationUsecase,
	d *data.Data,
	tvStore *data.TokenVersionStore,
	permResolver *data.RolePermissionResolver,
	adminUC *biz.AdminUsecase,
	guard *service.SessionStatusGuard,
	orchCache *biz.OrchestrationCache,
	sessions *biz.SessionUsecase,
	mcpServerUC *biz.MCPServerUsecase,
	chatSvc *service.ChatService,
	spiritUC *biz.SpiritTeamUsecase,
	teamStarter *service.TeamStarter,
	lifecycleMgr *lifecycle.LifecycleManager,
	wsV2Sub *server.WSV2Subscriber,
	graphBuildDeps *chatagent.TRPCBuilderDeps,
	knowledgeSvc *service.KnowledgeService,
	vaultSyncSup *knowledge.VaultSyncSupervisor,
	embedder *knowledge.MultiProviderEmbedder,
	gateCards *service.ChannelGateCards,
	agentBridgeSvc *service.AgentBridgeService,
	sandboxMgr *sandbox.Manager,
	decisionLC decision.Lifecycle,
	decisions decision.Collector,
	teamSvc *service.TeamService,
	pluginRT *plugintrpc.Runtime,
) *kratos.App {
	// startupBegin approximates the start of the P1 migration window: NewData
	// (which launches the P1 goroutine) runs immediately before newApp inside
	// wireApp, so this timestamp is close enough for a coarse duration.
	startupBegin := time.Now()

	// Register pkg/auth flow-log hooks (gRPC unauthenticated requests) backed
	// by the monitor bus. pkg/ libraries cannot import internal/event, so the
	// hook implementation lives in internal/server and is wired here.
	if eventInfra != nil {
		server.RegisterAuthFlowHooks(eventInfra.MonitorEventBus, lg)
	}

	// P1-3 会话吊销接线（P0 详设 01 §5）：tv 校验器注入 pkg/auth（HTTP/gRPC
	// 中间件逐请求比对 claims.tv）；吊销执行器注入 AdminUsecase（踢会话/改密/
	// 离职/角色密级变更共用入口）。
	if tvStore != nil {
		auth.SetTokenVersionChecker(tvStore)
		if adminUC != nil {
			adminUC.SetSessionRevoker(tvStore)
		}
		// P1-4：WS 长连接主动关闭——订阅 auth:tv_bump（Bump 发布）即时踢连接；
		// WSServer.Start 内还会拉起周期兜底扫描（checker 不可用时自动降级）。
		if wsSrv != nil {
			wsSrv.SetTokenBumpSubscriber(tvStore)
		}
	}

	// P1 权限底座·DB 版角色→权限解析器接线（P0 详设 01 §3；P1 任务分解 §4 收口）。
	// 首刷失败仅降级不阻断启动：空缓存 = 纯内置兜底（fail-usable 而非 fail-open，
	// DB 收窄的授权不会因此放大）；DB 就绪后由周期刷新接管（循环在下方
	// consumerCtx 上拉起）。注入进程级解析器后,Permission 中间件/菜单下发/
	// HasPermission 全链路即走 DB。
	if permResolver != nil {
		initialPermRefresh(permResolver, lg, initialPermRefreshTimeout)
		auth.SetPermissionResolver(permResolver)
	}

	// MCP OAuth2 refresh_token 轮换回写钩子：进程级全局钩子，注册属于组合根
	// 职责（勿放回 service 构造函数，避免重复构造相互覆写）。
	if mcpServerUC != nil {
		service.RegisterMCPRefreshTokenPersister(mcpServerUC, lg)
	}

	// EP-OBS-03: WSServer implements transport.Server (Start/Stop); register it so
	// kratos.App orchestrates its lifecycle and Stop triggers broadcastShutdown.
	srv := []transport.Server{gs, hs}
	if wsSrv != nil {
		srv = append(srv, wsSrv)
	}

	consumerCtx, consumerCancel := context.WithCancel(context.Background())
	postReadinessCtx, postReadinessCancel := context.WithCancel(consumerCtx)
	postReadinessDone := make(chan struct{})
	commandCtx, commandCancel := context.WithCancel(context.Background())
	var commandDispatcher *service.CommandDispatcher
	if d != nil && chatSvc != nil {
		commands := biz.NewCommandService(data.NewCommandReceiptRepoFromData(d))
		service.NewControlPlaneCommandService(commands, chatSvc)
		commandDispatcher = service.NewCommandDispatcher(commands, lg)
	}

	// DB 版权限解析器周期刷新（60s：RBAC 三小表变更低频；F 期角色管理台落地后
	// 可在变更路径上直接 Refresh 获得即时生效）。失败保旧缓存,不致命。
	if permResolver != nil {
		safego.Go(consumerCtx, "auth.perm_resolver_refresh", func() {
			permResolver.RunRefreshLoop(consumerCtx, 60*time.Second)
		})
	}

	// Unified Memory Phase 2/4: initialize production MultimodalMediaCaptioner
	// (ArtifactUsecase + KnowledgeService VisionExtractor) and optional
	// SigLIP2/VL CrossModalRecallUsecase synchronously in newApp so main.go can
	// bind them onto AutoMemoryWorker before startBackgroundWorkers starts.
	if d != nil {
		artsUC := artifactbiz.NewUsecase(data.NewArtifactRepo(d), lg)
		var capper biz.MediaCaptioner
		if knowledgeSvc != nil && knowledgeSvc.ExtractorRegistry() != nil {
			artCapper := service.NewArtifactMediaCaptioner(artsUC, knowledgeSvc.ExtractorRegistry())
			if artCapper != nil {
				if asr := knowledge.NewHTTPAudioTranscriberFromEnv(); asr != nil {
					artCapper.SetAudioTranscriber(asr)
				}
				capper = artCapper
			}
		}
		var cmUC *biz.CrossModalRecallUsecase
		var imageArtifactLoader func(ctx context.Context, artifactID string, version int) (string, []byte, error)
		if artsUC != nil {
			imageArtifactLoader = func(ctx context.Context, artifactID string, version int) (string, []byte, error) {
				meta, raw, err := artsUC.Load(ctx, artifactID, version)
				if err != nil {
					return "", nil, err
				}
				return meta.MimeType, raw, nil
			}
		}
		if cmEmbed := knowledge.NewHTTPCrossModalEmbedderFromEnv(); cmEmbed != nil {
			cmStore := data.NewCrossModalVectorStore(d, cmEmbed.CrossModalModelID(), lg)
			cmUC = biz.NewCrossModalRecallUsecase(cmEmbed, cmStore)
			// V2 Wave C / E1.3: only enable PG binary-quantized MaxSim when an
			// explicit late-interaction patch model is configured (avoiding
			// unaligned SigLIP2 pre-head patch noise on default deployments).
			if strings.TrimSpace(os.Getenv("ARANEA_CROSSMODAL_PATCH_MODEL")) != "" {
				cmUC.WithVisualPatchStore(cmEmbed, data.NewVisualPatchMaxSimRepo(d))
			}
			if cmReranker := knowledge.NewHTTPCrossModalRerankerFromEnv(); cmReranker != nil {
				if imageArtifactLoader != nil {
					cmReranker.WithArtifactLoader(imageArtifactLoader)
				}
				cmUC.WithVisualReranker(cmReranker)
			}
			if graphBuildDeps != nil {
				graphBuildDeps.SetCrossModalRecall(cmUC)
			}
		}
		if graphBuildDeps != nil && imageArtifactLoader != nil {
			graphBuildDeps.SetMultimodalArtifactLoader(imageArtifactLoader)
		}
		// Verbatim evidence layer (2026-12-07): one usecase shared by the memory
		// worker (writes) and the per-turn builders (reads).
		var evidenceEmbedder biz.EvidenceEmbedder
		if embedder != nil {
			evidenceEmbedder = service.NewMemoryEmbeddingAdapter(embedder)
		}
		evidenceUC := biz.NewEvidenceUsecase(data.NewMemoryEvidenceStore(d), evidenceEmbedder, lg)
		// V2 Wave A2: wire HippoRAG 2 L4GraphTraverser, memory_entity_facts bridge,
		// and EverMemOS MemScene pointer-index store into TRPCBuilderDeps.
		if graphBuildDeps != nil {
			graphBuildDeps.SetMemoryV2Stores(
				data.NewL4GraphTraverser(d),
				data.NewEntityFactBridgeRepo(d),
				data.NewMemorySceneRepo(d),
			)
			graphBuildDeps.SetMemoryEvidence(evidenceUC)
			graphBuildDeps.SetMultimodalExactMatcher(data.NewMultimodalExactMatcher(d))
			// Propagate composition-root runtime extensions (Memory V2, cross-modal,
			// spill, circuit breaker) to chat/team/graph/openai-compat builders that
			// assemble per-turn TRPCBuilderDeps structs.
			chatagent.SetProcessRuntimeDepsDefaults(graphBuildDeps)
		}
		unifiedMemoryHooks.mu.Lock()
		unifiedMemoryHooks.captioner = capper
		unifiedMemoryHooks.captionCache = data.NewMediaCaptionCacheRepo(d)
		unifiedMemoryHooks.crossModalUC = cmUC
		unifiedMemoryHooks.artifacts = artsUC
		service.BindOfficeMailArtifacts(artsUC)
		unifiedMemoryHooks.sceneStore = data.NewMemorySceneRepo(d)
		unifiedMemoryHooks.sceneFactLister = data.NewMemoryPreferenceLister(d)
		unifiedMemoryHooks.entityBridge = data.NewEntityFactBridgeRepo(d)
		if graphBuildDeps != nil {
			unifiedMemoryHooks.gateRecaller = graphBuildDeps.MemoryL3Recall
		}
		unifiedMemoryHooks.evidence = evidenceUC
		unifiedMemoryHooks.mu.Unlock()
	}

	app := kratos.New(
		kratos.ID(id),
		kratos.Name(Name),
		kratos.Version(Version),
		kratos.Metadata(map[string]string{}),
		kratos.Logger(logger),
		kratos.Server(srv...),
		// Signal handling is owned exclusively by installSignalHandler so Kratos's
		// default signal.Notify never races our ordered shutdown sequence.
		// Pass a non-OS sentinel instead of zero args: signal.Notify(c) with no
		// signals subscribes to all OS signals (SIGCHLD/SIGURG -> instant stop).
		kratos.Signal(disabledKratosSignal{}),
		kratos.BeforeStart(func(ctx context.Context) error {
			// Register extra LLM providers (huggingface, bedrock) with the
			// trpc-agent-go provider registry. Was previously in init();
			// moved here for explicit lifecycle control.
			provider.RegisterExtraProviders()

			// Inject service-layer timeout handler into biz layer (breaks circular dep).
			// SetTimeoutHandler is a justified exception like L4GraphUsecase.SetCascade:
			// SpiritTeamUsecase → TimeoutHandler → TeamStarter → SpiritTeamController → SpiritTeamUsecase
			if spiritUC != nil && teamStarter != nil {
				spiritUC.SetTimeoutHandler(teamStarter)
				// Inject completion notifier for the background polling mechanism.
				// When the poller detects all teams done, it notifies the service
				// layer to publish the spirit_teams_all_completed event.
				spiritUC.SetAllTeamsCompletedNotifier(teamStarter)
			}

			// Inject TeamCompletionChecker into graph builder deps to prevent LLM polling.
			// This breaks the circular dependency: SpiritTeamUsecase → GraphBuildDeps → SpiritTeamUsecase
			if spiritUC != nil && graphBuildDeps != nil {
				graphBuildDeps.SetTeamCompletionChecker(biz.NewTeamCompletionCheckerAdapter(spiritUC))
				chatagent.SetProcessRuntimeDepsDefaults(graphBuildDeps)
			}

			// Inject vault sync controller into knowledge service (P1-3 production wiring).
			if chatSvc != nil && agentBridgeSvc != nil {
				chatSvc.BindAgentBridge(agentBridgeSvc)
			}
			// M80 1.5: AgentBridge 审批链双写 decision_records（hitl_approval）。
			if agentBridgeSvc != nil && decisions != nil {
				agentBridgeSvc.SetDecisionCollector(decisions)
			}
			if agentBridgeSvc != nil && d != nil {
				agentBridgeSvc.SetApprovalRepo(data.NewAgentBridgeApprovalRepoFromData(d))
			}
			// Unified Memory Phase 2 + V2 Wave A2: wire CodingMemoryUsecase,
			// FleetCodingMemoryHook, and PendingDecider index syncer independently
			// of whether agentBridgeSvc is present so Fleet / PendingDecider never
			// lose wiring in deployments without AgentBridge.
			if d != nil {
				var l3Recall biz.MemoryL3Recaller
				if graphBuildDeps != nil {
					l3Recall = graphBuildDeps.MemoryL3Recall
				}
				var codingVec *biz.MemoryUsecase
				if embedder != nil {
					codingVec = biz.NewMemoryUsecase(data.NewMemoryRepo(d), service.NewMemoryEmbeddingAdapter(embedder))
				}
				codingPipelineDeps := biz.FactWritePipelineDeps{
					Searcher:  data.NewMemoryConflictNeighborSearcher(d),
					Reader:    data.NewL3FactReaderForUser(d),
					Writer:    data.NewL3FactWriterAdapter(d, d.VectorStore()),
					Access:    data.NewL3FactAccessCounter(d),
					ActionLog: data.NewMemoryActionLogWriter(d),
					LG:        lg,
				}
				if codingVec != nil {
					codingPipelineDeps.Embedder = codingVec
				}
				codingPipeline := biz.NewFactWritePipeline(codingPipelineDeps)
				codingIndexSync := data.NewMemoryFactIndexSync(codingVec, d, lg)
				codingMemUC := biz.NewCodingMemoryUsecase(
					codingPipeline,
					l3Recall,
					codingIndexSync,
					lg,
				)
				codingMemUC.SetGitInspector(service.NewLocalGitRepoInspector())
				codingMemUC.SetOutcomeStore(data.NewCodingMemoryOutcomeStore(d))
				// JEV shadow (plan C1/A7): record the applicability gate's verdicts and
				// task outcomes for coding memories; observation only.
				if decisions != nil && strings.EqualFold(strings.TrimSpace(os.Getenv("ARANEA_MEM_SHADOW")), "on") {
					if obs := decide.NewCodingShadowObserver(decide.SharedRecorder(decisions, lg)); obs != nil {
						codingMemUC.SetRecallObserver(obs)
					}
				}
				if agentBridgeSvc != nil {
					agentBridgeSvc.SetCodingMemory(codingMemUC)
				}
				unifiedMemoryHooks.mu.RLock()
				pDec := unifiedMemoryHooks.pendingDecider
				fSvc := unifiedMemoryHooks.fleetSvc
				unifiedMemoryHooks.mu.RUnlock()
				if pDec != nil && codingIndexSync != nil {
					pDec.SetIndexSyncer(codingIndexSync)
				}
				if fSvc != nil {
					fSvc.SetCodingMemoryHook(service.NewFleetCodingMemoryHook(codingMemUC, lg))
				}
			}
			if agentBridgeSvc != nil {
				if err := agentBridgeSvc.BeginRecovery(); err != nil {
					return err
				}
			}
			// P1-④（2026-08-30）：team run 恢复（hitl_approval 留痕）与
			// output_policy 输出拦截（system_guard 留痕）的证据通道接线。
			if teamSvc != nil {
				var monBus contract.MonitorBus
				if eventInfra != nil {
					monBus = eventInfra.MonitorEventBus
				}
				teamSvc.SetDecisionEvidence(decisions, monBus)
				if guard != nil {
					if resumer, ok := guard.StartupResumeMarker().(interface {
						OnTeamRunGraphResumed(ctx context.Context, execID string)
					}); ok {
						teamSvc.SetTeamGraphResumer(resumer)
					}
				}
				if d != nil {
					teamSvc.SetTeamGraphSessionReader(data.NewTeamGraphSessionRepo(d))
				}
				if graphBuildDeps != nil && graphBuildDeps.Sys != nil {
					teamSvc.SetWorkspaceRootResolver(biz.NewSystemSettingRootAdapter(graphBuildDeps.Sys))
				}
			}
			if pluginRT != nil && decisions != nil {
				pluginRT.SetDecisionCollector(decisions)
			}

			if knowledgeSvc != nil && vaultSyncSup != nil {
				knowledgeSvc.SetVaultSyncController(vaultSyncSup)
			}
			// Wave 2：写回重放双点接线 + 跨进程重建/重嵌入租约。
			if knowledgeSvc != nil {
				knowledgeSvc.BindDerivedIndexHooks()
				if d != nil {
					knowledgeSvc.SetJobLocker(service.NewPGKnowledgeJobLocker(d.Postgres(), lg))
				}
			}

			// Start readiness-dependent initialization in background.
			// The HTTP server now starts immediately so /healthz can report
			// "starting" (503) while P1 migrations run. A readiness middleware
			// blocks all non-infrastructure routes until ready.
			runPostReadiness := func() {
				// B10：team × graph 存量物化迁移（幂等，单队失败 warn 继续，
				// 不阻塞启动）。依赖 TeamCompiler 无法放入 data 层 L3 迁移
				// 注册表，故在 readiness 门控后以后台任务执行。
				if teamUC != nil {
					safego.Go(postReadinessCtx, "startup.team_graph_migration", func() {
						teamUC.MigrateLegacyEmbeddedGraphs(postReadinessCtx)
					})
				}
				// SP1-D：readiness 后全量构建知识链接内存图（派生索引，
				// 失败仅降级——反链查询 DB 兜底，不阻塞启动）。
				if knowledgeSvc != nil {
					safego.Go(postReadinessCtx, "startup.knowledge_link_index", func() {
						_ = knowledgeSvc.LoadKnowledgeLinkIndex(postReadinessCtx)
					})
				}
				// 76：编程桥接活跃任务恢复——服务重启后残留的 dispatched/running
				// 任务全部标记 failed（reason=service_restart），幂等。
				if agentBridgeSvc != nil {
					safego.Go(postReadinessCtx, "startup.agentbridge_recover", func() {
						if err := agentBridgeSvc.RecoverActiveTasks(postReadinessCtx); err != nil {
							lg.Warn("agentbridge active-task recovery failed", loggateway.StepID("startup.agentbridge_recover"), loggateway.Err(err))
						}
					})
				}
				startReadinessDependentServices(postReadinessCtx, guard, orchCache, sideConsumers, sessions, eventInfra, pipeline, loggingSinks, spiritUC, vaultSyncSup, graphBuildDeps, chatSvc, embedder, gateCards, lg)
				if commandDispatcher != nil {
					commandDispatcher.Start(commandCtx)
				}
				emitStartupFlows(postReadinessCtx, eventInfra, lg, startupBegin)
			}
			if d != nil {
				if gate := d.Readiness(); gate != nil {
					safego.Go(postReadinessCtx, "startup.post_readiness", func() {
						defer close(postReadinessDone)
						if err := gate.Wait(postReadinessCtx); err != nil {
							if postReadinessCtx.Err() != nil {
								return
							}
							lg.Warn("post-readiness: data readiness wait failed", loggateway.StepID("startup.gate"), loggateway.Err(err))
							emitStartupMigrationFailure(postReadinessCtx, eventInfra, lg, gate.FailedReason())
							return
						}
						if postReadinessCtx.Err() != nil {
							return
						}
						lg.Info("post-readiness: data ready, starting dependent services", loggateway.StepID("startup.gate"))
						runPostReadiness()
					})
				} else {
					// No readiness gate (unlikely), start immediately.
					runPostReadiness()
					close(postReadinessDone)
				}
			} else {
				// No data layer (unlikely), start immediately.
				runPostReadiness()
				close(postReadinessDone)
			}
			return nil
		}),
		kratos.AfterStart(func(startCtx context.Context) error {
			if memoryDataMigration != nil {
				memoryDataMigration.Start(startCtx)
				lg.Info("memory data migration worker started", loggateway.StepID("startup.memory_migration"))
			}
			// M82: start the sandbox pool replenisher + GC + startup reconcile.
			// consumerCtx is long-lived (cancelled in AfterStop) and the manager
			// has no DB dependency, so it starts right after server boot.
			// No-op (with a warn log) when disabled or the engine is degraded.
			if sandboxMgr != nil {
				sandboxMgr.Start(consumerCtx)
			}
			// M80: start the decision outbox worker (flush + retry-queue replay).
			// Emits only happen on user turns (readiness-gated), so starting here
			// races nothing; the startup replay self-heals on the 30s ticker when
			// the DB is not ready yet. Logs "decision collector started".
			if decisionLC != nil {
				decisionLC.Start(consumerCtx)
			}

			return nil
		}),
		kratos.AfterStop(func(ctx context.Context) error {
			shutdownFlow := newSystemFlowEmitter(ctx, eventInfra, lg)
			shutdownStartupAndCommandDispatcher(postReadinessDone, commandDispatcher, postReadinessCancel, commandCancel, lg, postReadinessShutdownTimeout, commandDispatcherShutdownTimeout)
			// M82: stop pool/gc loops. Live sandboxes are intentionally NOT
			// destroyed here — the next boot's reconcile pass reaps them.
			if sandboxMgr != nil {
				sandboxMgr.Close()
			}
			// M80: stop the decision worker — Stop drains the buffered batch with
			// a final flush before the data layer closes.
			if decisionLC != nil {
				decisionLC.Stop()
			}
			if err := guard.OnShutdown(ctx); err != nil {
				lg.Warn("session status guard shutdown failed", loggateway.StepID("shutdown.guard"), loggateway.Err(err))
			}
			if chatSvc != nil {
				if err := chatSvc.Close(); err != nil {
					lg.Warn("chat service close failed", loggateway.StepID("shutdown.chat"), loggateway.Err(err))
				}
			}
			// Stop the v2 WS subscriber goroutine before the process exits.
			if wsV2Sub != nil {
				if err := wsV2Sub.Close(); err != nil {
					lg.Warn("ws v2 subscriber close failed", loggateway.StepID("shutdown.ws_v2_sub"), loggateway.Err(err))
				}
			}
			// Stop the background team completion poller and cancel all timeout timers.
			if spiritUC != nil {
				spiritUC.Stop()
			}
			// P1-3：停止全部 vault 同步循环。
			if vaultSyncSup != nil {
				vaultSyncSup.Stop()
			}
			// Close process-level resources (build cache, etc.) in LIFO order
			// after the chat service has stopped accepting requests (A3).
			if lifecycleMgr != nil {
				lifecycleMgr.Close()
			}
			// Emit before consumerCancel/pipeline.Close so the event still reaches
			// the flow log persist consumer and the log pipeline.
			if shutdownFlow != nil {
				shutdownFlow.LogDone("system.startup.shutdown", "服务关闭完成")
			}
			consumerCancel()
			if pipeline != nil {
				pipeline.Close()
				if gw, ok := lg.(*loggateway.Gateway); ok {
					gw.SetPipeline(nil)
				}
			}
			return nil
		}),
	)
	return app
}

func shutdownStartupAndCommandDispatcher(postReadinessDone <-chan struct{}, dispatcher *service.CommandDispatcher, postReadinessCancel, commandCancel context.CancelFunc, lg loggateway.Logger, startupTimeout, dispatcherTimeout time.Duration) bool {
	postReadinessCancel()
	commandCancel()
	clean := true
	startupWaitCtx, startupWaitCancel := context.WithTimeout(context.Background(), startupTimeout)
	select {
	case <-postReadinessDone:
	case <-startupWaitCtx.Done():
		clean = false
		lg.Warn("post-readiness shutdown timed out", loggateway.StepID("shutdown.post_readiness"), loggateway.Err(startupWaitCtx.Err()))
	}
	startupWaitCancel()
	waitCtx, waitCancel := context.WithTimeout(context.Background(), dispatcherTimeout)
	if err := dispatcher.Wait(waitCtx); err != nil {
		clean = false
		lg.Warn("command dispatcher shutdown timed out", loggateway.StepID("shutdown.command_dispatcher"), loggateway.Err(err))
	}
	waitCancel()
	return clean
}

// initialPermRefreshTimeout 启动首刷预算（评审 2026-11-09 D-LOW）：首刷位于
// 启动关键路径，无超时的 DB 挂起会把进程就绪无限拖死。10s 与探针/健康档同量级。
const initialPermRefreshTimeout = 10 * time.Second

// initialPermRefresh 执行权限解析器启动首刷，带超时预算。失败（含超时）按既有
// 语义降级：仅 Warn 不阻断启动——空缓存 = 纯内置兜底（fail-usable 而非
// fail-open，DB 收窄的授权不会因此放大），DB 就绪后由周期刷新接管。与后续
// 周期刷新失败路径（Refresh 内保旧缓存 + Warn）一致。
func initialPermRefresh(r *data.RolePermissionResolver, lg loggateway.Logger, timeout time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := r.Refresh(ctx); err != nil {
		lg.Warn("permission resolver initial refresh failed; builtin fallback until first success", loggateway.StepID("auth.perm_resolver_init"), loggateway.Err(err))
	}
}

// startReadinessDependentServices starts all services that require the data layer
// to be fully initialized (DDL migrations, data migrations, seed data).
// Extracted from BeforeStart so it can run in a background goroutine after
// the HTTP server starts listening, allowing /healthz to report "starting".
func startReadinessDependentServices(
	ctx context.Context,
	guard *service.SessionStatusGuard,
	orchCache *biz.OrchestrationCache,
	sideConsumers *biz.EventBusSideConsumers,
	sessions *biz.SessionUsecase,
	eventInfra *event.Infra,
	pipeline logpipeline.Pipeline,
	loggingSinks []*conf.LoggingSink,
	spiritUC *biz.SpiritTeamUsecase,
	vaultSyncSup *knowledge.VaultSyncSupervisor,
	graphBuildDeps *chatagent.TRPCBuilderDeps,
	chatSvc *service.ChatService,
	embedder *knowledge.MultiProviderEmbedder,
	gateCards *service.ChannelGateCards,
	lg loggateway.Logger,
) {
	// P1-3：DB ready 后拉起全部存量 vault 的同步循环（root_path 非空）。
	if vaultSyncSup != nil {
		vaultSyncSup.StartAll(ctx)
	}
	// MCP 连接预热：后台建立全部启用服务器的池化连接（stdio 子进程/TCP
	// 会话），首个用户请求不再承担冷连接成本。单服务器失败仅告警不阻塞。
	if graphBuildDeps != nil {
		safego.Go(ctx, "startup.mcp_prewarm", func() {
			chatagent.PrewarmMCPToolSets(ctx, *graphBuildDeps, lg)
		})
	}
	// __spirit__ agent 启动预构建：消除进程首个语音/聊天 Turn 的冷构建
	// （实测 2.6-8s）。后台执行，失败仅 Warn 不阻塞启动（Always-Ready）。
	if chatSvc != nil {
		safego.Go(ctx, "startup.spirit_agent_prewarm", func() {
			chatSvc.PrewarmSpiritAgent(ctx)
		})
	}
	// C3：embedding 冷启动预热——最小 ping 请求把 TCP/TLS 握手 + 远端模型
	// 冷启动（实测 ~2.4s）移出首个记忆召回 Turn。与 spirit 预构建并列；
	// 内部 60s 成功去重，失败仅 Warn（K3），未配置静默跳过。
	if embedder != nil {
		safego.Go(ctx, "startup.embedding_prewarm", func() {
			_ = embedder.Prewarm(ctx)
		})
	}
	if err := guard.OnStartup(ctx); err != nil {
		lg.Warn("session status guard startup failed", loggateway.StepID("startup.guard"), loggateway.Err(err))
	}
	if orchCache != nil {
		orchCache.InitFromRepo(ctx)
	}
	if sideConsumers != nil {
		sideConsumers.Start(ctx)
	}
	// 渠道交互门卡片（确认/澄清）：订阅 step 事件发卡/PATCH。
	if gateCards != nil {
		gateCards.Start(ctx)
	}
	sessions.StartMetricsFlusher(ctx)
	// 日志管道自观测（audit P1-1）：把 logpipeline 内部 drop/throttle/panic
	// 计数导出为 Prometheus 指标，日志静默丢失由此可见。
	startLogPipelineStatsReporter(ctx, pipeline)
	if eventInfra != nil {
		if pipeline != nil {
			if len(loggingSinks) > 0 {
				// Config-driven: create eventbus sinks from config
				for _, s := range loggingSinks {
					cfg := protoSinkToConfig(s)
					if cfg.Type != "eventbus" {
						continue
					}
					sink, err := logpipeline.NewSinkFromConfig(cfg, logpipeline.SinkFactoryDeps{
						EventBusPublisher: event.NewLogPipelinePublisher(eventInfra.MonitorEventBus),
					})
					if err != nil {
						lg.Warn("failed to create eventbus sink from config", loggateway.Str("sink", cfg.Name), loggateway.Err(err))
						continue
					}
					// Wrap with sanitizing sink to prevent secrets from leaking into event bus logs.
					pipeline.AddSink(logpipeline.NewSanitizingSink(sink))
				}
			} else {
				// Default: add eventbus sink with "info" level
				pipeline.AddSink(logpipeline.NewSanitizingSink(logpipeline.NewEventBusSink(event.NewLogPipelinePublisher(eventInfra.MonitorEventBus), "info")))
			}
		}
	}
	lg.Info("event infra bound for monitor flow logs", loggateway.StepID("startup.event_infra"))

	// Start background team completion polling (30s interval).
	// This supplements the event-driven path (HandleTeamTurnResult) with a
	// moderate-frequency backup to catch cases where completion events are
	// missed. Purely backend logic — no frontend-visible activity events.
	if spiritUC != nil {
		spiritUC.StartBackgroundPolling(ctx, 30*time.Second)
	}
}

// newSystemFlowEmitter builds a system-domain flow emitter over the shared
// monitor bus. Returns nil when the bus is unavailable (tests).
func newSystemFlowEmitter(ctx context.Context, infra *event.Infra, lg loggateway.Logger) *event.TraceEmitter {
	if infra == nil || infra.MonitorEventBus == nil {
		return nil
	}
	return event.NewTraceEmitterForRun(event.TraceEmitterOpts{
		Ctx:    ctx,
		Domain: event.TraceDomainSystem,
		LG:     lg,
		Infra:  infra,
	})
}

// emitStartupFlows emits the one-shot startup flow logs (telemetry, migration,
// seed, ready, auth bypass) after readiness-dependent services — including the
// flow log persist consumer — have started, so the events are persisted.
// Migration/seed run inside data.NewData (pre-bus), so they are emitted here
// retroactively with a coarse duration measured from newApp entry.
func emitStartupFlows(ctx context.Context, infra *event.Infra, lg loggateway.Logger, startupBegin time.Time) {
	em := newSystemFlowEmitter(ctx, infra, lg)
	if em == nil {
		return
	}
	// Telemetry init ran pre-bus (main.go); emit its recorded outcome now.
	switch res := telemetry.LastInitResult(); res.Status {
	case telemetry.InitStatusOK:
		em.LogDone("system.telemetry.init", "遥测初始化完成",
			event.P("endpoint", res.Endpoint), event.P("protocol", res.Protocol))
	case telemetry.InitStatusNoop:
		em.LogSkip("system.telemetry.noop", "遥测未配置，使用 noop 提供者")
	case telemetry.InitStatusError:
		em.LogError("system.telemetry.error", "遥测初始化失败",
			event.P("endpoint", res.Endpoint), event.P("protocol", res.Protocol),
			event.P("error", res.ErrMessage))
	}
	// Gate 已开放 ⇒ P1（L1/L2/L3 迁移 + 种子）全部完成。
	em.LogDone("system.startup.migration", "数据库迁移完成",
		event.P("stages", "L1,L2,L3"),
		event.P("duration_ms", time.Since(startupBegin).Milliseconds()))
	em.LogDone("system.startup.seed", "基础数据种子完成")
	em.LogDone("system.startup.ready", "服务就绪")
	// 认证绕过状态（WarnIfBypassEnabled 在 main.go 早期运行，此处延迟发射）。
	if auth.HTTPAuthBypassEnabled() {
		em.LogWarn("system.auth.bypass_warn", "", "认证绕过告警：KRATOS_HTTP_AUTH_DISABLED 已启用，请勿在生产环境使用")
		em.LogWarn("system.auth.bypass_active", "", "认证绕过已启用：所有请求以 UserID=1 (admin) 身份执行")
	} else if auth.BypassRequested() {
		em.LogWarn("system.auth.bypass_refused", "", "认证绕过被拒绝：KRATOS_HTTP_AUTH_DISABLED 已设置但 DEPLOY_ENV 非 dev/test")
	}
}

// emitStartupMigrationFailure emits the migration failure flow log when the
// readiness gate reports failed (P1 步骤失败，服务不就绪).
func emitStartupMigrationFailure(ctx context.Context, infra *event.Infra, lg loggateway.Logger, reason string) {
	em := newSystemFlowEmitter(ctx, infra, lg)
	if em == nil {
		return
	}
	em.LogError("system.startup.migration", "数据库迁移失败",
		event.P("error", reason))
}
