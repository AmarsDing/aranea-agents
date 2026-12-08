package tools

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/outbound"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/outboundguard"

	"aranea-agents/pkg/apierror"

	mcpdefaults "aranea-agents/internal/mcp"
	mcpconfig "aranea-agents/internal/mcp/config"
	"aranea-agents/internal/tools/browser"
	"aranea-agents/internal/tools/deferred"
	"aranea-agents/internal/tools/mcpobserve"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcagenttool "trpc.group/trpc-go/trpc-agent-go/tool/agent"
	trpcarxivsearch "trpc.group/trpc-go/trpc-agent-go/tool/arxivsearch"
	trpcawaitreply "trpc.group/trpc-go/trpc-agent-go/tool/awaitreply"
	trpcduckduckgo "trpc.group/trpc-go/trpc-agent-go/tool/duckduckgo"
	trpcemail "trpc.group/trpc-go/trpc-agent-go/tool/email"

	"aranea-agents/internal/tools/clientbridge"
	"aranea-agents/internal/tools/codingbridge"
	subagenttool "aranea-agents/internal/tools/subagent"
	workingmemory "aranea-agents/internal/tools/working_memory"
	"aranea-agents/internal/toolspill"

	"aranea-agents/internal/tools/mcptoolset"
	trpcmcp "trpc.group/trpc-go/trpc-agent-go/tool/mcp"
	trpcmcpbroker "trpc.group/trpc-go/trpc-agent-go/tool/mcpbroker"
	trpctodo "trpc.group/trpc-go/trpc-agent-go/tool/todo"
	trpchttpfetch "trpc.group/trpc-go/trpc-agent-go/tool/webfetch/httpfetch"
	trpcwikipedia "trpc.group/trpc-go/trpc-agent-go/tool/wikipedia"
	tmcp "trpc.group/trpc-go/trpc-mcp-go"
)

var (
	registryOnce sync.Once
	registry     []*ToolRegistration
)

// placeholderToolSetFactory is shared by registry entries whose real assembly
// happens in a later phase (AssembledElsewhere=true). Returning nil,nil
// signals assembleFromRegistry to skip the entry silently.
func placeholderToolSetFactory(context.Context) (ToolSet, error) { return nil, nil }

// placeholderToolFactory is the Tool-variant counterpart of
// placeholderToolSetFactory.
func placeholderToolFactory(context.Context) (Tool, error) { return nil, nil }

