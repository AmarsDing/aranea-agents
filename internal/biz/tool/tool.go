package tool

import (
	"context"
	"strings"
	"time"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
)

// Tool key constants (mirrored from biz for subpackage independence).
const (
	ToolKeyMCPToolSet       = "mcp_tool_set"
	ToolKeyMCPBroker        = "mcp_broker"
	ToolKeyKnowledgeSearch  = "knowledge_search"
	ToolKeyKnowledgeReflect = "knowledge_reflect"
	ToolKeyKnowledgeWrite   = "knowledge_write"
	ToolKeyWebResearch      = "web_research"
	ToolKeyKanban           = "kanban"
	ToolKeyCallAgent        = "call_agent"
	// ToolKeyCredential 是 E 阶段凭据执行工具集授权键（credential_login_execute /
	// credential_token_issue 两动词同闸）。默认关/高风险/需确认（种子），另受
	// ARANEA_CREDENTIAL_TOOLS 环境闸与高敏站点清单裁决。
	ToolKeyCredential = "credential"
	// ToolKeyCalendar 是 E 阶段 W1c 日程工具集授权键（calendar_list /
	// calendar_create_draft 两动词同闸）。草案由审批中心收口，故种子不设
	// reqConfirm；默认关，按 agent 授予。
	ToolKeyCalendar = "calendar"
	// ToolKeyMail 是 E 阶段 W1d 邮件只读工具集授权键（mail_list / mail_read /
	// mail_search 三动词同闸）。只读低风险，种子 enabled=true 默认开（需求
	// 文档 §1.3「agent 触达」）。
	ToolKeyMail = "mail"
	// ToolKeyMailTask 是邮件转任务动词授权键（mail_to_task，中风险——建个人
	// 任务+回写 task_ref，幂等）。种子 enabled=false，按 agent 授予。
	ToolKeyMailTask = "mail_task"
	// ToolKeyOfficeTask 是工作台个人任务工具集授权键（office_task_list /
	// office_task_create / office_task_update 三动词同闸）。身份从会话解析，属主隔离在服务端。
	ToolKeyOfficeTask = "office_task"
)

// Tool is capability catalog row + aggregates.
type Tool struct {
	ID                   string
	Key                  string
	DisplayName          string
	Description          string
	Category             string
	Source               string
	RiskLevel            string
	Enabled              bool
	Readonly             bool
	RequiresConfirmation bool
	SupportsStreaming    bool
	SupportsConcurrency  bool
	ParametersSchemaJSON string
	ResultSchemaJSON     string
	ConfigSchemaJSON     string
	ConfigJSON           string
	DefaultConfigJSON    string
	MetadataJSON         string
	RuntimeStatus        string
	RuntimeKind          string
	InvokeCount          int
	InvokeCount24h       int
	SuccessCount         int
	FailureCount         int
	BlockedCount         int
	AgentOverrideCount   int
	// RepairedCount/InvalidCount aggregate the repair-guard markers in
	// tool_invocations.metadata_json over the same stats window:
	// RepairedCount = model-emitted args were malformed but salvageable;
	// InvalidCount = malformed and unrepairable. The args first-pass rate
	// (模型对 schema 的一次性理解准确度) is 1 - (repaired+invalid)/InvokeCount.
	RepairedCount int
	InvalidCount  int
	AvgDurationMS *float64
	P95DurationMS float64
	LastInvokedAt string
	LastStatus    string
	CreatedAt     string
	UpdatedAt     string
	DeletedAt     string
	Permissions   ToolPermissions
	// WorkspaceID is the owning workspace ID for tenant isolation (P2-B).
	// empty = shared/legacy (visible to all workspaces, e.g., system builtins);
	// non-empty = tenant-private (visible only to owning workspace).
	WorkspaceID string
}

type ToolPermissions struct {
	CanManage bool
}

type ToolUpsertInput struct {
	ID                   string
	Key                  string
	DisplayName          string
	Description          string
	Category             string
	Source               string
	RiskLevel            string
	Enabled              bool
	Readonly             bool
	RequiresConfirmation bool
	SupportsStreaming    bool
	SupportsConcurrency  bool
	ParametersSchemaJSON string
	ResultSchemaJSON     string
	ConfigSchemaJSON     string
	ConfigJSON           string
	DefaultConfigJSON    string
	MetadataJSON         string
	// WorkspaceID is set by the service layer based on caller context (P2-B).
	// empty = shared/system builtin; non-empty = tenant-private.
	WorkspaceID string
}

