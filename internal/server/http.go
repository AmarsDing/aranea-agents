package server

import (
	"context"
	nethttp "net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	a2av1 "aranea-agents/api/kratos/a2a/v1"
	adminv1 "aranea-agents/api/kratos/admin/v1"
	agentv1 "aranea-agents/api/kratos/agent/v1"
	agentbridgev1 "aranea-agents/api/kratos/agentbridge/v1"
	airefinev1 "aranea-agents/api/kratos/ai_refine/v1"
	approvalv1 "aranea-agents/api/kratos/approval/v1"
	artifactv1 "aranea-agents/api/kratos/artifact/v1"
	avatarv1 "aranea-agents/api/kratos/avatar/v1"
	ceoboardv1 "aranea-agents/api/kratos/ceoboard/v1"
	channelv1 "aranea-agents/api/kratos/channel/v1"
	chatv1 "aranea-agents/api/kratos/chat/v1"
	computerusev1 "aranea-agents/api/kratos/computeruse/v1"
	credentialv1 "aranea-agents/api/kratos/credential/v1"
	cronv1 "aranea-agents/api/kratos/cron/v1"
	decisionv1 "aranea-agents/api/kratos/decision/v1"
	ecosystemv1 "aranea-agents/api/kratos/ecosystem/v1"
	evaluationv1 "aranea-agents/api/kratos/evaluation/v1"
	evolutionv1 "aranea-agents/api/kratos/evolution/v1"
	fleetv1 "aranea-agents/api/kratos/fleet/v1"
	gatewayv1 "aranea-agents/api/kratos/gateway/v1"
	graphv1 "aranea-agents/api/kratos/graph/v1"
	hookv1 "aranea-agents/api/kratos/hook/v1"
	knowledgev1 "aranea-agents/api/kratos/knowledge/v1"
	learningloopv1 "aranea-agents/api/kratos/learning_loop/v1"
	llmprovidermodelv1 "aranea-agents/api/kratos/llm_provider_model/v1"
	mcpserverv1 "aranea-agents/api/kratos/mcp_server/v1"
	memoryv1 "aranea-agents/api/kratos/memory/v1"
	modelcatalogv1 "aranea-agents/api/kratos/model_catalog/v1"
	monitorv1 "aranea-agents/api/kratos/monitor/v1"
	officev1 "aranea-agents/api/kratos/office/v1"
	organizationv1 "aranea-agents/api/kratos/organization/v1"
	packv1 "aranea-agents/api/kratos/pack/v1"
	pluginv1 "aranea-agents/api/kratos/plugin/v1"
	reviewv1 "aranea-agents/api/kratos/review/v1"
	runtimeprofilev1 "aranea-agents/api/kratos/runtime_profile/v1"
	sandboxv1 "aranea-agents/api/kratos/sandbox/v1"
	secopsv1 "aranea-agents/api/kratos/secops/v1"
	selfimprovementv1 "aranea-agents/api/kratos/self_improvement/v1"
	sessionv1 "aranea-agents/api/kratos/session/v1"
	skillv1 "aranea-agents/api/kratos/skill/v1"
	skilldedupv1 "aranea-agents/api/kratos/skill_dedup/v1"
	skillevosuggv1 "aranea-agents/api/kratos/skill_evolution_suggestion/v1"
	skillintlv1 "aranea-agents/api/kratos/skill_intelligence/v1"
	systemsettingv1 "aranea-agents/api/kratos/system_setting/v1"
	taxonomyv1 "aranea-agents/api/kratos/taxonomy/v1"
	teamv1 "aranea-agents/api/kratos/team/v1"
	toolv1 "aranea-agents/api/kratos/tool/v1"
	usagev1 "aranea-agents/api/kratos/usage/v1"
	a2atrpc "aranea-agents/internal/a2a/trpc"
	"aranea-agents/internal/biz/fleet"
	"aranea-agents/internal/conf"
	servermw "aranea-agents/internal/server/middleware"
	"aranea-agents/internal/service"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/validate"

	"github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/middleware/recovery"
	"github.com/go-kratos/kratos/v2/middleware/tracing"
	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	"google.golang.org/genproto/googleapis/api/httpbody"
)

type ReadinessProbe interface {
	IsReady() bool
	IsFailed() bool
	FailedReason() string
}