func Registry() []*ToolRegistration {
	registryOnce.Do(func() {
		registry = []*ToolRegistration{
			{
				Name:        "file",
				Description: "File operation ToolSet (read, write, search, replace, list)",
				Category:    "filesystem",
				Tags:        []string{"filesystem", "read", "write", "search"},
				// Placeholder: actual assembly happens in assembleBuiltinToolsets()
				// which applies FilesystemDir config.
				ToolSetFactory:      placeholderToolSetFactory,
				AssembledElsewhere:  true,
				EnabledByDefault:    true,
				RiskLevel:           "low",
				SupportsConcurrency: true,
				Group:               "file_edit",
				Examples: []ToolUseExample{
					{UserQuery: "read the contents of config.yaml", ToolName: "file", Explanation: "basic file read/write operations"},
					{UserQuery: "search for TODO comments in my project", ToolName: "file", Explanation: "file search within workspace"},
				},
			},
			{
				Name:        "hostexec",
				Description: "Host command execution ToolSet (shell, bash, powershell)",
				Category:    "execution",
				Tags:        []string{"shell", "exec", "command"},
				// Placeholder: actual assembly happens in assembleBuiltinToolsets().
				ToolSetFactory:       placeholderToolSetFactory,
				AssembledElsewhere:   true,
				EnabledByDefault:     false,
				RiskLevel:            "critical",
				RequiresConfirmation: true,
			},
			{
				Name:        "httpfetch",
				Description: "HTTP web page fetch tool",
				Category:    "web",
				Tags:        []string{"web", "fetch", "http"},
				Factory: func(ctx context.Context) (Tool, error) {
					return trpchttpfetch.NewTool(
						trpchttpfetch.WithHTTPClient(outboundguard.NewClient(0)),
					), nil
				},
				EnabledByDefault:    false,
				RiskLevel:           "medium",
				SupportsConcurrency: true,
				Group:               "web_search",
				Examples: []ToolUseExample{
					{UserQuery: "fetch the content of this URL", ToolName: "httpfetch", Explanation: "direct HTTP page retrieval, not a search engine"},
				},
			},
			{
				Name:        "geminifetch",
				Description: "Gemini web fetch tool (Gemini-powered page extraction)",
				Category:    "web",
				Tags:        []string{"web", "fetch", "gemini"},
				// Placeholder: actual assembly happens in assembleSearchTools().
				Factory:             placeholderToolFactory,
				AssembledElsewhere:  true,
				EnabledByDefault:    false,
				RiskLevel:           "medium",
				SupportsConcurrency: true,
			},
			{
				Name:        "duckduckgo",
				Description: "DuckDuckGo web search tool",
				Category:    "search",
				Tags:        []string{"search", "web"},
				Factory: func(ctx context.Context) (Tool, error) {
					// HTML SERP, not Instant Answer: weather/news have no
					// abstract on api.duckduckgo.com, so the default backend
					// returns empty and tells the model it cannot look them up.
					return trpcduckduckgo.NewTool(trpcduckduckgo.WithBackend("html")), nil
				},
				EnabledByDefault:    false,
				RiskLevel:           "medium",
				SupportsConcurrency: true,
				Group:               "web_search",
				Examples: []ToolUseExample{
					{UserQuery: "search the web for recent news about AI", ToolName: "duckduckgo", Explanation: "general web search via DuckDuckGo"},
					{UserQuery: "find information about Go programming language", ToolName: "duckduckgo", Explanation: "broad web search query"},
				},
			},
			{
				Name:        "google_search",
				Description: "Google Custom Search ToolSet",
				Category:    "search",
				Tags:        []string{"search", "web", "google"},
				// Placeholder: actual assembly happens in assembleSearchTools().
				ToolSetFactory:      placeholderToolSetFactory,
				AssembledElsewhere:  true,
				EnabledByDefault:    false,
				RiskLevel:           "medium",
				SupportsConcurrency: true,
				Group:               "web_search",
				Examples: []ToolUseExample{
					{UserQuery: "search Google for latest research papers on transformers", ToolName: "google_search", Explanation: "Google Custom Search with API key"},
				},
			},
			{
				Name:        "arxiv_search",
				Description: "ArXiv paper search ToolSet",
				Category:    "search",
				Tags:        []string{"search", "academic", "paper"},
				ToolSetFactory: func(ctx context.Context) (ToolSet, error) {
					return trpcarxivsearch.NewToolSet()
				},
				EnabledByDefault:    false,
				RiskLevel:           "low",
				SupportsConcurrency: true,
			},
			{
				Name:        "wikipedia",
				Description: "Wikipedia search ToolSet",
				Category:    "search",
				Tags:        []string{"search", "encyclopedia"},
				ToolSetFactory: func(ctx context.Context) (ToolSet, error) {
					return trpcwikipedia.NewToolSet()
				},
				EnabledByDefault:    false,
				RiskLevel:           "low",
				SupportsConcurrency: true,
			},
			{
				Name:        "email",
				Description: "Email sending ToolSet",
				Category:    "communication",
				Tags:        []string{"email", "send", "smtp"},
				ToolSetFactory: func(ctx context.Context) (ToolSet, error) {
					return trpcemail.NewToolSet()
				},
				EnabledByDefault:     false,
				RiskLevel:            "high",
				RequiresConfirmation: true,
			},
			{
				Name:        "message",
				Description: "Send text and optional files through registered channels (outbound messaging)",
				Category:    "communication",
				Tags:        []string{"communication", "outbound", "channel", "message"},
				// Placeholder: actual assembly happens in assembleSessionTools().
				ToolSetFactory:       placeholderToolSetFactory,
				AssembledElsewhere:   true,
				EnabledByDefault:     false,
				RiskLevel:            "high",
				RequiresConfirmation: true,
			},
			{
				Name:        "todo",
				Description: "Todo management tool",
				Category:    "productivity",
				Tags:        []string{"todo", "task", "manage"},
				Factory: func(ctx context.Context) (Tool, error) {
					return trpctodo.New(), nil
				},
				EnabledByDefault: false,
				RiskLevel:        "low",
			},
			{
				Name:        "await_user_reply",
				Description: "Mark agent as waiting for user reply",
				Category:    "interaction",
				Tags:        []string{"interaction", "reply", "await"},
				Factory: func(ctx context.Context) (Tool, error) {
					return trpcawaitreply.New(), nil
				},
				EnabledByDefault: false,
				RiskLevel:        "low",
			},
			{
				Name:        "claudecode",
				Description: "Claude Code ToolSet (bash, edit, read, write, glob, grep, etc.)",
				Category:    "coding",
				Tags:        []string{"coding", "ide", "claude"},
				// Placeholder: actual assembly happens in assembleClaudeCodeToolset()
				// which applies config overrides (base dir, readonly, sandbox, etc.).
				ToolSetFactory:       placeholderToolSetFactory,
				AssembledElsewhere:   true,
				EnabledByDefault:     false,
				RiskLevel:            "critical",
				RequiresConfirmation: true,
				Group:                "file_edit",
				Examples: []ToolUseExample{
					{UserQuery: "edit line 42 in main.go to fix the bug", ToolName: "claudecode", Explanation: "full IDE-like coding toolset with bash, edit, grep"},
				},
			},
			{
				Name:        "openapi",
				Description: "OpenAPI spec ToolSet (dynamic REST API tools from spec)",
				Category:    "integration",
				Tags:        []string{"api", "rest", "openapi"},
				// Placeholder: actual assembly happens in assembleOpenAPIToolsets()
				// from cfg.OpenAPISpecs. Previously this factory returned
				// "openapi requires spec configuration", which assembleFromRegistry
				// surfaces as a fatal Assemble error — enabling "openapi" without a
				// spec then broke the whole Agent build. Degrade instead: enabled
				// without spec assembles nothing (warned in assembleOpenAPIToolsets),
				// consistent with every other config-gated tool (TPM-P2-02).
				ToolSetFactory:     placeholderToolSetFactory,
				AssembledElsewhere: true,
				EnabledByDefault:   false,
				RiskLevel:          "medium",
			},
			{
				Name:             "agent",
				Description:      "Agent-as-Tool: wrap an Agent as a callable Tool for delegation/composition",
				Category:         "composition",
				Tags:             []string{"agent", "delegation", "composition"},
				EnabledByDefault: false,
				RiskLevel:        "medium",
			},
			{
				Name:             "mcp",
				Description:      "MCP ToolSet: connect to MCP servers (stdio/sse/streamable_http) and expose their tools",
				Category:         "integration",
				Tags:             []string{"mcp", "integration", "protocol"},
				EnabledByDefault: false,
				RiskLevel:        "medium",
			},
			{
				Name:             "mcpbroker",
				Description:      "MCP Broker: runtime MCP discovery tools (mcp_list_servers, mcp_list_tools, mcp_inspect_tools, mcp_call)",
				Category:         "integration",
				Tags:             []string{"mcp", "broker", "discovery"},
				EnabledByDefault: false,
				RiskLevel:        "medium",
			},
			{
				Name:             "model_registry_sync",
				Description:      "Model registry sync tools (fetch_model_directory, migrate_provider_bindings, apply_model_directory, sync_provider_logos)",
				Category:         "system",
				Tags:             []string{"model", "registry", "sync", "system"},
				EnabledByDefault: false,
				RiskLevel:        "medium",
			},
			{
				Name:             "subagents_spawn",
				Description:      "Spawn a background subagent for the current session",
				Category:         "composition",
				Tags:             []string{"subagent", "background", "spawn"},
				EnabledByDefault: false,
				RiskLevel:        "medium",
			},
			{
				Name:             "subagents_list",
				Description:      "List background subagents for the current session",
				Category:         "composition",
				Tags:             []string{"subagent", "background", "list"},
				EnabledByDefault: false,
				RiskLevel:        "low",
			},
			{
				Name:             "subagents_get",
				Description:      "Get status and result of a background subagent run",
				Category:         "composition",
				Tags:             []string{"subagent", "background", "get"},
				EnabledByDefault: false,
				RiskLevel:        "low",
			},
			{
				Name:             "subagents_cancel",
				Description:      "Cancel a background subagent run (best-effort)",
				Category:         "composition",
				Tags:             []string{"subagent", "background", "cancel"},
				EnabledByDefault: false,
				RiskLevel:        "medium",
			},
			{
				Name:        "browser",
				Description: "Browser automation tool (navigate, snapshot, screenshot, click, type, etc.) via Playwright MCP",
				Category:    "browser",
				Tags:        []string{"browser", "web", "automation", "playwright"},
				// Placeholder: actual assembly happens in assembleBrowserToolset().
				ToolSetFactory:       placeholderToolSetFactory,
				AssembledElsewhere:   true,
				EnabledByDefault:     false,
				RiskLevel:            "critical",
				RequiresConfirmation: true,
			},
			{
				Name:        "read_document",
				Description: "Read a document from a local path (PDF, DOCX, plain text). Use instead of exec_command to inspect documents.",
				Category:    "media",
				Tags:        []string{"document", "pdf", "docx", "read"},
				// Placeholder: actual assembly happens in assembleBuiltinToolsets().
				Factory:             placeholderToolFactory,
				AssembledElsewhere:  true,
				EnabledByDefault:    true,
				RiskLevel:           "medium",
				SupportsConcurrency: true,
			},
			{
				Name:                "read_lints",
				Description:         "Read compiler/linter diagnostics for edited workspace files (go vet, py_compile, node --check).",
				Category:            "filesystem",
				Tags:                []string{"lint", "diagnostics", "vet"},
				Factory:             placeholderToolFactory,
				AssembledElsewhere:  true,
				EnabledByDefault:    true,
				RiskLevel:           "low",
				SupportsConcurrency: true,
			},
			{
				Name:               "delete_file",
				Description:        "Delete one file inside the workspace. Refuses directories and paths outside the workspace.",
				Category:           "filesystem",
				Tags:               []string{"filesystem", "delete", "write"},
				Factory:            placeholderToolFactory,
				AssembledElsewhere: true,
				EnabledByDefault:   true,
				RiskLevel:          "medium",
			},
			{
				Name:        "read_spreadsheet",
				Description: "Read tabular files (XLSX, CSV). Use instead of exec_command when the user asks for rows, sheets, or table excerpts.",
				Category:    "media",
				Tags:        []string{"spreadsheet", "xlsx", "csv", "read"},
				// Placeholder: actual assembly happens in assembleBuiltinToolsets().
				Factory:             placeholderToolFactory,
				AssembledElsewhere:  true,
				EnabledByDefault:    true,
				RiskLevel:           "medium",
				SupportsConcurrency: true,
			},
			{
				Name:        "read_tool_result",
				Description: "Retrieve the full content of a previously persisted tool result by its blob_id",
				Category:    "system",
				Tags:        []string{"system", "tool-result", "retrieval"},
				// Placeholder: actual assembly happens in assembleBlobAndResultTools().
				Factory:            placeholderToolFactory,
				AssembledElsewhere: true,
				EnabledByDefault:   true,
				RiskLevel:          "low",
				Deferred:           true,
			},
			{
				Name:             "working_memory",
				Description:      "Working memory tools for reading/writing task-scoped fields (read, list, write, patch, delete)",
				Category:         "memory",
				Tags:             []string{"memory", "working-memory", "l1"},
				ToolSetFactory:   func(ctx context.Context) (ToolSet, error) { return workingmemory.ToolSet{}, nil },
				EnabledByDefault: true,
				RiskLevel:        "low",
			},
			{
				Name:        "deliverable",
				Description: "Cross-agent deliverable handoff tools (set_deliverable, get_deliverable) for structured output passing via graph state",
				Category:    "team",
				Tags:        []string{"team", "deliverable", "handoff", "a2a"},
				// Placeholder: the production mount path is the team runtime,
				// which injects contract-aware tools via CustomTools
				// (team/trpc_build.go deliverableToolsForDef). Mounting the
				// uncontracted ToolSet here too would duplicate declaration
				// names (set/get/ack_deliverable) for deliverable-enabled team
				// members, and solo agents have no graph state to merge the
				// tools' StateDelta into — the tools are no-ops outside teams.
				ToolSetFactory:     placeholderToolSetFactory,
				AssembledElsewhere: true,
				EnabledByDefault:   false,
				RiskLevel:          "low",
			},
			{
				Name:        "client",
				Description: "Client tool bridge ToolSet (open_app, open_url) — executes on the user's desktop companion, not the server",
				Category:    "interaction",
				Tags:        []string{"client", "desktop", "companion"},
				// Placeholder: actual assembly happens in assembleSessionTools()
				// which injects the process-wide clientbridge.Bridge singleton.
				ToolSetFactory:       placeholderToolSetFactory,
				AssembledElsewhere:   true,
				EnabledByDefault:     false,
				RiskLevel:            "medium",
				RequiresConfirmation: true,
			},
			{
				Name:        "datetime",
				Description: "Returns current date, time and timezone information",
				Category:    "system",
				Tags:        []string{"system", "datetime", "time"},
				Factory: func(ctx context.Context) (Tool, error) {
					return newDatetimeTool(), nil
				},
				EnabledByDefault: true,
				RiskLevel:        "low",
			},
			{
				Name:        "media",
				Description: "Media generation tools (text-to-image, text-to-video, image-to-video)",
				Category:    "media",
				Tags:        []string{"media", "image", "video", "generation"},
				Factory: func(ctx context.Context) (Tool, error) {
					// Media tools require MediaProvider which is not available in the
					// global tool factory context. They are assembled separately via
					// media.NewGenerateImageTool etc. and injected at the Agent level.
					return nil, nil
				},
				AssembledElsewhere: true,
				EnabledByDefault:   true,
				RiskLevel:          "medium",
			},
		}
	})
	// Return a defensive copy so callers cannot mutate the global registry.
	out := make([]*ToolRegistration, len(registry))
	copy(out, registry)
	return out
}