type ToolListQuery struct {
	Search    string
	Category  string
	Source    string
	RiskLevel string
	Enabled   string
	Sort      string
	Limit     int
	Offset    int
	// Abnormal=true 仅返回最近一次调用以 error/blocked 收尾的工具（「仅看异常」筛选）。
	Abnormal bool
	// WorkspaceID filters by tenant visibility (P2-B).
	// empty = system caller (see all); non-empty = tenant caller
	// (see shared with workspace_id="" + own with workspace_id==WorkspaceID).
	WorkspaceID string
}

type ToolListResult struct {
	Items   []Tool
	Total   int
	Limit   int
	Offset  int
	Summary ToolSummary
}

type ToolSummary struct {
	TotalTools      int
	EnabledTools    int
	HighRiskEnabled int
	Calls24h        int
	FailureRate24h  float64
	Categories      []string // 可见范围内出现过的分类（不受列表筛选影响），给分类下拉用
	UsedTools7d     int      // 近 7 天至少被调用过一次的工具数
}

type ToolInvocation struct {
	ID               string
	RequestID        string
	InvocationID     string
	ToolID           string
	ToolKey          string
	ToolDisplayName  string
	AgentID          string
	AgentKey         string
	AgentDisplayName string
	SessionID        string
	MessageID        string
	UserID           string
	Source           string
	Status           string
	StartedAt        string
	EndedAt          string
	DurationMS       int
	InputPreview     string
	InputHash        string
	OutputPreview    string
	OutputHash       string
	ErrorCode        string
	ErrorMessage     string
	RedactionApplied bool
	Streaming        bool
	ChunkCount       int
	MetadataJSON     string
	CreatedAt        string
}

type ToolInvocationWrite struct {
	ToolKey   string
	AgentID   string
	AgentKey  string
	SessionID string
	UserID    string
	// WorkspaceID：租户归属（A2）。写入方留空时 data 层自 agents 表按
	// AgentID 派生；KPI 24h 聚合按此过滤，empty = 宿主缺失行（仅系统视图可见）。
	WorkspaceID   string
	Status        string
	DurationMS    int
	StartedAt     string
	EndedAt       string
	InputPreview  string
	InputHash     string
	OutputPreview string
	OutputHash    string
	ErrorCode     string
	ErrorMessage  string
	Source        string
	ToolCallID    string
	Streaming     bool
	ChunkCount    int
	// ArgsRepaired：模型产出的参数 JSON 经 repair guard 修复后才可解析
	// （29-token 工具质量度量：repaired 率高 = 该工具 schema 在诱导坏参数）。
	ArgsRepaired bool
	// ArgsInvalid：参数 JSON 非法且 repair guard 无法修复（透传后工具层报错）。
	ArgsInvalid bool
	// ParamsJSON 是脱敏后的完整调用参数（recorder 经 preview.RedactAndTruncate
	// 生成），供 tool_invocation_params 旁车写入；repo.RecordToolInvocation
	// 本身不消费本字段。
	ParamsJSON string
}

type ToolInvocationParam struct {
	ID               string
	InvocationID     string
	ToolKey          string
	ParamsJSON       string
	RedactionApplied bool
	CreatedAt        string
}

// ToolInvocationParamWrite is the write model for tool_invocation_params.
// One row per invocation_id (upsert semantics at the data layer).
type ToolInvocationParamWrite struct {
	InvocationID     string
	ToolKey          string
	ParamsJSON       string
	RedactionApplied bool
}

type ToolAgentOverride struct {
	ID      string
	ToolID  string
	ToolKey string
	AgentID string
	// Enabled 为遗留列：运行时启停判定只读 Mode（见 applyOverrideToEffectiveItem），
	// 本字段不参与判定，写入时恒置 true 归一化存储。
	Enabled              bool
	Mode                 string
	ConfigOverrideJSON   string
	RequiresConfirmation bool
	CreatedAt            string
	UpdatedAt            string
}

type ToolAgentOverrideInput struct {
	ToolKey              string
	AgentID              string
	Enabled              bool
	Mode                 string
	ConfigOverrideJSON   string
	RequiresConfirmation bool
}

