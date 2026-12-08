package server

import (
	a2atrpc "aranea-agents/internal/a2a/trpc"
	"aranea-agents/internal/service"
)

// ServiceRegistry bundles all service references to avoid parameter bloat in
// NewHTTPServer / NewGRPCServer constructors. When a new service is added,
// only this struct and the Wire provider need updating — server constructors
// are unaffected.
type ServiceRegistry struct {
	Admin  *service.AdminService
	Avatar *service.AvatarService
	Agents *service.AgentService
	LLM    *service.LlmProviderModelService
	Hook   *service.HookService
	Cron   *service.CronService
	// Credential 是 E 阶段凭据托管服务（/v1/credentials*）。
	Credential         *service.CredentialService
	Plugin             *service.PluginService
	MCPServer          *service.MCPServerService
	Skill              *service.SkillService
	Tool               *service.ToolService
	Session            *service.SessionService
	SessionV2          *service.SessionV2Service
	Channel            *service.ChannelService
	Usage              *service.UsageService
	Monitor            *service.MonitorService
	Memory             *service.MemoryService
	SystemSetting      *service.SystemSettingService
	ModelCatalog       *service.ModelCatalogService
	Teams              *service.TeamService
	Chat               *service.ChatService
	Graph              *service.GraphService
	Artifact           *service.ArtifactService
	Knowledge          *service.KnowledgeService
	Eval               *service.EvaluationService
	A2A                *service.A2AService
	A2APublic          *a2atrpc.EndpointRegistry
	Federation         *service.FederationService
	Ecosystem          *service.EcosystemService
	Gateway            *service.GatewayService
	ChannelIngress     *service.ChannelIngress
	AIRefine           *service.AIRefineService
	Taxonomy           *service.TaxonomyService
	Organization       *service.OrganizationService
	SkillIntel         *service.SkillIntelligenceService
	SkillDedup         *service.SkillDedupService
	Pack               *service.PackService
	SkillEvoSuggestion *service.SkillEvolutionSuggestionService
	// Evolution 是统一进化建议的平台级观测 service（P3 M5 多样性聚合）。
	Evolution       *service.EvolutionService
	SelfImprovement *service.SelfImprovementService
	EcosystemPreset *service.EcosystemPresetService
	// Compat service wrappers: lazily wire trpc-agent-go framework servers.
	AGUICompat    *service.AGUICompatService
	OpenAISession *service.OpenAISessionCompatService
	A2AExtension  *service.A2AExtensionCompatService
	// TwinOpenAPI is the twinmonitor OpenAPI compat facade (/api/v1/*).
	TwinOpenAPI *service.TwinOpenAPICompatService
	// RuntimeProfileService manages per-agent runtime configuration profiles.
	RuntimeProfile *service.RuntimeProfileService
	LearningLoop   *service.LearningLoopService
	// ComputerUse exposes desktop-automation kill/steps/status endpoints (75).
	ComputerUse *service.ComputerUseService
	// AgentBridge exposes coding-agent bridge management endpoints (76).
	AgentBridge *service.AgentBridgeAPI
	// Sandbox exposes the M82 sandbox admin API (read-only list/metrics).
	Sandbox *service.SandboxService
	// DecisionRecord exposes the M80 unified decision query API (Phase 1).
	DecisionRecord *service.DecisionRecordService
	// ConfigGraph exposes the M81 config-asset graph API (P0: rebuild/status/nodes).
	ConfigGraph *service.ConfigGraphService
	// Diagnostics exposes the 79-runtime-governance R8 doctor API
	// (GET /api/v1/admin/diagnostics).
	Diagnostics *service.DiagnosticsService
	// Ceoboard exposes the CEO 驾驶舱 BFF(整合 P2-7;/v1/ceoboard/*)。
	Ceoboard *service.CeoboardService
	// ApprovalCenter 是 E 阶段 W1b 统一审批中心（/v1/approvals*，拍板 A-1/A-4）。
	ApprovalCenter *service.ApprovalCenterService
	// Review 是 E 阶段 W1b MVP 发文审批/商机签收的 proto 收编（/v1/review/*）。
	Review *service.ReviewService
	// OfficeSchedule/OfficeNotify/OfficeApps 是 E 阶段 W1c 办公套件
	// （/v1/office/events*、/v1/office/notifications*、/v1/office/apps*，
	// 需求文档 §2，拍板 K-1..K-5）。
	OfficeSchedule *service.OfficeScheduleService
	OfficeNotify   *service.OfficeNotifyService
	OfficeApps     *service.OfficeAppsService
	// OfficeMail 是 E 阶段 W1d 邮件域（/v1/office/mail/*，需求文档 §1，
	// 拍板 E-1..E-5）。
	OfficeMail *service.OfficeMailService
	// Secops 是 E 阶段 W2a D3 离职处置五步（/v1/secops/offboard/*，需求 §6.3；
	// 脱敏五闸/模型策略等 RPC 随 D6 接入，当前嵌入 Unimplemented 桩）。
	Secops *service.SecopsService
	// GitHubPanel 是 E 阶段 W2c G GitHub 研发情报面板（/v1/github/*，需求 §4；
	// SLA/热榜/手动轮询 RPC 随 V3-V5 纵列接入）。
	GitHubPanel *service.GitHubPanelService
	// Fleet 是 Harness 多任务运行台（/v1/fleet/*，复刻 Orca：worktree + agent 终端
	// + diff 批注 + 编排 + 自动化）。
	Fleet *service.FleetService
	// Board 是看板总览的常驻只读聚合（/v1/ceoboard/org-graph、/v1/ceoboard/company，
	// 不跟驾驶舱运行时开关；03-看板 §14）。
	Board *service.BoardService
}