type AgentToolConfig struct {
	Agent             trpcagent.Agent
	Name              string
	Description       string
	SkipSummarization bool
	StreamInner       bool
	HistoryScope      trpcagenttool.HistoryScope
	ResponseMode      trpcagenttool.ResponseMode
}

type MCPServerConfig struct {
	Name                string
	Transport           string
	ServerURL           string
	Command             string
	Args                []string
	Env                 map[string]string
	Headers             map[string]string
	TimeoutSec          int
	ToolPrefix          string
	DisabledTools       []string
	SessionReconnectMax int
	AllowAdHocHTTP      bool
	AdHocTimeoutSec     int
	// RequireUserCredentials defers auth header resolution to tool-call time
	// via HeaderInjector / MCPBrokerConfig.HeaderInjector (E2E-P1-08).
	RequireUserCredentials bool
	// AuthHeaderName is the configured auth.header_name passthrough so the
	// per-user credential injector targets the same header the static auth
	// path would have used (empty = authorization default).
	AuthHeaderName string
	// HeaderInjector resolves per-request HTTP headers from Invocation context
	// for this named server (MCP ToolSet path). Prefer over build-time Headers
	// when RequireUserCredentials is set.
	HeaderInjector func(ctx context.Context) (map[string]string, error)
	// PlatformHeaderInjector resolves server/tenant-level dynamic auth headers
	// (e.g. OAuth2 client_credentials / refresh_token grants) per HTTP request
	// so pooled/cached MCP ToolSets automatically refresh expired access tokens
	// without breaking connection pooling across users in the same workspace.
	PlatformHeaderInjector func(ctx context.Context) (map[string]string, error)
	// PlatformAuthFingerprint hashes the non-volatile OAuth2 grant config so
	// admin credential edits bust mcpPoolKey/shard fingerprints while routine
	// access-token rotation keeps pooled connections warm.
	PlatformAuthFingerprint string
}