func NewHTTPServer(c *conf.Server, s *ServiceRegistry, wsSrv *WSServer, voiceSrv *VoiceWSServer, readiness ReadinessProbe, lg loggateway.Logger) *kratoshttp.Server {
	var opts = []kratoshttp.ServerOption{
		kratoshttp.Filter(
			CorsDevFilter(),
			readinessFilter(readiness),
			loginRateLimitFilter(newLoginLimiter(time.Now), lg),
			auth.Middleware(lg),
			servermw.ForceResetHTTPFilter(lg),
			servermw.WorkspaceFilter(),
		),
		kratoshttp.Middleware(
			tracing.Server(),
			recovery.Recovery(),
			servermw.APIToKratos(),
			validate.Middleware(),
			// P1-5: 敏感域权限码硬判（认证由 Filter 链 auth.Middleware 先行保证）。
			servermw.Permission(servermw.DefaultPermissionRegistry(), lg),
			// P1 补漏: force_reset 强制改密门（豁免组外一律 403）。
			servermw.ForceResetGate(lg),
		),
		// Skill ZIP import accepts JSON bytes or legacy multipart/form-data.
		kratoshttp.RequestDecoder(service.DecodeSkillImportRequest),
		// Ensure all JSON responses declare charset=utf-8 to prevent
		// encoding misinterpretation on Windows (e.g. GBK default).
		kratoshttp.ResponseEncoder(utf8ResponseEncoder),
		kratoshttp.ErrorEncoder(utf8ErrorEncoder),
	}
	if c.Http.Network != "" {
		opts = append(opts, kratoshttp.Network(c.Http.Network))
	}
	if c.Http.Addr != "" {
		opts = append(opts, kratoshttp.Address(c.Http.Addr))
	}
	if c.Http.Timeout != nil {
		opts = append(opts, kratoshttp.Timeout(c.Http.Timeout.AsDuration()))
	}
	srv := kratoshttp.NewServer(opts...)
	defaultHealthChecker.SetLogger(lg)

	configureMVPMedia(readiness, lg)

	// P0-6 阶段 0：replica-safety 启动自检（未声明/声明 1 静默通过任何路径；
	// 声明 >1 逐项 Warn，ENFORCE 开启时仅 Error 级上报——硬中止接线属批 B
	// 部署立场拍板项，见 docs/development/replica-safety.md）。
	// 批 C Q3（2026-10-22）：server.declared_replicas conf 挂载（>0 优先于
	// ARANEA_DECLARED_REPLICAS env 回落）。
	if _, rerr := service.RunReplicaSafetyStartupCheckWithOverride(lg, nil, c.ParsedDeclaredReplicas()); rerr != nil {
		lg.Error("replica-safety 启动自检触发 fail-fast 灰度",
			loggateway.Err(rerr))
	}

	// V 桶 minor：XFF 可信代理门启动姿态 Warn（P0 默认配置兑现——未配置
	// KRATOS_TRUSTED_PROXY_CIDRS 时离机前置拓扑会把登录限流坍缩成单桶）。
	warnXFFTrustedProxyStartup(lg)

	// Custom routes MUST be registered before proto services so that exact
	// paths (e.g. /v1/artifacts/download) take priority over wildcard
	// patterns (e.g. /v1/artifacts/{id}).
	registerCustomRoutes(srv, s.ChannelIngress, s.Artifact, s.Knowledge, s.A2APublic, s.SystemSetting, s.EcosystemPreset, s.AGUICompat, s.OpenAISession, s.A2AExtension, s.TwinOpenAPI, s.ConfigGraph, s.Diagnostics, s.Ceoboard, s.Board)
	registerMVPMediaRoutes(srv)
	// Custom raw HTTP routes below bypass Kratos proto middleware, so each enforces
	// its own authentication/authorization gate explicitly:
	//   - /gw/*             : HMAC virtual gateway key + model ACL + budget (llmgateway_http.go)
	//   - /mcp/hub/*        : auth.FromContext + ForceReset + admin/coding.manage/mcp.manage (mcphub_http.go)
	//   - /v1/extensions/*  : auth.FromContext + ForceReset + admin/coding.manage/system.setting + workspace scope (extensions_http.go)
	registerLLMGatewayRoutes(srv, lg)
	registerMCPHubRoutes(srv, lg)
	// Harness 多任务运行台：终端 WebSocket + fleetctl 入口（非 proto，见 fleet_ws.go）。
	var fleetUC *fleet.Usecase
	if s.Fleet != nil {
		fleetUC = s.Fleet.Usecase()
		fleetEP := NewFleetEndpoints(fleetUC, lg)
		fleetEP.SetRevocationRegistrar(wsSrv)
		fleetEP.RegisterOnKratos(srv)
	}
	extEP := NewExtensionsEndpoints(fleetUC, lg)
	extEP.RegisterOnKratos(srv)
	SetActiveExtensionsEndpoints(extEP)
	registerProtoServices(srv, s)
	registerCompatibilityRedirects(srv)
	registerInfrastructureRoutes(srv, readiness)
	wsSrv.RegisterOnKratos(srv)
	if voiceSrv != nil {
		// MEDIUM-2（评审 2026-11-09）：voice WS 纳入 WSServer 会话吊销覆盖
		// （同一 pub/sub 推送 + 周期兜底扫描，不复制第二套循环）。wsSrv 为
		// nil（WS 未启用）时 WSServer 方法 nil-safe 短路，语音侧退化为不登记。
		voiceSrv.SetRevocationRegistrar(wsSrv)
		voiceSrv.RegisterOnKratos(srv)
	}

	return srv
}