type ToolRunQuery struct {
	ToolKey   string
	AgentID   string
	SessionID string
	Status    string
	From      string
	To        string
	HasError  *bool
	Limit     int
	Offset    int
	// WorkspaceID scopes results to a tenant (P2-B). empty = system caller
	// (see all); non-empty = tenant caller (only rows whose owning session or
	// agent belongs to the workspace; unattributed system rows stay hidden).
	WorkspaceID string
}

type ToolRunResult struct {
	Items  []ToolInvocation
	Total  int
	Limit  int
	Offset int
}

type ToolInvocationAuditWrite struct {
	InvocationID  string
	ToolKey       string
	AgentID       string
	UserID        string
	SessionID     string
	Action        string
	ResultSummary string
	Status        string
	Source        string
}

type ToolInvocationAudit struct {
	ID            string
	InvocationID  string
	ToolKey       string
	AgentID       string
	UserID        string
	SessionID     string
	Action        string
	ResultSummary string
	Status        string
	Source        string
	CreatedAt     string
}

type ToolAuditQuery struct {
	ToolKey   string
	AgentID   string
	UserID    string
	SessionID string
	Status    string
	From      string
	To        string
	Limit     int
	Offset    int
	// WorkspaceID scopes results to a tenant (P2-B). Same semantics as
	// ToolRunQuery.WorkspaceID.
	WorkspaceID string
}

type ToolAuditResult struct {
	Items  []ToolInvocationAudit
	Total  int
	Limit  int
	Offset int
}

// ToolCatalogEntry is the lightweight build-time catalog row for a tool. It
// carries only the columns needed for runtime-config merging and the
// confirmation gate, so the backing query stays a cheap indexed lookup
// without the invocation-aggregation joins used by SearchTools/GetTool.
type ToolCatalogEntry struct {
	Key                  string
	ConfigJSON           string
	DefaultConfigJSON    string
	RequiresConfirmation bool
	// MetadataJSON carries tool metadata (e.g. result-cache policy). Used by
	// the agent cache hooks, which must stay on this cheap indexed lookup
	// instead of GetTool's aggregation query on every invocation.
	MetadataJSON string
}

// Stability:stable
type ToolReader interface {
	SearchTools(ctx context.Context, q ToolListQuery) (ToolListResult, error)
	GetTool(ctx context.Context, idOrKey string) (Tool, error)
	// ListToolCatalogEntries batch-loads lightweight catalog rows for the
	// given tool keys in a single query, replacing per-key GetTool loops at
	// agent-build time. Soft-deleted and unknown keys are simply absent.
	ListToolCatalogEntries(ctx context.Context, keys []string) ([]ToolCatalogEntry, error)
}

// EffectiveToolsCatalogLister is an OPTIONAL lean-catalog capability of the
// tool registry repo (P3-1, 2026-10-19): a single full-scan list query without
// SearchTools' COUNT/SUMMARY/stats aggregates, which the runtime effective
// computation never consumes (buildAgentEffectiveTools reads only Items).
// Consumers type-assert for it and fall back to SearchTools when absent
// (legacy test fakes), so it is deliberately NOT part of ToolReader.
// Stability:evolving
type EffectiveToolsCatalogLister interface {
	ListAllToolsForEffective(ctx context.Context) ([]Tool, error)
}

// Stability:stable
type ToolWriter interface {
	CreateTool(ctx context.Context, in ToolUpsertInput) (Tool, error)
	UpdateTool(ctx context.Context, idOrKey string, in ToolUpsertInput) (Tool, error)
	DeleteTool(ctx context.Context, idOrKey string) error
	UpdateToolEnabled(ctx context.Context, idOrKey string, enabled bool) (Tool, error)
	UpdateToolConfig(ctx context.Context, idOrKey string, configJSON string) (Tool, error)
}

// Stability:stable
type ToolInvocationReader interface {
	SearchToolInvocations(ctx context.Context, q ToolRunQuery) (ToolRunResult, error)
	GetToolInvocationParams(ctx context.Context, invocationID string) (ToolInvocationParam, error)
}

// Stability:stable
type ToolInvocationWriter interface {
	RecordToolInvocation(ctx context.Context, in ToolInvocationWrite) error
	// RecordToolInvocationParams upserts the redacted params row for one
	// invocation (tool_invocation_params); empty InvocationID is a no-op.
	RecordToolInvocationParams(ctx context.Context, in ToolInvocationParamWrite) error
}