type MCPBrokerConfig struct {
	Servers         []MCPServerConfig
	AllowAdHocHTTP  bool
	AdHocTimeoutSec int
	// HeaderInjector resolves per-request user HTTP headers from Invocation context.
	// Used for RequireUserCredentials MCP servers so user identity is available
	// at tool-call time (not Agent build time). E2E-P1-08.
	HeaderInjector func(ctx context.Context, req *trpcmcpbroker.HeaderInjectRequest) (map[string]string, error)
	// PlatformHeaderInjector resolves per-request platform/tenant OAuth2 headers
	// for named servers without disabling shard caching.
	PlatformHeaderInjector func(ctx context.Context, req *trpcmcpbroker.HeaderInjectRequest) (map[string]string, error)
}

// EffectiveHeaderInjector merges PlatformHeaderInjector and user HeaderInjector
// for MCPBrokerConfig consumers (broker meta-tools and resource tools).
func (c MCPBrokerConfig) EffectiveHeaderInjector() func(ctx context.Context, req *trpcmcpbroker.HeaderInjectRequest) (map[string]string, error) {
	if c.PlatformHeaderInjector == nil {
		return c.HeaderInjector
	}
	if c.HeaderInjector == nil {
		return c.PlatformHeaderInjector
	}
	plat := c.PlatformHeaderInjector
	user := c.HeaderInjector
	return func(ctx context.Context, req *trpcmcpbroker.HeaderInjectRequest) (map[string]string, error) {
		out := make(map[string]string)
		if ph, err := plat(ctx, req); err != nil {
			return nil, err
		} else {
			for k, v := range ph {
				out[k] = v
			}
		}
		if uh, err := user(ctx, req); err != nil {
			return nil, err
		} else {
			for k, v := range uh {
				out[k] = v
			}
		}
		if len(out) == 0 {
			return nil, nil
		}
		return out, nil
	}
}