// NewServiceRegistry assembles all services into a single registry for Wire injection.
// This is the single point of change when a new service is added.
func NewServiceRegistry(
	admin *service.AdminService,
	avatar *service.AvatarService,
	agents *service.AgentService,
	llm *service.LlmProviderModelService,
	hookSvc *service.HookService,
	cronSvc *service.CronService,
	credentialSvc *service.CredentialService,
	pluginSvc *service.PluginService,
	mcpSvc *service.MCPServerService,
	skillSvc *service.SkillService,
	toolSvc *service.ToolService,
	sessionSvc *service.SessionService,
	sessionV2Svc *service.SessionV2Service,
	channelSvc *service.ChannelService,
	usageSvc *service.UsageService,
	monitorSvc *service.MonitorService,
	memorySvc *service.MemoryService,
	systemSettingSvc *service.SystemSettingService,
	modelCatalogSvc *service.ModelCatalogService,
	teams *service.TeamService,
	chatSvc *service.ChatService,
	graphSvc *service.GraphService,
	artifactSvc *service.ArtifactService,
	knowledgeSvc *service.KnowledgeService,
	evalSvc *service.EvaluationService,
	a2aSvc *service.A2AService,
	a2aPublic *a2atrpc.EndpointRegistry,
	federationSvc *service.FederationService,
	ecosystemSvc *service.EcosystemService,
	gatewaySvc *service.GatewayService,
	channelIngress *service.ChannelIngress,
	aiRefine *service.AIRefineService,
	taxonomy *service.TaxonomyService,
	organization *service.OrganizationService,
	skillIntel *service.SkillIntelligenceService,
	skillDedup *service.SkillDedupService,
	packSvc *service.PackService,
	skillEvoSuggestion *service.SkillEvolutionSuggestionService,
	evolution *service.EvolutionService,
	selfImprovement *service.SelfImprovementService,
	ecosystemPresetSvc *service.EcosystemPresetService,
	aguiCompat *service.AGUICompatService,
	openaiSession *service.OpenAISessionCompatService,
	a2aExtension *service.A2AExtensionCompatService,
	twinOpenAPI *service.TwinOpenAPICompatService,
	runtimeProfile *service.RuntimeProfileService,
	learningLoop *service.LearningLoopService,
	computerUse *service.ComputerUseService,
	agentBridge *service.AgentBridgeAPI,
	sandbox *service.SandboxService,
	decisionRecord *service.DecisionRecordService,
	configGraph *service.ConfigGraphService,
	diagnostics *service.DiagnosticsService,
	ceoboard *service.CeoboardService,
	approvalCenter *service.ApprovalCenterService,
	reviewSvc *service.ReviewService,
	officeSchedule *service.OfficeScheduleService,
	officeNotify *service.OfficeNotifyService,
	officeApps *service.OfficeAppsService,
	officeMail *service.OfficeMailService,
	secops *service.SecopsService,
	gitHubPanel *service.GitHubPanelService,
	fleetSvc *service.FleetService,
	boardSvc *service.BoardService,
) *ServiceRegistry {
	// 正在触发的平台告警进统一收件箱（运行与治理审查 P1）。
	// shortcut: 本应在 cmd/admin provideInboxDeps 里注入，2026-11-19 wire 因其他会话在制的 provider 无法重新生成，
	// 先在这里（手写、同时拿得到两个服务的装配点）挂上；下次重新生成 wire 时挪回 provideInboxDeps。
	approvalCenter.RegisterInboxSource(service.NewInboxAlertSource(monitorSvc))
	boardSvc.BindExecutionSources(agentBridge, fleetSvc)
	return &ServiceRegistry{
		Admin:              admin,
		Avatar:             avatar,
		Agents:             agents,
		LLM:                llm,
		Hook:               hookSvc,
		Cron:               cronSvc,
		Credential:         credentialSvc,
		Plugin:             pluginSvc,
		MCPServer:          mcpSvc,
		Skill:              skillSvc,
		Tool:               toolSvc,
		Session:            sessionSvc,
		SessionV2:          sessionV2Svc,
		Channel:            channelSvc,
		Usage:              usageSvc,
		Monitor:            monitorSvc,
		Memory:             memorySvc,
		SystemSetting:      systemSettingSvc,
		ModelCatalog:       modelCatalogSvc,
		Teams:              teams,
		Chat:               chatSvc,
		Graph:              graphSvc,
		Artifact:           artifactSvc,
		Knowledge:          knowledgeSvc,
		Eval:               evalSvc,
		A2A:                a2aSvc,
		A2APublic:          a2aPublic,
		Federation:         federationSvc,
		Ecosystem:          ecosystemSvc,
		Gateway:            gatewaySvc,
		ChannelIngress:     channelIngress,
		AIRefine:           aiRefine,
		Taxonomy:           taxonomy,
		Organization:       organization,
		SkillIntel:         skillIntel,
		SkillDedup:         skillDedup,
		Pack:               packSvc,
		SkillEvoSuggestion: skillEvoSuggestion,
		Evolution:          evolution,
		SelfImprovement:    selfImprovement,
		EcosystemPreset:    ecosystemPresetSvc,
		AGUICompat:         aguiCompat,
		OpenAISession:      openaiSession,
		A2AExtension:       a2aExtension,
		TwinOpenAPI:        twinOpenAPI,
		RuntimeProfile:     runtimeProfile,
		LearningLoop:       learningLoop,
		ComputerUse:        computerUse,
		AgentBridge:        agentBridge,
		Sandbox:            sandbox,
		DecisionRecord:     decisionRecord,
		ConfigGraph:        configGraph,
		Diagnostics:        diagnostics,
		Ceoboard:           ceoboard,
		ApprovalCenter:     approvalCenter,
		Review:             reviewSvc,
		OfficeSchedule:     officeSchedule,
		OfficeNotify:       officeNotify,
		OfficeApps:         officeApps,
		OfficeMail:         officeMail,
		Secops:             secops,
		GitHubPanel:        gitHubPanel,
		Fleet:              fleetSvc,
		Board:              boardSvc,
	}
}