// ToolQualityStat 按工具聚合的调用质量指标（29-token 工具质量度量）。
// ArgsFirstPassRate = 1 - (repaired+invalid)/count，衡量模型对 schema 的一次性理解准确度。
type ToolQualityStat struct {
	ToolKey           string
	Count             int
	SuccessCount      int
	FailureCount      int
	RepairedCount     int
	InvalidCount      int
	AvgDurationMs     int
	SuccessRate       float64
	ArgsFirstPassRate float64
}

// Stability:evolving
type ToolQualityStatsReader interface {
	// GetToolQualityStats 按工具聚合 since 之后的调用质量；agentID 为空表示全部 agent。
	GetToolQualityStats(ctx context.Context, agentID string, since time.Time) ([]ToolQualityStat, error)
}

// Stability:stable
type ToolAuditRepo interface {
	RecordToolInvocationAudit(ctx context.Context, in ToolInvocationAuditWrite) error
	SearchToolInvocationAudits(ctx context.Context, q ToolAuditQuery) (ToolAuditResult, error)
	PurgeToolInvocationAuditsBefore(ctx context.Context, cutoffRFC3339 string) (int64, error)
}

// Stability:stable
type ToolOverrideReader interface {
	ListToolAgentOverrides(ctx context.Context, toolKey string) ([]ToolAgentOverride, error)
	ListToolAgentOverridesByAgent(ctx context.Context, agentID string) ([]ToolAgentOverride, error)
}

// Stability:stable
type ToolOverrideWriter interface {
	UpsertToolAgentOverride(ctx context.Context, in ToolAgentOverrideInput, toolID string) (ToolAgentOverride, error)
	DeleteToolAgentOverride(ctx context.Context, toolKey string, agentID string) error
}

type ToolSyncer interface {
	SyncBuiltinTools(ctx context.Context) error
}

// Stability:stable
type ToolRegistryReader interface {
	ToolReader
	ToolOverrideReader
}

// Stability:stable
type ToolRepo interface {
	ToolReader
	ToolWriter
	ToolInvocationReader
	ToolInvocationWriter
	ToolAuditRepo
	ToolOverrideReader
	ToolOverrideWriter
	ToolSyncer
}

// SettingRepo provides read access to system settings needed by tool usecase.
// Stability:stable
type SettingRepo interface {
	GetWebResearch(ctx context.Context) (WebResearchSetting, error)
}

// WebResearchSetting mirrors biz.WebResearchSetting for tool subpackage independence.
type WebResearchSetting struct {
	Provider    string
	APIKey      string
	HasAPIKey   bool
	MaxResults  int
	FetchTop    int
	SearchDepth string
	TimeoutSec  int
	HTTPProxy   string
}

type ToolUsecase struct {
	repo          ToolRepo
	sys           SettingRepo
	tester        ToolTester
	webResChecker WebResearchReadinessChecker
	grants        ToolGrantStore
	paramRules    ToolParamRuleStore
	// approvalPolicies 是 P0-5 审批工程化会话/Agent 姿态仓（批 C 接线，
	// 2026-10-22）：nil → approval policy gate 不注册、管理面读写报
	// apierror.Internal——零行为变更兜底（CLI/未装配 PG 部署形态）。
	approvalPolicies ApprovalPolicyStore
	lg               loggateway.Logger
}

type ToolUsecaseOption func(*ToolUsecase)

func WithToolTester(tester ToolTester) ToolUsecaseOption {
	return func(u *ToolUsecase) { u.tester = tester }
}

func WithWebResearchChecker(checker WebResearchReadinessChecker) ToolUsecaseOption {
	return func(u *ToolUsecase) { u.webResChecker = checker }
}

// WithApprovalPolicyStore 装配审批策略仓（P0-5 批 C option 模式，不动既有
// 函数签名）。实现后 agent 侧 approval policy gate（p3，paramRuleGate 之后）
// 才注册——ApprovalPolicyStore 方法的 receiver 形态使 *ToolUsecase 自动满足
// biztool.ApprovalPolicyReader 供 CompositeApprovalPolicyLookup 复用。
func WithApprovalPolicyStore(store ApprovalPolicyStore) ToolUsecaseOption {
	return func(u *ToolUsecase) { u.approvalPolicies = store }
}

func NewToolUsecase(repo ToolRepo, sys SettingRepo, lg loggateway.Logger, opts ...ToolUsecaseOption) *ToolUsecase {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	uc := &ToolUsecase{repo: repo, sys: sys, lg: lg}
	for _, opt := range opts {
		opt(uc)
	}
	return uc
}