// ToConnectionConfig is the SINGLE mapping from MCPServerConfig to the framework
// ConnectionConfig. All runtime code paths (buildMCPToolSet, buildMCPBrokerTools)
// must call this instead of constructing mcptoolset.ConnectionConfig manually so
// transport normalization, timeout defaults, and field mapping stay aligned.
// TPM-P1-12.
//
// 返回 vendored mcptoolset.ConnectionConfig（含 Env 扩展）；broker 路径经
// toUpstreamMCPConnectionConfig 收敛为上游类型。
func (c MCPServerConfig) ToConnectionConfig() mcptoolset.ConnectionConfig {
	transport := mcpconfig.NormalizeTransport(c.Transport)
	if transport == "" {
		transport = string(mcpconfig.TransportStdio)
	}
	return mcptoolset.ConnectionConfig{
		Transport: transport,
		ServerURL: strings.TrimSpace(c.ServerURL),
		Headers:   c.Headers,
		Command:   strings.TrimSpace(c.Command),
		Args:      c.Args,
		Env:       c.Env,
		Timeout:   mcpTimeoutDuration(c.TimeoutSec),
	}
}

// toUpstreamMCPConnectionConfig 收敛为上游 tool/mcp 的 ConnectionConfig
// （mcpbroker 路径）。Env 是 vendored 扩展字段，上游无对应——broker 托管的
// stdio 服务器不携带环境变量（broker 实际场景均为 HTTP/SSE 远端服务器）。
// 丢弃不是静默的：buildMCPBrokerTools 在检测到 stdio+Env 非空时打 Warn。
func toUpstreamMCPConnectionConfig(c mcptoolset.ConnectionConfig) trpcmcp.ConnectionConfig {
	return trpcmcp.ConnectionConfig{
		Transport:   c.Transport,
		ServerURL:   c.ServerURL,
		Headers:     c.Headers,
		Command:     c.Command,
		Args:        c.Args,
		Timeout:     c.Timeout,
		Description: c.Description,
		ClientInfo:  c.ClientInfo,
	}
}

// ShellExecConfig holds configuration for shell execution tools.
type ShellExecConfig struct {
	Dir string
	Env map[string]string
}

// SearchConfig holds configuration for search-related tools (geminifetch, google_search).
type SearchConfig struct {
	GeminiModel  string
	GoogleAPIKey string
	GoogleCX     string
}

// ClaudeCodeConfig holds configuration for the claudecode toolset.
type ClaudeCodeConfig struct {
	Dir              string
	ReadOnly         bool
	MaxFileSize      int64
	WebFetch         *WebFetchConfig
	WebSearch        *WebSearchConfig
	CommandAllowList []string
}

// MCPConfig holds configuration for MCP server and broker tools.
type MCPConfig struct {
	Servers []MCPServerConfig
	Broker  *MCPBrokerConfig
	// BrokerFallback is a standby broker config used by P1-2 schema
	// governance: when direct-mode declarations exceed the aggregate budget,
	// assembly drops the direct toolsets and mounts broker tools built from
	// this config. Carries the same HeaderInjector semantics as Broker.
	BrokerFallback *MCPBrokerConfig
}

