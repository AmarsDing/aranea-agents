package agent

import (
	"aranea-agents/internal/tools/browser"
	tooltrpc "aranea-agents/internal/tools/trpc"
	webresearchpkg "aranea-agents/internal/tools/webresearch"
)

// coreShardFP 是 core 分片的指纹投影：core 受限 ToolsetConfig 的全部
// 可序列化字段 + 不可序列化依赖（hook/桥/单例服务）的存在性布尔。
type coreShardFP struct {
	AgentID string // 保守：工作区目录按 agent 解析，core 放弃跨 agent 共享

	Filesystem             bool
	FilesystemDir          string
	ShellExec              bool
	ShellExecDir           string
	ShellExecEnv           map[string]string
	WebFetch               bool
	WebSearch              bool
	WebResearch            bool
	WebResearchCfg         webresearchpkg.Config
	GeminiFetch            bool
	GeminiModel            string
	GoogleSearch           bool
	GoogleAPIKey           string
	GoogleCX               string
	ArxivSearch            bool
	Wikipedia              bool
	Email                  bool
	Todo                   bool
	AwaitReply             bool
	HasAwaitHook           bool
	ClaudeCode             bool
	ClaudeCodeDir          string
	ClaudeCodeReadOnly     bool
	ClaudeCodeMaxFileSize  int64
	ClaudeCodeCommandAllow []string
	// OpenAPISpecs / AgentTools 当前构建路径恒空；保留投影防未来接线漂移
	// （一旦接线，值变化自动反映进指纹）。
	OpenAPISpecs       []tooltrpc.OpenAPISpecConfig
	NumAgentTools      int
	CallAgent          bool
	Kanban             bool
	HasKanbanBridge    bool
	Credential            bool
	HasCredentialVault    bool
	HasCredentialExecutor bool
	Calendar              bool
	HasCalendarService    bool
	Mail                  bool
	MailTask              bool
	OfficeTask            bool
	HasMailService        bool
	ReadDocument          bool
	ReadSpreadsheet       bool
	ReadLints             bool
	DeleteFile            bool
	Datetime              bool
	Message               bool
	HasOutboundRouter     bool
	SubAgent              bool
	HasSubAgentService    bool
	ClientBridge          bool
	HasClientBridgeSvc    bool
	CodingBridge          bool
	HasCodingBridgeSvc    bool
	BrowserEnabled        bool
	Browser               *browser.PlaywrightMCPConfig
	ComputerUse           bool
	HasComputerUseUC      bool
	SandboxFS             bool
	HasSandboxFSStore     bool
	HasBlobReader         bool
	HasSpillStore         bool
}

func coreShardFPFromConfig(agentID string, cfg tooltrpc.ToolsetConfig) coreShardFP {
	return coreShardFP{
		AgentID: agentID,

		Filesystem:             cfg.Filesystem,
		FilesystemDir:          cfg.FilesystemDir,
		ShellExec:              cfg.ShellExec,
		ShellExecDir:           cfg.ShellExecDir,
		ShellExecEnv:           cfg.ShellExecEnv,
		WebFetch:               cfg.WebFetch,
		WebSearch:              cfg.WebSearch,
		WebResearch:            cfg.WebResearch,
		WebResearchCfg:         cfg.WebResearchCfg,
		GeminiFetch:            cfg.GeminiFetch,
		GeminiModel:            cfg.GeminiModel,
		GoogleSearch:           cfg.GoogleSearch,
		GoogleAPIKey:           cfg.GoogleAPIKey,
		GoogleCX:               cfg.GoogleCX,
		ArxivSearch:            cfg.ArxivSearch,
		Wikipedia:              cfg.Wikipedia,
		Email:                  cfg.Email,
		Todo:                   cfg.Todo,
		AwaitReply:             cfg.AwaitReply,
		HasAwaitHook:           cfg.AwaitHook != nil,
		ClaudeCode:             cfg.ClaudeCode,
		ClaudeCodeDir:          cfg.ClaudeCodeDir,
		ClaudeCodeReadOnly:     cfg.ClaudeCodeReadOnly,
		ClaudeCodeMaxFileSize:  cfg.ClaudeCodeMaxFileSize,
		ClaudeCodeCommandAllow: cfg.ClaudeCodeCommandAllow,
		OpenAPISpecs:           cfg.OpenAPISpecs,
		NumAgentTools:          len(cfg.AgentTools),
		CallAgent:              cfg.CallAgent,
		Kanban:                 cfg.Kanban,
		HasKanbanBridge:        cfg.KanbanBridge != nil,
		Credential:             cfg.Credential,
		HasCredentialVault:     cfg.CredentialVault != nil,
		HasCredentialExecutor:  cfg.CredentialExecutor != nil,
		Calendar:               cfg.Calendar,
		HasCalendarService:     cfg.CalendarService != nil,
		Mail:                   cfg.Mail,
		MailTask:               cfg.MailTask,
		OfficeTask:             cfg.OfficeTask,
		HasMailService:         cfg.MailService != nil,
		ReadDocument:           cfg.ReadDocument,
		ReadSpreadsheet:        cfg.ReadSpreadsheet,
		ReadLints:              cfg.ReadLints,
		DeleteFile:             cfg.DeleteFile,
		Datetime:               cfg.Datetime,
		Message:                cfg.Message,
		HasOutboundRouter:      cfg.OutboundRouter != nil,
		SubAgent:               cfg.SubAgent,
		HasSubAgentService:     cfg.SubAgentService != nil,
		ClientBridge:           cfg.ClientBridge,
		HasClientBridgeSvc:     cfg.ClientBridgeSvc != nil,
		CodingBridge:           cfg.CodingBridge,
		HasCodingBridgeSvc:     cfg.CodingBridgeSvc != nil,
		BrowserEnabled:         cfg.BrowserEnabled,
		Browser:                cfg.Browser,
		ComputerUse:            cfg.ComputerUse,
		HasComputerUseUC:       cfg.ComputerUseUC != nil,
		SandboxFS:              cfg.SandboxFS,
		HasSandboxFSStore:      cfg.SandboxFSStore != nil,
		HasBlobReader:          cfg.BlobReader != nil,
		HasSpillStore:          cfg.SpillStore != nil,
	}
}