func (u *ToolUsecase) ListTools(ctx context.Context, q ToolListQuery) (ToolListResult, error) {
	if q.Limit <= 0 {
		q.Limit = 20
	}
	if q.Limit > 100 {
		q.Limit = 100
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	result, err := u.repo.SearchTools(ctx, q)
	if err != nil {
		return ToolListResult{}, err
	}
	result.Items = enrichToolList(result.Items, LoadWebResearchPlatform(ctx, u.sys, u.lg), CheckerToReadinessFunc(u.webResChecker))
	return result, nil
}

func (u *ToolUsecase) GetTool(ctx context.Context, id string) (Tool, error) {
	if strings.TrimSpace(id) == "" {
		return Tool{}, apierror.BadRequest("TOOL", "id is required")
	}
	t, err := u.repo.GetTool(ctx, id)
	if err != nil {
		return Tool{}, err
	}
	EnrichToolRuntimeFieldsWithPlatform(&t, LoadWebResearchPlatform(ctx, u.sys, u.lg), CheckerToReadinessFunc(u.webResChecker))
	return t, nil
}

// ListToolCatalogEntries batch-loads lightweight catalog rows for the given
// tool keys (trimmed + deduped). Empty input short-circuits without a query.
// Unlike GetTool it skips platform enrichment — the catalog row carries no
// runtime fields that enrichment would populate.
func (u *ToolUsecase) ListToolCatalogEntries(ctx context.Context, keys []string) ([]ToolCatalogEntry, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(keys))
	normalized := make([]string, 0, len(keys))
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		normalized = append(normalized, k)
	}
	if len(normalized) == 0 {
		return nil, nil
	}
	return u.repo.ListToolCatalogEntries(ctx, normalized)
}

func (u *ToolUsecase) Create(ctx context.Context, in ToolUpsertInput) (Tool, error) {
	if err := validateToolUpsert(in); err != nil {
		return Tool{}, err
	}
	t, err := u.repo.CreateTool(ctx, in)
	if err != nil {
		return Tool{}, err
	}
	EnrichToolRuntimeFieldsWithPlatform(&t, LoadWebResearchPlatform(ctx, u.sys, u.lg), CheckerToReadinessFunc(u.webResChecker))
	return t, nil
}

func (u *ToolUsecase) Update(ctx context.Context, id string, in ToolUpsertInput) (Tool, error) {
	if strings.TrimSpace(id) == "" {
		return Tool{}, apierror.BadRequest("TOOL", "id is required")
	}
	existing, err := u.repo.GetTool(ctx, id)
	if err != nil {
		return Tool{}, err
	}
	if err := assertToolMutable(existing, in); err != nil {
		return Tool{}, err
	}
	// A4: restore masked secrets BEFORE validating schema/SSRF so a redacted
	// secret placeholder neither fails schema constraints nor bypasses post-merge validation.
	in.ConfigJSON = MergeMaskedToolConfig(existing.ConfigJSON, in.ConfigJSON, existing.ConfigSchemaJSON)
	if err := validateToolUpsert(in); err != nil {
		return Tool{}, err
	}
	t, err := u.repo.UpdateTool(ctx, id, in)
	if err != nil {
		return Tool{}, err
	}
	EnrichToolRuntimeFieldsWithPlatform(&t, LoadWebResearchPlatform(ctx, u.sys, u.lg), CheckerToReadinessFunc(u.webResChecker))
	return t, nil
}

func (u *ToolUsecase) Delete(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return apierror.BadRequest("TOOL", "id is required")
	}
	existing, err := u.repo.GetTool(ctx, id)
	if err != nil {
		return err
	}
	if err := assertToolDeletable(existing); err != nil {
		return err
	}
	return u.repo.DeleteTool(ctx, id)
}

// ConfirmIntentValue is the required value for the confirm_intent parameter
// when enabling high/critical risk tools. This ensures the caller explicitly
// acknowledges the risk rather than matching a guessable key.
const ConfirmIntentValue = "I_UNDERSTAND_RISK"