// SessionConfig holds configuration for session-scoped tools (memory, custom, message, subagent, blob).
type SessionConfig struct {
	MemoryEnabled   bool
	MemoryTools     []Tool
	CustomTools     []Tool
	OutboundRouter  *outbound.Router
	SubAgentService *subagenttool.Service
	BlobReader      biz.ToolResultBlobReader
	// SpillStore 是 P0-2 locator 回读消费口（批 B）；nil → read_tool_result 走
	// blob repo 直接取回（老行为）。
	SpillStore toolspill.Store
	// ClientBridge is the process-wide client tool bridge singleton. Optional:
	// when nil, the "client" ToolSet is skipped even if enabled.
	ClientBridge *clientbridge.Bridge
	// CodingBridge exposes coding agent bridge dispatch/check/cancel tools.
	// Optional: when nil, the "coding" ToolSet is skipped even if enabled
	// (76-coding-agent-bridge).
	CodingBridge codingbridge.BridgeService
}

// AssemblyConfig holds all configuration for tool assembly.
// Sub-configs group related fields to keep the top-level field count within
// the AS-COG-01 limit of 15.
type AssemblyConfig struct {
	EnabledTools  []string
	DeferredTools []string
	FilesystemDir string
	ShellExec     ShellExecConfig
	Search        SearchConfig
	ClaudeCode    ClaudeCodeConfig
	OpenAPISpecs  []OpenAPISpecConfig
	AgentTools    []AgentToolConfig
	MCP           MCPConfig
	Session       SessionConfig
	Browser       *browser.PlaywrightMCPConfig
	// SkipMCPGovernance（P0-2 阶段A）：分片构建时跳过 assembleMCPTools 内的
	// 截断+预算治理——治理是跨 server 总预算决策，分片（每 server 一片）无法
	// 在片内复制，由合并期对直连 toolset 并集统一执行（见 agent 层
	// mergeShardProducts）。false 时行为与现状完全一致。
	SkipMCPGovernance bool
	// SkipPostProcess（P0-2 阶段A）：分片构建时跳过相位 11+ 的横切处理
	// （DedupFlatToolNames / ApplyDisambiguationHints；DeferredTools 由调用方
	// 传 nil 天然跳过；ApplyRuntimeNameAliases 由 trpc.BuildToolsets 侧跳过）。
	// 这些处理会改写/追加 out 切片元素——对跨构建共享的分片产物并发追加
	// 是数据竞争，且别名追加会使共享产物单调膨胀。合并期对并集统一重放
	// 一次，语义与现状单趟完全一致。false 时行为与现状完全一致。
	SkipPostProcess bool
	Lg              loggateway.Logger
}

type OpenAPISpecConfig struct {
	Name     string
	SpecURL  string
	SpecData []byte
}

type WebFetchConfig struct {
	AllowAll         bool
	AllowedDomains   []string
	BlockedDomains   []string
	Timeout          time.Duration
	MaxContentLength int
}

type WebSearchConfig struct {
	Provider string
	BaseURL  string
	APIKey   string
	EngineID string
}

type AssembledToolsets struct {
	ToolSets        []ToolSet
	Tools           []Tool
	DeferredManager *deferred.DeferredToolManager
}