func registerProtoServices(srv *kratoshttp.Server, s *ServiceRegistry) {
	adminv1.RegisterAdminServiceHTTPServer(srv, s.Admin)
	avatarv1.RegisterAvatarServiceHTTPServer(srv, s.Avatar)
	agentv1.RegisterAgentServiceHTTPServer(srv, s.Agents)
	if s.AIRefine != nil {
		airefinev1.RegisterAIRefineServiceHTTPServer(srv, s.AIRefine)
	}
	llmprovidermodelv1.RegisterLlmProviderModelServiceHTTPServer(srv, s.LLM)
	hookv1.RegisterHookServiceHTTPServer(srv, s.Hook)
	cronv1.RegisterCronServiceHTTPServer(srv, s.Cron)
	credentialv1.RegisterCredentialServiceHTTPServer(srv, s.Credential)
	pluginv1.RegisterPluginServiceHTTPServer(srv, s.Plugin)
	mcpserverv1.RegisterMCPServerServiceHTTPServer(srv, s.MCPServer)
	skillv1.RegisterSkillServiceHTTPServer(srv, s.Skill)
	toolv1.RegisterToolServiceHTTPServer(srv, s.Tool)
	sessionv1.RegisterSessionServiceHTTPServer(srv, s.Session)
	if s.Session != nil {
		srv.Route("/").GET("/v1/sessions/{session_id}/summaries", s.Session.ListSessionSummariesHTTP())
	}
	sessionv1.RegisterSessionV2ServiceHTTPServer(srv, s.SessionV2)
	channelv1.RegisterChannelServiceHTTPServer(srv, s.Channel)
	usagev1.RegisterUsageServiceHTTPServer(srv, s.Usage)
	monitorv1.RegisterMonitorServiceHTTPServer(srv, s.Monitor)
	memoryv1.RegisterMemoryServiceHTTPServer(srv, s.Memory)
	systemsettingv1.RegisterSystemSettingServiceHTTPServer(srv, s.SystemSetting)
	modelcatalogv1.RegisterModelCatalogServiceHTTPServer(srv, s.ModelCatalog)
	teamv1.RegisterTeamServiceHTTPServer(srv, s.Teams)
	chatv1.RegisterChatServiceHTTPServer(srv, s.Chat)
	computerusev1.RegisterComputerUseServiceHTTPServer(srv, s.ComputerUse)
	agentbridgev1.RegisterAgentBridgeServiceHTTPServer(srv, s.AgentBridge)
	if s.AgentBridge != nil {
		srv.Route("/").DELETE("/v1/agentbridge/tasks/{id}", s.AgentBridge.DeleteTaskHTTP())
	}
	graphv1.RegisterGraphServiceHTTPServer(srv, s.Graph)
	artifactv1.RegisterArtifactServiceHTTPServer(srv, s.Artifact)
	knowledgev1.RegisterKnowledgeServiceHTTPServer(srv, s.Knowledge)
	evaluationv1.RegisterEvaluationServiceHTTPServer(srv, s.Eval)
	a2av1.RegisterA2AServiceHTTPServer(srv, s.A2A)
	a2av1.RegisterFederationServiceHTTPServer(srv, s.Federation)
	ecosystemv1.RegisterEcosystemServiceHTTPServer(srv, s.Ecosystem)
	gatewayv1.RegisterGatewayServiceHTTPServer(srv, s.Gateway)
	taxonomyv1.RegisterTaxonomyServiceHTTPServer(srv, s.Taxonomy)
	organizationv1.RegisterOrganizationServiceHTTPServer(srv, s.Organization)
	skillintlv1.RegisterSkillIntelligenceServiceHTTPServer(srv, s.SkillIntel)
	skilldedupv1.RegisterSkillDedupServiceHTTPServer(srv, s.SkillDedup)
	skillevosuggv1.RegisterSkillEvolutionSuggestionServiceHTTPServer(srv, s.SkillEvoSuggestion)
	evolutionv1.RegisterEvolutionServiceHTTPServer(srv, s.Evolution)
	packv1.RegisterPackServiceHTTPServer(srv, s.Pack)
	runtimeprofilev1.RegisterRuntimeProfileServiceHTTPServer(srv, s.RuntimeProfile)
	sandboxv1.RegisterSandboxServiceHTTPServer(srv, s.Sandbox)
	if s.DecisionRecord != nil {
		decisionv1.RegisterDecisionRecordServiceHTTPServer(srv, s.DecisionRecord)
	}
	if s.LearningLoop != nil {
		learningloopv1.RegisterLearningLoopServiceHTTPServer(srv, s.LearningLoop)
	}
	if s.SelfImprovement != nil {
		selfimprovementv1.RegisterSelfImprovementServiceHTTPServer(srv, s.SelfImprovement)
	}
	if s.Ceoboard != nil {
		ceoboardv1.RegisterCeoboardServiceHTTPServer(srv, s.Ceoboard)
	}
	if s.ApprovalCenter != nil {
		approvalv1.RegisterApprovalCenterServiceHTTPServer(srv, s.ApprovalCenter)
	}
	if s.Review != nil {
		reviewv1.RegisterReviewServiceHTTPServer(srv, s.Review)
	}
	if s.OfficeSchedule != nil {
		officev1.RegisterOfficeScheduleServiceHTTPServer(srv, s.OfficeSchedule)
	}
	if s.OfficeNotify != nil {
		officev1.RegisterOfficeNotifyServiceHTTPServer(srv, s.OfficeNotify)
	}
	if s.OfficeApps != nil {
		officev1.RegisterOfficeAppsServiceHTTPServer(srv, s.OfficeApps)
	}
	if s.OfficeMail != nil {
		officev1.RegisterOfficeMailServiceHTTPServer(srv, s.OfficeMail)
	}
	if s.Secops != nil {
		secopsv1.RegisterSecopsServiceHTTPServer(srv, s.Secops)
	}
	if s.Fleet != nil {
		fleetv1.RegisterFleetServiceHTTPServer(srv, s.Fleet)
	}
}