func (u *ToolUsecase) ToggleEnabled(ctx context.Context, id string, enabled bool, confirmIntent ...string) (Tool, error) {
	if strings.TrimSpace(id) == "" {
		return Tool{}, apierror.BadRequest("TOOL", "id is required")
	}
	if enabled {
		t, err := u.repo.GetTool(ctx, id)
		if err != nil {
			return Tool{}, err
		}
		if t.RiskLevel == "high" || t.RiskLevel == "critical" {
			if len(confirmIntent) == 0 || confirmIntent[0] != ConfirmIntentValue {
				return Tool{}, apierror.BadRequest("TOOL", "confirm_intent is required and must be I_UNDERSTAND_RISK for high/critical risk tools")
			}
		}
	}
	return u.repo.UpdateToolEnabled(ctx, id, enabled)
}

func (u *ToolUsecase) UpdateToolConfig(ctx context.Context, id string, configJSON string) (Tool, error) {
	if strings.TrimSpace(id) == "" {
		return Tool{}, apierror.BadRequest("TOOL", "id is required")
	}
	if configJSON == "" {
		configJSON = "{}"
	}
	existing, err := u.repo.GetTool(ctx, id)
	if err != nil {
		return Tool{}, err
	}
	// A4: clients receive redacted configs (RedactToolConfigJSON); a masked
	// value means "keep the stored secret", not a literal overwrite.
	configJSON = MergeMaskedToolConfig(existing.ConfigJSON, configJSON, existing.ConfigSchemaJSON)
	if err := validateToolConfigAgainstSchema(existing.Source, existing.ConfigSchemaJSON, configJSON); err != nil {
		return Tool{}, err
	}
	return u.repo.UpdateToolConfig(ctx, id, configJSON)
}

func (u *ToolUsecase) ListRuns(ctx context.Context, q ToolRunQuery) (ToolRunResult, error) {
	if q.Limit <= 0 {
		q.Limit = 20
	}
	if q.Limit > 100 {
		q.Limit = 100
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return u.repo.SearchToolInvocations(ctx, q)
}

// ListRunsForTool lists invocations for a tool referenced by catalog id or tool_key.
func (u *ToolUsecase) ListRunsForTool(ctx context.Context, toolIDOrKey string, q ToolRunQuery) (ToolRunResult, error) {
	key, err := u.ResolveToolKey(ctx, toolIDOrKey)
	if err != nil {
		return ToolRunResult{}, err
	}
	q.ToolKey = key
	return u.ListRuns(ctx, q)
}

func (u *ToolUsecase) RecordToolInvocationAudit(ctx context.Context, in ToolInvocationAuditWrite) error {
	return u.repo.RecordToolInvocationAudit(ctx, in)
}

func (u *ToolUsecase) ListInvocationAudits(ctx context.Context, q ToolAuditQuery) (ToolAuditResult, error) {
	if q.Limit <= 0 {
		q.Limit = 20
	}
	if q.Limit > 100 {
		q.Limit = 100
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return u.repo.SearchToolInvocationAudits(ctx, q)
}

// ToolAuditRetentionDays is the default audit log retention policy.
const ToolAuditRetentionDays = 90

func (u *ToolUsecase) PurgeOldInvocationAudits(ctx context.Context) (int64, error) {
	cutoff := time.Now().UTC().AddDate(0, 0, -ToolAuditRetentionDays).Format(time.RFC3339)
	return u.repo.PurgeToolInvocationAuditsBefore(ctx, cutoff)
}

func (u *ToolUsecase) SyncBuiltinTools(ctx context.Context) error {
	return u.repo.SyncBuiltinTools(ctx)
}

func (u *ToolUsecase) GetToolInvocationParams(ctx context.Context, invocationID string) (ToolInvocationParam, error) {
	if strings.TrimSpace(invocationID) == "" {
		return ToolInvocationParam{}, apierror.BadRequest("TOOL", "invocation id is required")
	}
	return u.repo.GetToolInvocationParams(ctx, invocationID)
}

func (u *ToolUsecase) ListToolAgentOverrides(ctx context.Context, toolIDOrKey string) ([]ToolAgentOverride, error) {
	key, err := u.ResolveToolKey(ctx, toolIDOrKey)
	if err != nil {
		return nil, err
	}
	return u.repo.ListToolAgentOverrides(ctx, key)
}

func (u *ToolUsecase) ListToolAgentOverridesByAgent(ctx context.Context, agentID string) ([]ToolAgentOverride, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, apierror.BadRequest("TOOL", "agent id is required")
	}
	return u.repo.ListToolAgentOverridesByAgent(ctx, agentID)
}