func Assemble(ctx context.Context, cfg AssemblyConfig) (*AssembledToolsets, error) {
	lg := cfg.Lg
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	started := time.Now()
	lg.Info("tools.Assemble started",
		loggateway.StepID("tool.assemble.start"),
		loggateway.Int("enabled_tools", len(cfg.EnabledTools)),
		loggateway.Int("deferred_tools", len(cfg.DeferredTools)),
	)
	if err := ValidateRuntimeAliasesAgainstPolicy(); err != nil {
		return nil, apierror.Internal(apierror.DomainTool, "alias validation: "+err.Error())
	}

	enabled := make(map[string]bool, len(cfg.EnabledTools))
	for _, name := range cfg.EnabledTools {
		enabled[name] = true
	}
	deferredSet := make(map[string]bool, len(cfg.DeferredTools))
	for _, name := range cfg.DeferredTools {
		deferredSet[name] = true
		// WP-4 修复：不再从 enabled 中删除延迟工具。
		// 所有工具在装配阶段完全创建并装饰，延迟工具通过
		// DeferredCallableTool 包装 + ToolFilter 隐藏。
	}

	ac := &assembleContext{
		ctx:         ctx,
		cfg:         cfg,
		out:         &AssembledToolsets{},
		enabled:     enabled,
		deferredSet: deferredSet,
		lg:          lg,
	}

	// Phase 1: registry factories
	if err := ac.assembleFromRegistry(); err != nil {
		ac.closeAll()
		return nil, err
	}
	// Phase 2: builtin toolsets (file, hostexec, document, spreadsheet)
	if err := ac.assembleBuiltinToolsets(); err != nil {
		ac.closeAll()
		return nil, err
	}
	// Phase 3: search tools (geminifetch, google_search)
	if err := ac.assembleSearchTools(); err != nil {
		ac.closeAll()
		return nil, err
	}
	// Phase 4: claudecode with sandbox
	if err := ac.assembleClaudeCodeToolset(); err != nil {
		ac.closeAll()
		return nil, err
	}
	// Phase 5: OpenAPI toolsets
	if err := ac.assembleOpenAPIToolsets(); err != nil {
		ac.closeAll()
		return nil, err
	}
	// Phase 6: agent-as-tool
	ac.assembleAgentTools()
	// Phase 7: MCP server and broker
	if err := ac.assembleMCPTools(); err != nil {
		ac.closeAll()
		return nil, err
	}
	// Phase 8: session-scoped tools (memory, custom, message, subagent)
	ac.assembleSessionTools()
	// Phase 9: browser
	if err := ac.assembleBrowserToolset(); err != nil {
		ac.closeAll()
		return nil, err
	}
	// Phase 10: blob reader and deferred tools
	if err := ac.assembleBlobAndResultTools(); err != nil {
		ac.closeAll()
		return nil, err
	}

	// Phase 11: earlier-wins dedup over flat tools + cross-collision detection
	// against cheap static toolsets (no MCP enumeration — see dedupFlatToolNames).
	// P0-2 阶段A：分片路径（SkipPostProcess）跳过，合并期对并集统一重放。
	if !cfg.SkipPostProcess {
		ac.dedupFlatToolNames()

		// Use copy-on-write disambiguatedToolSet wrapper instead of calling
		// ts.Tools(ctx) eagerly (avoids cold MCP/browser I/O and discarded slices).
		ApplyMergeDisambiguationHints(ac.out)
	}

	// K1 出口摘要：toolset 数 + 工具 key 列表 + 耗时。仅枚举独立工具与
	// toolset 名（不调用 ts.Tools(ctx) 展开成员，避免 MCP 等 toolset 触发额外 I/O）。
	toolKeys := make([]string, 0, len(ac.out.Tools))
	for _, t := range ac.out.Tools {
		if t == nil || t.Declaration() == nil {
			continue
		}
		toolKeys = append(toolKeys, t.Declaration().Name)
	}
	toolsetNames := make([]string, 0, len(ac.out.ToolSets))
	for _, ts := range ac.out.ToolSets {
		if ts == nil {
			continue
		}
		toolsetNames = append(toolsetNames, ts.Name())
	}
	lg.Info("tools.Assemble completed",
		loggateway.StepID("tool.assemble.complete"),
		loggateway.Int("toolsets", len(ac.out.ToolSets)),
		loggateway.Int("tools", len(ac.out.Tools)),
		loggateway.Str("tool_keys", strings.Join(toolKeys, ",")),
		loggateway.Str("toolset_names", strings.Join(toolsetNames, ",")),
		loggateway.Duration(time.Since(started).Milliseconds()),
	)

	return ac.out, nil
}

// DefaultMCPServerTimeoutSec is applied when config_json.timeout_sec is unset.
const DefaultMCPServerTimeoutSec = mcpdefaults.DefaultRuntimeTimeoutSec

// DefaultMCPToolsCacheTTL is the default TTL for caching an MCP server's tool
// list. llmagent calls ToolSet.Tools(ctx) on every run when
// RefreshToolSetsOnRun is enabled; without caching each run pays a tools/list
// roundtrip (plus session reconnect when the transport expired), which
// dominated the pre-orchestration latency in the 2026-08-06 20:45 session.
const DefaultMCPToolsCacheTTL = 5 * time.Minute

func mcpTimeoutDuration(timeoutSec int) time.Duration {
	if timeoutSec <= 0 {
		timeoutSec = DefaultMCPServerTimeoutSec
	}
	return parseDurationSec(timeoutSec)
}

// buildMCPToolSet builds one MCP ToolSet for cfg. The error return exists for
// mcpToolSetFactory signature compatibility (test injection); construction
// itself never fails today — connection errors surface later at Init/Tools
// time and are handled with Always-Ready degrade semantics (see mcp_pool.go).
func buildMCPToolSet(cfg MCPServerConfig) (ToolSet, error) {
	connCfg := cfg.ToConnectionConfig()

	opts := []mcptoolset.ToolSetOption{
		mcptoolset.WithName(cfg.Name),
		mcptoolset.WithToolsCacheTTL(DefaultMCPToolsCacheTTL),
	}
	if pred := ToolFilterForPrefixAndDisabled(cfg.Name, cfg.ToolPrefix, cfg.DisabledTools); pred != nil {
		opts = append(opts, mcptoolset.WithToolFilterFunc(pred))
	}
	reconnectMax := mcpobserve.EffectiveSessionReconnectMax(connCfg.Transport, cfg.SessionReconnectMax)
	if reconnectMax > 0 {
		opts = append(opts, mcptoolset.WithSessionReconnect(reconnectMax))
	}
	if cfg.PlatformHeaderInjector != nil || cfg.HeaderInjector != nil {
		platInjector := cfg.PlatformHeaderInjector
		userInjector := cfg.HeaderInjector
		opts = append(opts, mcptoolset.WithMCPOptions(tmcp.WithHTTPBeforeRequest(
			func(ctx context.Context, req *http.Request) error {
				if req == nil {
					return nil
				}
				if platInjector != nil {
					headers, err := platInjector(ctx)
					if err != nil {
						return err
					}
					for k, v := range headers {
						req.Header.Set(k, v)
					}
				}
				if userInjector != nil {
					headers, err := userInjector(ctx)
					if err != nil {
						return err
					}
					for k, v := range headers {
						req.Header.Set(k, v)
					}
				}
				return nil
			},
		)))
	}

	return mcptoolset.NewMCPToolSet(connCfg, opts...), nil
}