// registerCustomRoutes registers cross-cutting operational routes that bypass proto
// registration. These routes have specific requirements that make proto registration
// impractical:
//   - /webhooks/{channel_key}: third-party webhook callbacks with varying path segments
//   - /v1/artifacts/download: signed download with direct response writer access
//   - /v1/knowledge/documents/{id}/asset (GET/PUT): raw file streaming & binary save-back (G2-B6, Range/inline media + Office online edit save)
//   - /v1/knowledge/office-config (GET) + /v1/knowledge/documents/{id}/office-session (GET/POST):
//     ONLYOFFICE / Collabora Online 双引擎状态探测与编辑器会话签发（走标准用户 JWT 鉴权）
//   - /v1/knowledge/office-gateway/onlyoffice/{files,callback}/{id} +
//     /v1/knowledge/office-gateway/wopi/files/{id}[/contents]:
//     ONLYOFFICE 与 Collabora Online (WOPI) 容器回源机器网关；no-auth 前缀放行，handler 内强校验
//     HMAC-SHA256 短期文档会话令牌（绑定 doc_id/workspace_id/uid/can_write）及 ONLYOFFICE JWT / SSRF 白名单
//   - /v1/knowledge/local-dirs (GET/POST) + /v1/knowledge/documents/{id}/open-local:
//     工作台 › 资料 P1 的本机动作（列 / 建本机文件夹、用默认程序打开），只在
//     FEATURES_LOCAL_REVEAL_ENABLED 时注册，handler 内只放管理员；打开只放文档类扩展名
//   - /v1/knowledge/documents/{id}/autolink-preview|autolink: confirm-then-apply outgoing wikilinks
//   - /v1/knowledge/collections/{id}/health|experts|writeback-pending: SP7 G7/G8 + pending gate
//   - /v1/knowledge/search/asof + /v1/knowledge/vaults/{id}/graph/asof:
//     G-05 as-of 双时态读面（custom JSON 避免 make api，ADR-KN-20261020-K；
//     鉴权同默认 JWT Filter + assertCollectionAccess 404 反 IDOR）
//   - /v1/knowledge/connectors + /{id} + /{id}/{sync,runs,items,credential}:
//     G-38-W5 SourceSync 管理面（custom JSON，ADR-KN-20261023-G38-API 同批；
//     凭据面 audit 只记 credential_key 严禁 secret）
//   - /api/v1/config-graph/rebuild|status|nodes|nodes/{type}/{ref}/impact|dependencies|edges|health:
//     M81 config-asset graph (handwritten JSON, generation-scoped reads;
//     async rebuild trigger must outlive the request ctx)
//   - /api/v1/admin/diagnostics: 79-runtime-governance R8 doctor API（同
//     ecosystem preset 先例：/api/v1 子树被 twinOpenAPI 前缀接管，proto
//     注册次序在其后会被遮蔽，故走 custom route）
//   - /v1/ceoboard/webhooks/{source}: ceoboard webhook 机器入口（整合 P2-7）。
//     共享密钥 X-CEO-Key 由 receiver 自备校验，JWT 权限链不适用；且
//     「原始 body 字节 → sha256 digest → 幂等键链」的保真语义要求绕过
//     proto Struct 解码，故不走 proto 注册（P2-1 已裁定 webhook 入站
//     不进契约）。no-auth 前缀注册使 auth filter 放行，密钥是唯一闸门。
//   - /v1/ceoboard/event?uid=: ceoboard 事件详情查询参数出口（评审 2026-11-09
//     D2）。proto 路由 GetEvent 的 {uid} 是路径段，event_uid 含 '/'、'?' 等
//     保留字符时无法经 HTTP 网关寻址；permission 注册表键必须存在于 proto
//     （arch 测试硬约束），故 ceoboard.view 在 handler 内硬判。不在 no-auth
//     前缀内，JWT 过滤器照常被验。
//   - /v1/ceoboard/org-graph + /v1/ceoboard/company: 看板总览只读 JSON BFF
//     （03-看板 §14）。挂在常驻 BoardService 上，不跟驾驶舱运行时开关（运行时
//     关着时 company 原来 404）；不改 ceoboard.proto，ceoboard.view 在 handler
//     内硬判（同 event?uid=），JWT 过滤器照常被验。
//
// All custom routes are explicitly documented here for auditability. New bypass routes
// MUST be added to this centralized block with justification comments.
func registerCustomRoutes(
	srv *kratoshttp.Server,
	channelIngress *service.ChannelIngress,
	artifactSvc *service.ArtifactService,
	knowledgeSvc *service.KnowledgeService,
	a2aPublic *a2atrpc.EndpointRegistry,
	systemSettingSvc *service.SystemSettingService,
	ecosystemPresetSvc *service.EcosystemPresetService,
	aguiCompat *service.AGUICompatService,
	openaiSession *service.OpenAISessionCompatService,
	a2aExtension *service.A2AExtensionCompatService,
	twinOpenAPI *service.TwinOpenAPICompatService,
	configGraphSvc *service.ConfigGraphService,
	diagnosticsSvc *service.DiagnosticsService,
	ceoboardSvc *service.CeoboardService,
	boardSvc *service.BoardService,
) {
	// GET /v1/system/info — CLI info endpoint; requires auth (not in noAuthPaths).
	if systemSettingSvc != nil {
		srv.Route("/").GET("/v1/system/info", systemSettingSvc.GetSystemInfoHandler("", "", ""))
	}
	if channelIngress != nil {
		auth.RegisterWebhookPath("/webhooks/")
		srv.Route("/").POST("/webhooks/{channel_key}", channelIngress.FeishuWebhookHTTP())
		// 微信公众号接入时先用 GET + echostr 校验地址，同一个处理器按平台分支
		srv.Route("/").GET("/webhooks/{channel_key}", channelIngress.FeishuWebhookHTTP())
	}
	if ceoboardSvc != nil {
		// 见上方 custom-route 清单：X-CEO-Key 机器入口，receiver 自备校验。
		auth.RegisterNoAuthPathPrefix("/v1/ceoboard/webhooks/")
		srv.Route("/").POST("/v1/ceoboard/webhooks/{source}", func(ctx kratoshttp.Context) error {
			ceoboardSvc.WebhookHandler(ctx.Vars().Get("source")).ServeHTTP(ctx.Response(), ctx.Request())
			return nil
		})
		// 评审 2026-11-09 D2：GET /v1/ceoboard/event?uid=<event_uid>——proto 路由
		// GetEvent 的 {uid} 为路径段，event_uid 含 '/'、'?' 等保留字符时无法经
		// HTTP 网关寻址，故提供查询参数出口（鉴权在 handler 内硬判 ceoboard.view，
		// 理由见 GetEventByUIDHTTP 注释；本路由不在 no-auth 前缀内，JWT 过滤器照常被验）。
		srv.Route("/").GET("/v1/ceoboard/event", func(ctx kratoshttp.Context) error {
			ceoboardSvc.GetEventByUIDHTTP(ctx.Response(), ctx.Request())
			return nil
		})
	}
	if boardSvc != nil {
		// 见上方 custom-route 清单：看板总览只读 BFF，ceoboard.view 在 handler 内硬判。
		srv.Route("/").GET("/v1/ceoboard/company", func(ctx kratoshttp.Context) error {
			boardSvc.CompanyViewHTTP(ctx.Response(), ctx.Request())
			return nil
		})
		srv.Route("/").GET("/v1/ceoboard/org-graph", func(ctx kratoshttp.Context) error {
			boardSvc.OrgGraphHTTP(ctx.Response(), ctx.Request())
			return nil
		})
	}
	if artifactSvc != nil {
		auth.RegisterNoAuthPath("/v1/artifacts/download")
		srv.Route("/").GET("/v1/artifacts/download", func(ctx kratoshttp.Context) error {
			artifactSvc.ServeSignedDownload(ctx.Response(), ctx.Request())
			return nil
		})
		// POST /v1/system/reveal — M27 Phase 5 本地打开文件夹；默认关闭
		// （FEATURES_LOCAL_REVEAL_ENABLED），仅本地单机部署启用。未开启时
		// 路由不注册（404），前端经 GET /v1/system/info features.local_reveal 探知。
		if conf.LocalRevealEnabled() {
			srv.Route("/").POST("/v1/system/reveal", func(ctx kratoshttp.Context) error {
				artifactSvc.ServeRevealLocal(ctx.Response(), ctx.Request())
				return nil
			})
		}
	}
	if knowledgeSvc != nil {
		// G2-B6：原始文件流式输出（图片/音频/视频 inline，word 下载，Range 拖动）。
		// 鉴权走标准 auth 过滤器（前端 fetch 带 JWT → blob/object URL 渲染）。
		srv.Route("/").GET("/v1/knowledge/documents/{id}/asset", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeDocumentAsset(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").PUT("/v1/knowledge/documents/{id}/asset", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeUpdateDocumentAsset(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		// ONLYOFFICE & Collabora Online (WOPI) 双协议支持：用户态配置探测/会话签发 + 机器回源网关。
		srv.Route("/").GET("/v1/knowledge/office-config", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeOfficeConfig(ctx.Response(), ctx.Request())
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/documents/{id}/office-session", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeDocumentOfficeSession(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/documents/{id}/office-session", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeDocumentOfficeSession(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		auth.RegisterNoAuthPathPrefix(service.OfficeGatewayPrefix)
		srv.Route("/").GET("/v1/knowledge/office-gateway/onlyoffice/files/{id}", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeOnlyOfficeFile(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").HEAD("/v1/knowledge/office-gateway/onlyoffice/files/{id}", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeOnlyOfficeFile(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/office-gateway/onlyoffice/callback/{id}", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeOnlyOfficeCallback(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/office-gateway/wopi/files/{id}", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeWOPICheckOrLock(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/office-gateway/wopi/files/{id}", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeWOPICheckOrLock(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/office-gateway/wopi/files/{id}/contents", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeWOPIFileContents(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/office-gateway/wopi/files/{id}/contents", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeWOPIFileContents(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		// 工作台 › 资料 P1：建库向导列 / 建本机文件夹、用本机程序打开。和 /v1/system/reveal
		// 同属单机本地部署功能，同一个开关（FEATURES_LOCAL_REVEAL_ENABLED），只给管理员。
		if conf.LocalRevealEnabled() {
			srv.Route("/").GET("/v1/knowledge/local-dirs", func(ctx kratoshttp.Context) error {
				knowledgeSvc.ServeLocalDirs(ctx.Response(), ctx.Request())
				return nil
			})
			srv.Route("/").POST("/v1/knowledge/local-dirs", func(ctx kratoshttp.Context) error {
				knowledgeSvc.ServeCreateLocalDir(ctx.Response(), ctx.Request())
				return nil
			})
			srv.Route("/").POST("/v1/knowledge/documents/{id}/open-local", func(ctx kratoshttp.Context) error {
				knowledgeSvc.ServeOpenLocal(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
				return nil
			})
		}
		// US-39：出链成链预览/确认（custom JSON，避免 make api）。
		srv.Route("/").GET("/v1/knowledge/documents/{id}/autolink-preview", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeAutolinkPreview(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/documents/{id}/autolink", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeAutolinkApply(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/documents/{id}/visibility", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeDocumentVisibility(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/documents/{id}/visibility", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeDocumentVisibility(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		// US-43 / US-42 / US-44：健康度、专家、待确认写回。
		srv.Route("/").GET("/v1/knowledge/collections/{id}/health", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCollectionHealth(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/collections/{id}/experts", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCollectionExperts(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/collections/{id}/writeback-pending", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeWriteBackPending(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/collections/{id}/writeback-pending/apply", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeWriteBackPendingApply(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		// US-45：显式成链回填（会改写 Markdown）；US-46：写回落点只读解析。
		srv.Route("/").POST("/v1/knowledge/collections/{id}/autolink-backfill", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeAutolinkBackfill(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		// 2026-12-07 知识库建设提升（A2/A3/A4/B1/D1-D7/E2-E5）REST 扩展路由
		srv.Route("/").GET("/v1/knowledge/collections/{id}/ingest-config", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCollectionIngestConfig(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").PUT("/v1/knowledge/collections/{id}/ingest-config", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCollectionIngestConfig(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/collections/{id}/prune-preview", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServePrunePreview(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/collections/{id}/prune-execute", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServePruneExecute(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/collections/{id}/retry-vision", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeRetryPendingVision(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/collections/{id}/lint", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCollectionLint(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/collections/{id}/proposals/batch", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeBatchResolveProposals(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/collections/{id}/guide", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCollectionGuide(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").PUT("/v1/knowledge/collections/{id}/guide", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCollectionGuide(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/collections/{id}/catalog", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCollectionCatalog(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/collections/{id}/wiki-log", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCollectionWikiLog(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/collections/{id}/compile", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCollectionCompile(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		// 12-08 知识编译任务：发起 / 进度 / 取消。
		srv.Route("/").POST("/v1/knowledge/collections/{id}/compile-jobs", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCompileJobs(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"), "start")
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/collections/{id}/compile-jobs/current", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCompileJobs(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"), "current")
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/collections/{id}/compile-jobs/cancel", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCompileJobs(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"), "cancel")
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/collections/{id}/save-answer", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeSaveAnswer(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/documents/{id}/chunks", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeDocumentChunks(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		// 2026-12-08 知识库界面重设计：分层拓扑、文档表数字、文档实体（只读聚合）。
		srv.Route("/").GET("/v1/knowledge/collections/{id}/topology", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCollectionTopology(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/collections/{id}/doc-stats", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCollectionDocStats(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/collections/{id}/doc-entities", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCollectionDocEntities(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/collections/{id}/hit-test-cases", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeHitTestCases(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/collections/{id}/hit-test-cases", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeHitTestCases(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").DELETE("/v1/knowledge/hit-test-cases/{id}", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeDeleteHitTestCase(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/writeback-home", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeWriteBackHome(ctx.Response(), ctx.Request())
			return nil
		})
		// G-05-asof（ADR-KN-20261020-K）：as-of 时态读面——检索快照（POST，body 复用
		// search 现字段集 + valid_at/recorded_at）与图快照（GET，query 参数同义）。
		srv.Route("/").POST("/v1/knowledge/search/asof", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeSearchAsOf(ctx.Response(), ctx.Request())
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/vaults/{id}/graph/asof", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeCollectionGraphAsOf(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		// G-38-W5（ADR-KN-20261023-G38-API）：SourceSync 连接器管理面七组
		// 契约（custom JSON——迭代期字段不稳+knowledge.proto 并行脏区，晋升
		// 条件=第二 connector kind GA 或 G-40 启动；鉴权=默认 JWT Filter +
		// workspace 404 反枚举 + 集合访问闸双重兜底；凭据面 recordAudit
		// Summary 只记 key 严禁 secret）。handler 薄化：业务裁决在
		// knowledgesync.AdminService，本层只做路由/状态码。
		srv.Route("/").GET("/v1/knowledge/connectors", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeSourceConnectors(ctx.Response(), ctx.Request())
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/connectors", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeSourceConnectors(ctx.Response(), ctx.Request())
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/connectors/{id}", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeSourceConnector(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").PATCH("/v1/knowledge/connectors/{id}", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeSourceConnector(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").DELETE("/v1/knowledge/connectors/{id}", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeSourceConnector(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").POST("/v1/knowledge/connectors/{id}/sync", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeSourceConnectorSync(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/connectors/{id}/runs", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeSourceConnectorRuns(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/connectors/{id}/items", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeSourceConnectorItems(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").PUT("/v1/knowledge/connectors/{id}/credential", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeSourceConnectorCredential(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").GET("/v1/knowledge/connectors/{id}/credential", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeSourceConnectorCredential(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
		srv.Route("/").DELETE("/v1/knowledge/connectors/{id}/credential", func(ctx kratoshttp.Context) error {
			knowledgeSvc.ServeSourceConnectorCredential(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
			return nil
		})
	}
	if a2aPublic != nil {
		auth.RegisterNoAuthPathPrefix(a2atrpc.PublicPathPrefix)
		srv.HandlePrefix(a2atrpc.PublicPathPrefix, a2aPublic)
	}
	// Ecosystem preset admin routes: load/unload/status for industry presets.
	if ecosystemPresetSvc != nil {
		srv.Route("/").POST("/api/v1/admin/ecosystem/preset/load", ecosystemPresetSvc.HandleLoad())
		srv.Route("/").POST("/api/v1/admin/ecosystem/preset/unload", ecosystemPresetSvc.HandleUnload())
		srv.Route("/").GET("/api/v1/admin/ecosystem/preset/status", ecosystemPresetSvc.HandleStatus())
	}
	// M81 config-asset graph (design §6): handwritten JSON admin API. Registered
	// before the twinOpenAPI /api/v1 prefix so exact paths win; JWT-protected
	// (not in noAuthPaths), admin role enforced inside the handlers.
	if configGraphSvc != nil {
		srv.Route("/").POST("/api/v1/config-graph/rebuild", func(ctx kratoshttp.Context) error {
			configGraphSvc.ServeRebuild(ctx.Response(), ctx.Request())
			return nil
		})
		srv.Route("/").GET("/api/v1/config-graph/status", func(ctx kratoshttp.Context) error {
			configGraphSvc.ServeStatus(ctx.Response(), ctx.Request())
			return nil
		})
		srv.Route("/").GET("/api/v1/config-graph/nodes", func(ctx kratoshttp.Context) error {
			configGraphSvc.ServeNodes(ctx.Response(), ctx.Request())
			return nil
		})
		// P1 查询端点（design §5/§6）：{type}/{ref} 双解（ref_id 或 node_key）。
		srv.Route("/").GET("/api/v1/config-graph/nodes/{type}/{ref}/impact", func(ctx kratoshttp.Context) error {
			configGraphSvc.ServeImpact(ctx.Response(), ctx.Request(), ctx.Vars().Get("type"), ctx.Vars().Get("ref"))
			return nil
		})
		srv.Route("/").GET("/api/v1/config-graph/nodes/{type}/{ref}/dependencies", func(ctx kratoshttp.Context) error {
			configGraphSvc.ServeDependencies(ctx.Response(), ctx.Request(), ctx.Vars().Get("type"), ctx.Vars().Get("ref"))
			return nil
		})
		srv.Route("/").GET("/api/v1/config-graph/nodes/{type}/{ref}/edges", func(ctx kratoshttp.Context) error {
			configGraphSvc.ServeNodeEdges(ctx.Response(), ctx.Request(), ctx.Vars().Get("type"), ctx.Vars().Get("ref"))
			return nil
		})
		srv.Route("/").GET("/api/v1/config-graph/health", func(ctx kratoshttp.Context) error {
			configGraphSvc.ServeHealth(ctx.Response(), ctx.Request())
			return nil
		})
	}
	// 79-runtime-governance R8: doctor API。同 config-graph 先例——注册在
	// twinOpenAPI /api/v1 前缀之前，JWT 保护 + handler 内 admin 校验。
	if diagnosticsSvc != nil {
		srv.Route("/").GET("/api/v1/admin/diagnostics", func(ctx kratoshttp.Context) error {
			diagnosticsSvc.ServeDiagnostics(ctx.Response(), ctx.Request())
			return nil
		})
		// audit.py 服务侧单源取数口（复算下线，design §9.1 ADR C2）。
		srv.Route("/").GET("/api/v1/admin/tool-assembly/reconcile", func(ctx kratoshttp.Context) error {
			diagnosticsSvc.ServeToolAssemblyReconcile(ctx.Response(), ctx.Request())
			return nil
		})
	}
	// Compat server adapter routes. Each service lazily initializes its
	// underlying framework server on the first request via Handler(ctx).
	if aguiCompat != nil && aguiCompat.Enabled() {
		srv.HandlePrefix(aguiCompat.Path(), lazyCompatHandler(aguiCompat))
	}
	if openaiSession != nil && openaiSession.Enabled() {
		srv.Handle(openaiSession.Path(), lazyCompatHandler(openaiSession))
	}
	if a2aExtension != nil && a2aExtension.Enabled() {
		srv.HandlePrefix(a2aExtension.Path(), lazyCompatHandler(a2aExtension))
	}
	// TwinOpenAPI 门面（twinmonitor 机器对接）：自校验 Bearer token
	// （ARANEA_TWINOPENAPI_TOKEN），门面子树注册为 noAuth 以跳过 JWT 过滤器。
	// 注意：/api/v1/admin/* 不在豁免清单内，仍走 JWT 保护；且 mux 按注册
	// 次序匹配，上方 admin 精确路由优先于此前缀。
	if twinOpenAPI != nil && twinOpenAPI.Enabled() {
		auth.RegisterNoAuthPath("/api/v1/health")
		auth.RegisterNoAuthPathPrefix("/api/v1/agents")
		auth.RegisterNoAuthPathPrefix("/api/v1/graphs")
		auth.RegisterNoAuthPathPrefix("/api/v1/runs")
		auth.RegisterNoAuthPathPrefix("/api/v1/memory/")
		auth.RegisterNoAuthPathPrefix("/api/v1/quota/")
		auth.RegisterNoAuthPathPrefix("/api/v1/metrics/")
		srv.HandlePrefix(twinOpenAPI.Path(), lazyCompatHandler(twinOpenAPI))
	}
}

// compatHandler is the minimal interface satisfied by all three compat
// service wrappers (AGUICompatService, OpenAISessionCompatService,
// A2AExtensionCompatService). It allows lazyCompatHandler to wrap any of
// them uniformly.
type compatHandler interface {
	Handler(ctx context.Context) (nethttp.Handler, error)
}

// lazyCompatHandler returns an http.Handler that lazily resolves the
// underlying framework handler on the first request. This preserves the
// double-check locking lazy-init pattern used by the compat services.
func lazyCompatHandler(svc compatHandler) nethttp.Handler {
	return nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		h, err := svc.Handler(r.Context())
		if err != nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(nethttp.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"code":500,"reason":"COMPAT_INIT","message":"failed to initialize compat server"}`))
			return
		}
		if h == nil {
			w.WriteHeader(nethttp.StatusServiceUnavailable)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func registerInfrastructureRoutes(srv *kratoshttp.Server, readiness ReadinessProbe) {
	srv.Route("/").GET("/healthz", func(ctx kratoshttp.Context) error {
		return serveHealthz(ctx, readiness, defaultHealthChecker)
	})
	srv.Route("/").GET("/metrics", func(ctx kratoshttp.Context) error {
		promhttp.Handler().ServeHTTP(ctx.Response(), ctx.Request())
		return nil
	})
}

// utf8ResponseEncoder wraps Kratos DefaultResponseEncoder to ensure
// Content-Type includes charset=utf-8. Without this, Kratos sets
// "application/json" without charset, which can cause Windows HTTP clients
// to misinterpret UTF-8 bytes as GBK/GB2312, rendering Chinese as "????".
//
// *httpbody.HttpBody 直通（E 阶段 K-3 ics 订阅等原始字节端点）：kratos
// v2.9.2 的 DefaultResponseEncoder 也不特判 HttpBody，缺省会被 codec
// JSON/base64 包裹，日历客户端无法消费；此处按其声明 Content-Type 原样写出。
func utf8ResponseEncoder(w nethttp.ResponseWriter, r *nethttp.Request, v interface{}) error {
	if hb, ok := v.(*httpbody.HttpBody); ok {
		if hb.ContentType != "" {
			w.Header().Set("Content-Type", hb.ContentType)
		}
		_, err := w.Write(hb.Data)
		return err
	}
	codec, _ := kratoshttp.CodecForRequest(r, "Accept")
	data, err := codec.Marshal(v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", contentTypeWithCharset(codec.Name()))
	_, err = w.Write(data)
	return err
}

// utf8ErrorEncoder wraps Kratos DefaultErrorEncoder to ensure
// Content-Type includes charset=utf-8 in error responses.
func utf8ErrorEncoder(w nethttp.ResponseWriter, r *nethttp.Request, err error) {
	se := errors.FromError(err)
	codec, _ := kratoshttp.CodecForRequest(r, "Accept")
	body, marshalErr := codec.Marshal(se)
	if marshalErr != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(nethttp.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"code":500,"reason":"CODEC","message":"internal marshal error"}`))
		return
	}
	w.Header().Set("Content-Type", contentTypeWithCharset(codec.Name()))
	w.WriteHeader(int(se.Code))
	_, _ = w.Write(body)
}

// contentTypeWithCharset returns "application/<subtype>; charset=utf-8"
// for known text-based subtypes, or "application/<subtype>" otherwise.
func contentTypeWithCharset(subtype string) string {
	base := "application/" + subtype
	switch subtype {
	case "json", "xml", "x-www-form-urlencoded":
		return base + "; charset=utf-8"
	default:
		return base
	}
}

// registerCompatibilityRedirects adds HTTP 307 redirects from legacy
// /v1/taxonomy/* paths to /v1/organization/* so that old client code
// is transparently forwarded to the new API. These are registered after
// proto services so the actual taxonomy handlers take priority when
// clients still call the old endpoints directly.
func registerCompatibilityRedirects(srv *kratoshttp.Server) {
	redirects := map[string]string{
		"/v1/taxonomy/legacy/list": "/v1/organization",
		"/v1/taxonomy/legacy/tree": "/v1/organization/tree",
	}
	for from, to := range redirects {
		srv.Route("/").GET(from, func(ctx kratoshttp.Context) error {
			ctx.Response().Header().Set("Location", to)
			ctx.Response().WriteHeader(nethttp.StatusTemporaryRedirect)
			return nil
		})
	}
}

// readinessFilter returns an HTTP filter that rejects all requests except
// infrastructure routes (/healthz, /metrics) when the server is not ready.
// This allows the HTTP server to start listening immediately while P1
// migrations run in the background, so /healthz can properly report
// "starting" (503) instead of the connection being refused entirely.

// Allow infrastructure routes through so /healthz reports accurate status.

// Reject everything else with 503.