// BuildMCPBrokerTools 导出 broker 工具构建，供 P0-2 阶段A 分片合并期在治理
// 降级（直连 declaration 总量超预算且无 broker 分片）时现场构建 broker 工具，
// 语义与装配期 assembleMCPTools 的降级分支一致。lg 可为 nil（跳过观测日志）。
func BuildMCPBrokerTools(cfg MCPBrokerConfig, lg loggateway.Logger) ([]Tool, error) {
	return buildMCPBrokerTools(cfg, lg)
}

func buildMCPBrokerTools(cfg MCPBrokerConfig, lg loggateway.Logger) ([]Tool, error) {
	servers := make(map[string]trpcmcp.ConnectionConfig, len(cfg.Servers))
	for _, s := range cfg.Servers {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			continue
		}
		connCfg := s.ToConnectionConfig()
		// 2026-11-03 trpc 出库：上游 mcpbroker ConnectionConfig 无 Env 载体
		//（vendored 扩展字段），stdio 服务器配置的环境变量在此被丢弃——
		// 不允许静默退化，显式 Warn（只记键数不记值，防泄密）。需要环境
		// 变量的 stdio 服务器应改用直连 toolset（mcp_tool_set 路径经
		// vendored mcptoolset，Env 完整透传）。
		if len(connCfg.Env) > 0 && connCfg.Transport == string(mcpconfig.TransportStdio) && lg != nil {
			lg.Warn("MCP broker 托管 stdio 服务器的环境变量被丢弃（上游 mcpbroker 无 Env 载体）；如需环境变量请改用直连 mcp_tool_set",
				loggateway.Domain("tools.mcp"),
				loggateway.Str("server", name),
				loggateway.Int("env_keys", len(connCfg.Env)))
		}
		servers[name] = toUpstreamMCPConnectionConfig(connCfg)
	}

	brokerOpts := []trpcmcpbroker.Option{}
	if len(servers) > 0 {
		brokerOpts = append(brokerOpts, trpcmcpbroker.WithServers(servers))
	}
	if cfg.AllowAdHocHTTP {
		brokerOpts = append(brokerOpts, trpcmcpbroker.WithAllowAdHocHTTP(true))
	}
	brokerOpts = append(brokerOpts, trpcmcpbroker.WithAdHocHTTPTimeout(mcpTimeoutDuration(cfg.AdHocTimeoutSec)))
	if effInjector := cfg.EffectiveHeaderInjector(); effInjector != nil {
		brokerOpts = append(brokerOpts, trpcmcpbroker.WithHTTPHeaderInjector(effInjector))
	}

	broker := trpcmcpbroker.New(brokerOpts...)
	tools := broker.Tools()
	result := make([]Tool, 0, len(tools)+2)
	for _, t := range tools {
		result = append(result, t)
	}
	// 2026-08-21 调用契约 7.4：broker 工具族补 resources 面（mcp_list_resources /
	// mcp_read_resource）。业务层实现（mcp_resources.go），共用同一批命名服务器与
	// HeaderInjector；框架 mcpbroker 元工具不含 resources，此处补齐不动 vendored
	// 框架。命名服务器为空时 buildMCPResourceTools 返回 nil，不产生死工具。
	result = append(result, buildMCPResourceTools(cfg)...)
	return result, nil
}

func ToolFilterForPrefix(prefix string) ToolFilterFunc {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return nil
	}
	return func(_ context.Context, t Tool) bool {
		if t == nil || t.Declaration() == nil {
			return false
		}
		return strings.HasPrefix(t.Declaration().Name, prefix)
	}
}

// ToolFilterForPrefixAndDisabled combines optional tool_prefix filtering with
// per-server disabled_tools exclusion (matching both raw tool names and
// "<serverKey>_<tool>" prefixed names).
func ToolFilterForPrefixAndDisabled(serverName, prefix string, disabled []string) ToolFilterFunc {
	prefixPred := ToolFilterForPrefix(prefix)
	if len(disabled) == 0 {
		return prefixPred
	}
	blocked := make(map[string]struct{}, len(disabled))
	for _, name := range disabled {
		if n := strings.TrimSpace(name); n != "" {
			blocked[strings.ToLower(n)] = struct{}{}
		}
	}
	if len(blocked) == 0 {
		return prefixPred
	}
	srvPrefix := strings.TrimSpace(serverName) + "_"
	return func(ctx context.Context, t Tool) bool {
		if t == nil || t.Declaration() == nil {
			return false
		}
		if prefixPred != nil && !prefixPred(ctx, t) {
			return false
		}
		raw := strings.TrimSpace(t.Declaration().Name)
		short := raw
		if srvPrefix != "_" {
			short = strings.TrimPrefix(raw, srvPrefix)
		}
		if _, off := blocked[strings.ToLower(raw)]; off {
			return false
		}
		if _, off := blocked[strings.ToLower(short)]; off {
			return false
		}
		return true
	}
}

type ToolFilterFunc = func(context.Context, Tool) bool

func parseDurationSec(sec int) time.Duration {
	return time.Duration(sec) * time.Second
}
