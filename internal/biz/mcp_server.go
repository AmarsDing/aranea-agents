package biz

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync/atomic"
	"time"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/outboundguard"
)

var mcpIDRand uint64

func newMCPServerID() string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		// Fallback: mix counter + timestamp for unpredictability.
		n := atomic.AddUint64(&mcpIDRand, 1)
		ts := time.Now().UnixNano()
		fallback := make([]byte, 12)
		for i := 0; i < 8; i++ {
			fallback[i] = byte(n >> uint(i*8))
		}
		for i := 0; i < 4; i++ {
			fallback[8+i] = byte(ts >> uint(i*8))
		}
		return hex.EncodeToString(fallback)
	}
	return hex.EncodeToString(buf)
}

// MCPTestResult is the domain-level result of an MCP server connectivity test.
type MCPTestResult struct {
	OK      bool           `json:"ok"`
	Status  string         `json:"status"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

// MCPProber abstracts MCP server connectivity testing so biz does not
// depend on internal/mcp/probe directly.
// Stability:evolving
type MCPProber interface {
	Evaluate(ctx context.Context, enabled bool, configJSON string) MCPTestResult
}

// MCPMetadataEditor abstracts metadata_json manipulation so biz does not
// depend on internal/mcp/metadata directly.
// Stability:evolving
type MCPMetadataEditor interface {
	Parse(raw string) map[string]any
	Marshal(m map[string]any) (string, error)
	ApplyHealth(m map[string]any, healthStatus string, ok bool, errMsg string, at time.Time) (map[string]any, string)
	ApplyReconnect(m map[string]any, at time.Time) map[string]any
	MarkHealthAlert(m map[string]any, at time.Time) map[string]any
	// ApplyToolDiscovery merges a successful handshake discovery (P2):
	// exact tool count + (possibly pre-capped) names + discovery timestamp.
	ApplyToolDiscovery(m map[string]any, count int, names []string, at time.Time) map[string]any
	// ApplyToolDiscoveryError records a failed discovery attempt without
	// touching the last-good tool_count/tool_names.
	ApplyToolDiscoveryError(m map[string]any, errMsg string, at time.Time) map[string]any
}

// MCPToolDiscoverer performs a real MCP handshake (initialize + tools/list)
// for tool discovery (P2). configJSON is already decrypted for runtime use.
// Stability:evolving
type MCPToolDiscoverer interface {
	DiscoverTools(ctx context.Context, serverKey string, configJSON string) ([]string, error)
}

// MCPServerInspectTool is a rich tool entry returned by InspectMCPServer.
type MCPServerInspectTool struct {
	Name            string
	Description     string
	InputSchemaJSON string
	Disabled        bool
}

// MCPServerInspectResource is a resource entry returned by InspectMCPServer.
type MCPServerInspectResource struct {
	Name        string
	URI         string
	Description string
	MimeType    string
}

// MCPServerInspectResult is the outcome of InspectMCPServer.
type MCPServerInspectResult struct {
	OK         bool
	Message    string
	DurationMs int64
	Tools      []MCPServerInspectTool
	Resources  []MCPServerInspectResource
}

// MCPServerCallToolResult is the outcome of CallMCPServerTool.
type MCPServerCallToolResult struct {
	OK           bool
	ResultJSON   string
	ErrorMessage string
	DurationMs   int64
}

// MCPToolInspector performs full schema inspection and playground tool calls
// against an MCP server. extraHeaders carries optional per-user credentials.
// Stability:evolving
type MCPToolInspector interface {
	InspectServer(ctx context.Context, serverKey, configJSON string, extraHeaders map[string]string) ([]MCPServerInspectTool, []MCPServerInspectResource, error)
	CallTool(ctx context.Context, serverKey, configJSON string, extraHeaders map[string]string, toolName string, args map[string]any) (string, bool, error)
}

// MCPServer matches legacy PlatformResource for mcp-servers.
type MCPServer struct {
	ID           string
	Key          string
	Name         string
	Description  string
	Status       string
	Enabled      bool
	SortOrder    int
	ConfigJSON   string
	MetadataJSON string
	CreatedAt    string
	UpdatedAt    string
	DeletedAt    string
	// WorkspaceID is the owning workspace ID for tenant isolation (P2-B).
	// empty = shared/legacy (visible to all workspaces, e.g., system builtins);
	// non-empty = tenant-private (visible only to owning workspace).
	WorkspaceID string
}

// MCPListQuery filters ListMCPServers.
type MCPListQuery struct {
	// WorkspaceID filters by tenant visibility (P2-B).
	// empty = system caller (see all); non-empty = tenant caller
	// (see shared with workspace_id="" + own with workspace_id==WorkspaceID).
	WorkspaceID  string
	Search       string
	Transport    string // optional: stdio | sse | streamable
	Enabled      *bool  // optional: nil = all
	HealthStatus string // optional: ok | error | degraded | unknown
	Limit        int
	Offset       int
}

// MCPCatalogStats summarizes all workspace-visible MCP servers independent of
// search/filter/pagination so summary bars remain accurate across pages.
type MCPCatalogStats struct {
	TotalServers   int
	EnabledServers int
	HealthyServers int
	ErrorServers   int
	TotalTools     int
}

// MCPListResult is a page of MCP servers plus the filter-scoped total.
type MCPListResult struct {
	Items  []MCPServer
	Total  int
	Limit  int
	Offset int
}

// Stability:evolving
type MCPServerReader interface {
	ListMCPServers(ctx context.Context, q MCPListQuery) ([]MCPServer, error)
	ListMCPServersPaged(ctx context.Context, q MCPListQuery) (MCPListResult, error)
	GetMCPServer(ctx context.Context, id string) (MCPServer, error)
	GetMCPServerByKey(ctx context.Context, key string) (MCPServer, error)
}

// Stability:evolving
type MCPServerWriter interface {
	CreateMCPServer(ctx context.Context, m MCPServer) (MCPServer, error)
	UpdateMCPServer(ctx context.Context, m MCPServer) (MCPServer, error)
	DeleteMCPServer(ctx context.Context, id string) error
	// UpdateMCPServerConfigJSON patches only config_json (+ updated_at). Used by token
	// rotation writeback so it never clobbers concurrent field-level metadata writes.
	UpdateMCPServerConfigJSON(ctx context.Context, id string, configJSON string) error
}

// Stability:evolving
type MCPServerMetadataWriter interface {
	UpdateMCPServerMetadata(ctx context.Context, id string, metadataJSON string, status string) error
}

// Stability:evolving
type MCPServerRepo interface {
	MCPServerReader
	MCPServerWriter
	MCPServerMetadataWriter
}

type MCPServerUsecase struct {
	repo       MCPServerRepo
	credRepo   MCPServerUserCredentialRepo
	prober     MCPProber
	metaEdit   MCPMetadataEditor
	crypto     *CredentialCrypto
	discoverer MCPToolDiscoverer
	inspector  MCPToolInspector
}

func NewMCPServerUsecase(repo MCPServerRepo, credRepo MCPServerUserCredentialRepo, prober MCPProber, metaEdit MCPMetadataEditor, crypto *CredentialCrypto) *MCPServerUsecase {
	return &MCPServerUsecase{repo: repo, credRepo: credRepo, prober: prober, metaEdit: metaEdit, crypto: crypto}
}

// SetToolDiscoverer injects the optional real-handshake discovery capability
// (P2). Nil disables discovery: DiscoverMCPServerTools then reports OK=false
// with a "not configured" message instead of failing.
func (u *MCPServerUsecase) SetToolDiscoverer(d MCPToolDiscoverer) {
	u.discoverer = d
}

// SetToolInspector injects the optional full-schema inspection and playground
// call capability used by the admin detail drawer.
func (u *MCPServerUsecase) SetToolInspector(ins MCPToolInspector) {
	u.inspector = ins
}

func (u *MCPServerUsecase) List(ctx context.Context, q MCPListQuery) ([]MCPServer, error) {
	return u.repo.ListMCPServers(ctx, q)
}

// ListPaged returns a page of MCP servers for the admin registry UI.
// When JSON-column filters (Transport / HealthStatus) are set, filters cleanly
// over the workspace-scoped set in memory so normalized transport aliases
// (streamable_http == streamable) and absent health_status ("unknown") match accurately.
func (u *MCPServerUsecase) ListPaged(ctx context.Context, q MCPListQuery) (MCPListResult, error) {
	if q.Limit <= 0 {
		q.Limit = 20
	}
	if q.Limit > 100 {
		q.Limit = 100
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	transportFilter := normalizeMCPFilterTransport(q.Transport)
	healthFilter := strings.ToLower(strings.TrimSpace(q.HealthStatus))
	if transportFilter == "" && healthFilter == "" {
		return u.repo.ListMCPServersPaged(ctx, q)
	}
	all, err := u.repo.ListMCPServers(ctx, MCPListQuery{
		WorkspaceID: q.WorkspaceID,
		Search:      q.Search,
		Enabled:     q.Enabled,
	})
	if err != nil {
		return MCPListResult{}, err
	}
	filtered := make([]MCPServer, 0, len(all))
	for _, row := range all {
		if transportFilter != "" && extractMCPServerTransport(row.ConfigJSON) != transportFilter {
			continue
		}
		if healthFilter != "" && extractMCPServerHealth(row.MetadataJSON) != healthFilter {
			continue
		}
		filtered = append(filtered, row)
	}
	total := len(filtered)
	start := q.Offset
	if start > total {
		start = total
	}
	end := start + q.Limit
	if end > total {
		end = total
	}
	return MCPListResult{Items: filtered[start:end], Total: total, Limit: q.Limit, Offset: q.Offset}, nil
}

// ComputeCatalogStats computes full-catalog counts across all servers visible
// to workspaceID (independent of search/filter/pagination).
func (u *MCPServerUsecase) ComputeCatalogStats(ctx context.Context, workspaceID string) (MCPCatalogStats, error) {
	rows, err := u.repo.ListMCPServers(ctx, MCPListQuery{WorkspaceID: workspaceID})
	if err != nil {
		return MCPCatalogStats{}, err
	}
	var st MCPCatalogStats
	st.TotalServers = len(rows)
	for _, row := range rows {
		if row.Enabled {
			st.EnabledServers++
		}
		var meta map[string]any
		if strings.TrimSpace(row.MetadataJSON) != "" {
			_ = json.Unmarshal([]byte(row.MetadataJSON), &meta)
		}
		hs := strings.ToLower(strings.TrimSpace(asString(meta["health_status"])))
		switch hs {
		case "ok":
			st.HealthyServers++
		case "error":
			st.ErrorServers++
		default:
			if strings.TrimSpace(asString(meta["last_error_message"])) != "" && hs != "degraded" && hs != "auth_required" {
				st.ErrorServers++
			}
		}
		if tc, ok := detailsInt(meta["tool_count"]); ok && tc > 0 {
			st.TotalTools += tc
		}
	}
	return st, nil
}

func normalizeMCPFilterTransport(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "stdio":
		return "stdio"
	case "sse":
		return "sse"
	case "streamable", "streamable_http", "streamablehttp", "http":
		return "streamable"
	default:
		return ""
	}
}

func extractMCPServerTransport(configJSON string) string {
	var cfg struct {
		Transport string `json:"transport"`
	}
	if json.Unmarshal([]byte(configJSON), &cfg) != nil {
		return "stdio"
	}
	if t := normalizeMCPFilterTransport(cfg.Transport); t != "" {
		return t
	}
	return "stdio"
}

func extractMCPServerHealth(metadataJSON string) string {
	var meta map[string]any
	if strings.TrimSpace(metadataJSON) == "" || json.Unmarshal([]byte(metadataJSON), &meta) != nil {
		return "unknown"
	}
	hs := strings.ToLower(strings.TrimSpace(asString(meta["health_status"])))
	switch hs {
	case "ok":
		return "ok"
	case "error":
		return "error"
	case "degraded", "auth_required":
		return "degraded"
	default:
		if strings.TrimSpace(asString(meta["last_error_message"])) != "" {
			return "error"
		}
		return "unknown"
	}
}

func (u *MCPServerUsecase) Get(ctx context.Context, id string) (MCPServer, error) {
	if strings.TrimSpace(id) == "" {
		return MCPServer{}, apierror.BadRequest("MCP_SERVER", "id is required")
	}
	return u.repo.GetMCPServer(ctx, id)
}

func (u *MCPServerUsecase) Create(ctx context.Context, in MCPServer) (MCPServer, error) {
	in.Key = strings.TrimSpace(in.Key)
	in.Name = strings.TrimSpace(in.Name)
	if in.Key == "" || in.Name == "" {
		return MCPServer{}, apierror.BadRequest("MCP_SERVER", "key and name are required")
	}
	if err := validateMCPConfigURLs(in.ConfigJSON); err != nil {
		return MCPServer{}, err
	}
	if u.crypto != nil {
		encrypted, err := u.crypto.ProcessMCPConfigJSONForStorage(ctx, in.ConfigJSON)
		if err != nil {
			return MCPServer{}, err
		}
		in.ConfigJSON = encrypted
	}
	if in.ID == "" {
		in.ID = newMCPServerID()
	}
	if in.Status == "" {
		in.Status = "active"
	}
	return u.repo.CreateMCPServer(ctx, in)
}

// MCPServerUpdate is a partial-update DTO where nil fields mean "do not change".
// This solves proto3 zero-value ambiguity: bool false and int 0 cannot be
// distinguished from "field not set" in proto3, so pointer nil is used instead.
//
// status and metadata_json are deliberately absent: they are system-managed
// (health runner / reconnect bookkeeping / delete) and must never be written
// by an admin update — otherwise a stale form snapshot rolls back concurrent
// field-level health writes (UpdateMCPServerMetadata).
type MCPServerUpdate struct {
	Key         *string
	Name        *string
	Description *string
	Enabled     *bool
	SortOrder   *int
	ConfigJSON  *string
}

func (u *MCPServerUsecase) Update(ctx context.Context, id string, patch MCPServerUpdate) (MCPServer, error) {
	if strings.TrimSpace(id) == "" {
		return MCPServer{}, apierror.BadRequest("MCP_SERVER", "id is required")
	}
	cur, err := u.repo.GetMCPServer(ctx, id)
	if err != nil {
		return MCPServer{}, err
	}
	merged := cur
	if patch.Key != nil {
		merged.Key = *patch.Key
	}
	if patch.Name != nil {
		merged.Name = *patch.Name
	}
	if patch.Description != nil {
		merged.Description = *patch.Description
	}
	if patch.Enabled != nil {
		merged.Enabled = *patch.Enabled
	}
	if patch.SortOrder != nil {
		merged.SortOrder = *patch.SortOrder
	}
	if patch.ConfigJSON != nil {
		mergedCfg, err := MergeMCPConfigJSONForUpdate(cur.ConfigJSON, *patch.ConfigJSON)
		if err != nil {
			return MCPServer{}, err
		}
		if err := validateMCPConfigURLs(mergedCfg); err != nil {
			return MCPServer{}, err
		}
		if u.crypto != nil {
			mergedCfg, err = u.crypto.ProcessMCPConfigJSONForStorage(ctx, mergedCfg)
			if err != nil {
				return MCPServer{}, err
			}
		}
		merged.ConfigJSON = mergedCfg
	}
	if strings.TrimSpace(merged.Key) == "" {
		return MCPServer{}, apierror.BadRequest("MCP_SERVER", "key cannot be empty")
	}
	if strings.TrimSpace(merged.Name) == "" {
		return MCPServer{}, apierror.BadRequest("MCP_SERVER", "name cannot be empty")
	}
	if patch.ConfigJSON == nil {
		if err := validateMCPConfigURLs(merged.ConfigJSON); err != nil {
			return MCPServer{}, err
		}
	}
	return u.repo.UpdateMCPServer(ctx, merged)
}

func (u *MCPServerUsecase) Delete(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return apierror.BadRequest("MCP_SERVER", "id is required")
	}
	return u.repo.DeleteMCPServer(ctx, id)
}

// TestMCPServerResult combines the probe result with the updated server state.
type TestMCPServerResult struct {
	Result MCPTestResult
	Server MCPServer
}

// TestMCPServer runs probe and persists health_* metadata + row status.
func (u *MCPServerUsecase) TestMCPServer(ctx context.Context, id string) (TestMCPServerResult, error) {
	row, err := u.repo.GetMCPServer(ctx, id)
	if err != nil {
		return TestMCPServerResult{}, err
	}
	if u.prober == nil {
		return TestMCPServerResult{}, apierror.Internal("MCP_SERVER", "mcp prober not configured")
	}
	cfgJSON, err := u.configJSONForRuntime(ctx, row.ConfigJSON)
	if err != nil {
		return TestMCPServerResult{}, err
	}
	result := u.prober.Evaluate(ctx, row.Enabled, cfgJSON)
	updated, persistErr := u.persistHealth(ctx, &row, result)
	// Return both result and updated server; caller can use updated metadata
	// without an extra DB read.
	return TestMCPServerResult{Result: result, Server: updated}, persistErr
}

// RefreshEnabledHealth reprobes all enabled MCP servers (up to limit) so
// their persisted health status reflects current connectivity. Per-server
// probe failures are not fatal: an unreachable server simply gets its health
// status updated by TestMCPServer. An error is returned only when the server
// list cannot be read. Used by the monitor heal action catalog (reconnect).
func (u *MCPServerUsecase) RefreshEnabledHealth(ctx context.Context, limit int) (int, error) {
	if u == nil || u.repo == nil {
		return 0, nil
	}
	if limit <= 0 {
		limit = 20
	}
	// System caller (WorkspaceID=""): sees all servers.
	servers, err := u.repo.ListMCPServers(ctx, MCPListQuery{Limit: limit})
	if err != nil {
		return 0, err
	}
	probed := 0
	for _, s := range servers {
		if !s.Enabled {
			continue
		}
		if _, err := u.TestMCPServer(ctx, s.ID); err != nil {
			continue // per-server failure is recorded in its health status
		}
		probed++
	}
	return probed, nil
}

// RecordReconnectMetadata updates last_reconnect_at and reconnect_count for the server key.
func (u *MCPServerUsecase) RecordReconnectMetadata(ctx context.Context, serverKey string, at time.Time) error {
	if u == nil || u.repo == nil {
		return nil
	}
	serverKey = strings.TrimSpace(serverKey)
	if serverKey == "" {
		return nil
	}
	row, err := u.repo.GetMCPServerByKey(ctx, serverKey)
	if err != nil {
		return err
	}
	if u.metaEdit == nil {
		return apierror.Internal("MCP_SERVER", "mcp metadata editor not configured")
	}
	meta := u.metaEdit.Parse(row.MetadataJSON)
	updatedMeta := u.metaEdit.ApplyReconnect(meta, at)
	raw, err := u.metaEdit.Marshal(updatedMeta)
	if err != nil {
		return err
	}
	return u.repo.UpdateMCPServerMetadata(ctx, row.ID, raw, "")
}

// MarkHealthAlertEmitted records last_health_alert_at in metadata_json to debounce monitor events.
func (u *MCPServerUsecase) MarkHealthAlertEmitted(ctx context.Context, id string, at time.Time) error {
	row, err := u.repo.GetMCPServer(ctx, id)
	if err != nil {
		return err
	}
	if u.metaEdit == nil {
		return apierror.Internal("MCP_SERVER", "mcp metadata editor not configured")
	}
	meta := u.metaEdit.Parse(row.MetadataJSON)
	updatedMeta := u.metaEdit.MarkHealthAlert(meta, at)
	raw, err := u.metaEdit.Marshal(updatedMeta)
	if err != nil {
		return err
	}
	return u.repo.UpdateMCPServerMetadata(ctx, row.ID, raw, "")
}

// ValidateConfig runs probe without persisting (pre-create URL check).
// Always passes enabled=true so the probe actually validates the config,
// regardless of the server's enabled state.
// Incoming config may be plaintext (pre-create) or already encrypted (re-validate).
func (u *MCPServerUsecase) ValidateConfig(ctx context.Context, configJSON string) MCPTestResult {
	if u.prober == nil {
		return MCPTestResult{OK: false, Status: "unknown", Message: "mcp prober not configured"}
	}
	cfgJSON, err := u.configJSONForRuntime(ctx, configJSON)
	if err != nil {
		return MCPTestResult{OK: false, Status: "error", Message: err.Error()}
	}
	if err := validateMCPConfigURLs(cfgJSON); err != nil {
		return MCPTestResult{OK: false, Status: "error", Message: err.Error()}
	}
	return u.prober.Evaluate(ctx, true, cfgJSON)
}

// ValidateConfigWithMerge merges redacted ("******") or blank secrets from an
// existing stored config_json before running ValidateConfig (fixes false 401s
// when admins validate an edited server without re-entering secrets).
func (u *MCPServerUsecase) ValidateConfigWithMerge(ctx context.Context, existingConfigJSON, patchConfigJSON string) (MCPTestResult, string) {
	merged, err := MergeMCPConfigJSONForUpdate(existingConfigJSON, patchConfigJSON)
	if err != nil {
		return MCPTestResult{OK: false, Status: "error", Message: err.Error()}, patchConfigJSON
	}
	return u.ValidateConfig(ctx, merged), merged
}

// InspectMCPServer runs a full handshake (initialize + tools/list + resources/list)
// returning complete tool schemas and resources, and refreshes metadata_json tool counts.
func (u *MCPServerUsecase) InspectMCPServer(ctx context.Context, id, userID string) (MCPServerInspectResult, error) {
	if strings.TrimSpace(id) == "" {
		return MCPServerInspectResult{}, apierror.BadRequest("MCP_SERVER", "id is required")
	}
	row, err := u.repo.GetMCPServer(ctx, id)
	if err != nil {
		return MCPServerInspectResult{}, err
	}
	if u.inspector == nil {
		return MCPServerInspectResult{OK: false, Message: "工具检视能力未配置"}, nil
	}
	cfgJSON, extraHeaders, err := u.prepareInspectRuntime(ctx, row, userID)
	if err != nil {
		return MCPServerInspectResult{OK: false, Message: err.Error()}, nil
	}
	started := time.Now()
	toolsList, resList, ierr := u.inspector.InspectServer(ctx, row.Key, cfgJSON, extraHeaders)
	elapsed := time.Since(started).Milliseconds()
	if ierr != nil {
		if u.metaEdit != nil {
			meta := u.metaEdit.ApplyToolDiscoveryError(u.metaEdit.Parse(row.MetadataJSON), ierr.Error(), time.Now().UTC())
			if raw, merr := u.metaEdit.Marshal(meta); merr == nil {
				_ = u.repo.UpdateMCPServerMetadata(ctx, row.ID, raw, "")
			}
		}
		return MCPServerInspectResult{OK: false, Message: ierr.Error(), DurationMs: elapsed}, nil
	}
	// Persist updated tool_count/tool_names back into metadata_json so cards stay fresh.
	if u.metaEdit != nil {
		names := make([]string, 0, len(toolsList))
		for _, t := range toolsList {
			if !t.Disabled {
				names = append(names, t.Name)
			}
		}
		meta := u.metaEdit.ApplyToolDiscovery(u.metaEdit.Parse(row.MetadataJSON), len(names), names, time.Now().UTC())
		if raw, merr := u.metaEdit.Marshal(meta); merr == nil {
			_ = u.repo.UpdateMCPServerMetadata(ctx, row.ID, raw, "")
		}
	}
	return MCPServerInspectResult{
		OK:         true,
		Message:    "ok",
		DurationMs: elapsed,
		Tools:      toolsList,
		Resources:  resList,
	}, nil
}

// CallMCPServerTool executes a single tool on the target MCP server for the admin Playground.
func (u *MCPServerUsecase) CallMCPServerTool(ctx context.Context, id, userID, toolName, argsJSON string) (MCPServerCallToolResult, error) {
	if strings.TrimSpace(id) == "" {
		return MCPServerCallToolResult{}, apierror.BadRequest("MCP_SERVER", "id is required")
	}
	toolName = strings.TrimSpace(toolName)
	if toolName == "" {
		return MCPServerCallToolResult{}, apierror.BadRequest("MCP_SERVER", "tool_name is required")
	}
	row, err := u.repo.GetMCPServer(ctx, id)
	if err != nil {
		return MCPServerCallToolResult{}, err
	}
	if u.inspector == nil {
		return MCPServerCallToolResult{OK: false, ErrorMessage: "工具试运行能力未配置"}, nil
	}
	args := map[string]any{}
	if raw := strings.TrimSpace(argsJSON); raw != "" {
		if err := json.Unmarshal([]byte(raw), &args); err != nil {
			return MCPServerCallToolResult{}, apierror.BadRequest("MCP_SERVER", "arguments_json must be a valid JSON object: "+err.Error())
		}
	}
	cfgJSON, extraHeaders, err := u.prepareInspectRuntime(ctx, row, userID)
	if err != nil {
		return MCPServerCallToolResult{OK: false, ErrorMessage: err.Error()}, nil
	}
	started := time.Now()
	resultJSON, isErr, cerr := u.inspector.CallTool(ctx, row.Key, cfgJSON, extraHeaders, toolName, args)
	elapsed := time.Since(started).Milliseconds()
	if cerr != nil {
		return MCPServerCallToolResult{OK: false, ErrorMessage: cerr.Error(), DurationMs: elapsed}, nil
	}
	return MCPServerCallToolResult{
		OK:           !isErr,
		ResultJSON:   resultJSON,
		ErrorMessage: "",
		DurationMs:   elapsed,
	}, nil
}

func (u *MCPServerUsecase) prepareInspectRuntime(ctx context.Context, row MCPServer, userID string) (string, map[string]string, error) {
	cfgJSON, err := u.configJSONForRuntime(ctx, row.ConfigJSON)
	if err != nil {
		return "", nil, err
	}
	if err := validateMCPConfigURLs(cfgJSON); err != nil {
		return "", nil, err
	}
	var sc MCPServerConfig
	if err := json.Unmarshal([]byte(cfgJSON), &sc); err != nil {
		return "", nil, apierror.BadRequest("MCP_SERVER", "config_json parse failed: "+err.Error())
	}
	if !sc.RequireUserCredentials {
		return cfgJSON, nil, nil
	}
	if strings.TrimSpace(userID) == "" {
		return "", nil, apierror.BadRequest("MCP_SERVER", "该服务器要求配置个人凭据，请先在「凭据」页签保存凭据")
	}
	headers, err := u.ResolveUserAuthHeaders(ctx, row.Key, userID, sc)
	if err != nil {
		return "", nil, err
	}
	return cfgJSON, headers, nil
}

// configJSONForRuntime decrypts at-rest secrets when crypto is configured (C-05).
func (u *MCPServerUsecase) configJSONForRuntime(ctx context.Context, cfg string) (string, error) {
	if u == nil || u.crypto == nil {
		return cfg, nil
	}
	return u.crypto.DecryptMCPConfigJSONForRuntime(ctx, cfg)
}

// PrepareConfigJSONForRuntime decrypts stored MCP config for tool/connect paths.
func (u *MCPServerUsecase) PrepareConfigJSONForRuntime(ctx context.Context, cfg string) (string, error) {
	return u.configJSONForRuntime(ctx, cfg)
}

// PersistRotatedRefreshToken rewrites auth.refresh_token inside the server's
// stored config_json after an OAuth2 token rotation, so a process restart
// does not resurrect the revoked previous token. Decrypt → patch →
// re-encrypt → update; every other field is preserved.
func (u *MCPServerUsecase) PersistRotatedRefreshToken(ctx context.Context, serverKey, refreshToken string) error {
	serverKey = strings.TrimSpace(serverKey)
	refreshToken = strings.TrimSpace(refreshToken)
	if serverKey == "" || refreshToken == "" {
		return apierror.BadRequest("MCP_SERVER", "server_key and refresh_token are required")
	}
	row, err := u.repo.GetMCPServerByKey(ctx, serverKey)
	if err != nil {
		return err
	}
	if strings.TrimSpace(row.ID) == "" {
		return apierror.NotFound("MCP_SERVER", "mcp server not found")
	}
	plain, err := u.configJSONForRuntime(ctx, row.ConfigJSON)
	if err != nil {
		return err
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(plain), &cfg); err != nil {
		return apierror.Internal("MCP_SERVER", "config_json parse failed").WithCause(err)
	}
	auth, _ := cfg["auth"].(map[string]any)
	if auth == nil {
		return apierror.Internal("MCP_SERVER", "config_json has no auth object")
	}
	auth["refresh_token"] = refreshToken
	raw, err := json.Marshal(cfg)
	if err != nil {
		return apierror.Internal("MCP_SERVER", "config_json marshal failed").WithCause(err)
	}
	stored := string(raw)
	if u.crypto != nil {
		if stored, err = u.crypto.ProcessMCPConfigJSONForStorage(ctx, stored); err != nil {
			return err
		}
	}
	// Field-level write: a full-row update would clobber concurrent health/metadata
	// writes (UpdateMCPServerMetadata) with the stale snapshot read above.
	return u.repo.UpdateMCPServerConfigJSON(ctx, row.ID, stored)
}

func (u *MCPServerUsecase) persistHealth(ctx context.Context, row *MCPServer, result MCPTestResult) (MCPServer, error) {
	if u.metaEdit == nil {
		return MCPServer{}, apierror.Internal("MCP_SERVER", "mcp metadata editor not configured")
	}
	meta := u.metaEdit.Parse(row.MetadataJSON)
	at := time.Now().UTC()
	meta, status := u.metaEdit.ApplyHealth(meta, result.Status, result.OK, result.Message, at)
	// P2: full_handshake probes carry discovery results in Details — merge in
	// the same write so tool metadata never lags a separate DB roundtrip.
	// Handshake failures record tools_error_message but never flip health.
	meta = u.mergeDiscoveryDetails(meta, result, at)
	raw, err := u.metaEdit.Marshal(meta)
	if err != nil {
		return MCPServer{}, err
	}
	if err := u.repo.UpdateMCPServerMetadata(ctx, row.ID, raw, status); err != nil {
		return MCPServer{}, err
	}
	// Return the in-memory updated server to avoid an extra DB read.
	row.MetadataJSON = raw
	row.Status = status
	return *row, nil
}

// mergeDiscoveryDetails folds full_handshake discovery Details into metadata.
// No-op for connectivity/auth_aware results (no Details markers).
func (u *MCPServerUsecase) mergeDiscoveryDetails(meta map[string]any, result MCPTestResult, at time.Time) map[string]any {
	if result.Details == nil {
		return meta
	}
	if count, ok := detailsInt(result.Details["tool_count"]); ok && result.OK {
		return u.metaEdit.ApplyToolDiscovery(meta, count, detailsStringSlice(result.Details["tool_names"]), at)
	}
	if phase, _ := result.Details["phase"].(string); phase == "handshake" && !result.OK {
		return u.metaEdit.ApplyToolDiscoveryError(meta, result.Message, at)
	}
	return meta
}

func detailsInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	default:
		return 0, false
	}
}

func detailsStringSlice(v any) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok {
				out = append(out, str)
			}
		}
		return out
	default:
		return nil
	}
}

// MCPToolDiscoveryResult is the outcome of one tool-discovery attempt (P2).
// OK=false carries a human-readable Message; persist-level errors ride the
// error return instead.
type MCPToolDiscoveryResult struct {
	OK        bool
	ToolCount int
	ToolNames []string
	Message   string
}

// DiscoverMCPServerTools runs a real MCP handshake (initialize + tools/list)
// against the stored server and persists tool_count/tool_names into
// metadata_json. Discovery failures are recorded as tools_error_message but
// never flip health_status (discovery ≠ connectivity). Servers requiring
// per-user credentials short-circuit OK=false: no user context exists on
// background/manual-admin paths.
func (u *MCPServerUsecase) DiscoverMCPServerTools(ctx context.Context, id string) (MCPToolDiscoveryResult, error) {
	if strings.TrimSpace(id) == "" {
		return MCPToolDiscoveryResult{}, apierror.BadRequest("MCP_SERVER", "id is required")
	}
	row, err := u.repo.GetMCPServer(ctx, id)
	if err != nil {
		return MCPToolDiscoveryResult{}, err
	}
	res := u.discover(ctx, row.Key, row.ConfigJSON)
	if u.metaEdit == nil {
		return res, apierror.Internal("MCP_SERVER", "mcp metadata editor not configured")
	}
	meta := u.metaEdit.Parse(row.MetadataJSON)
	at := time.Now().UTC()
	if res.OK {
		meta = u.metaEdit.ApplyToolDiscovery(meta, res.ToolCount, res.ToolNames, at)
	} else {
		meta = u.metaEdit.ApplyToolDiscoveryError(meta, res.Message, at)
	}
	raw, err := u.metaEdit.Marshal(meta)
	if err != nil {
		return res, err
	}
	// Field-level write with status="" — discovery never touches row status.
	if err := u.repo.UpdateMCPServerMetadata(ctx, row.ID, raw, ""); err != nil {
		return res, err
	}
	return res, nil
}

// DiscoverToolsForConfig discovers against an unsaved config (pre-create
// validation in the form dialog). Nothing is persisted.
func (u *MCPServerUsecase) DiscoverToolsForConfig(ctx context.Context, configJSON string) MCPToolDiscoveryResult {
	return u.discover(ctx, "", configJSON)
}

// discover is the shared handshake path. require_user_credentials servers
// short-circuit before any network/process work.
func (u *MCPServerUsecase) discover(ctx context.Context, serverKey string, storedConfigJSON string) MCPToolDiscoveryResult {
	if u.discoverer == nil {
		return MCPToolDiscoveryResult{OK: false, Message: "工具发现能力未配置"}
	}
	cfgJSON, err := u.configJSONForRuntime(ctx, storedConfigJSON)
	if err != nil {
		return MCPToolDiscoveryResult{OK: false, Message: "配置解密失败: " + err.Error()}
	}
	var probeCfg struct {
		RequireUserCredentials bool `json:"require_user_credentials"`
	}
	if err := json.Unmarshal([]byte(cfgJSON), &probeCfg); err != nil {
		// 配置解析失败须当场暴露：吞掉错误会把 require_user_credentials 静默
		// 当作 false，将真实问题延迟到 discoverer 的网络/子进程阶段才显现。
		return MCPToolDiscoveryResult{OK: false, Message: "配置解析失败: " + err.Error()}
	}
	if err := validateMCPConfigURLs(cfgJSON); err != nil {
		return MCPToolDiscoveryResult{OK: false, Message: err.Error()}
	}
	if probeCfg.RequireUserCredentials {
		return MCPToolDiscoveryResult{OK: false, Message: "该服务器要求按用户凭据，无用户上下文时无法自动发现工具"}
	}
	names, derr := u.discoverer.DiscoverTools(ctx, serverKey, cfgJSON)
	if derr != nil {
		return MCPToolDiscoveryResult{OK: false, Message: derr.Error()}
	}
	return MCPToolDiscoveryResult{OK: true, ToolCount: len(names), ToolNames: names}
}

// validateMCPConfigURLs parses configJSON and validates that any HTTP
// transport URL and OAuth2 token_url pass SSRF checks. This prevents
// saving MCP server configurations that target internal/private networks.
func validateMCPConfigURLs(configJSON string) error {
	raw := strings.TrimSpace(configJSON)
	if raw == "" || raw == "{}" {
		return nil
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return apierror.BadRequest("MCP_SERVER", "config_json must be a valid JSON object")
	}
	transport, _ := cfg["transport"].(string)
	transport = strings.ToLower(strings.TrimSpace(transport))
	switch transport {
	case "stdio":
		cmd, _ := cfg["command"].(string)
		if err := validateMCPStdioCommand(cmd); err != nil {
			return err
		}
		if argsRaw, ok := cfg["args"].([]any); ok {
			for _, a := range argsRaw {
				s, ok := a.(string)
				if !ok {
					return apierror.BadRequest("MCP_SERVER", "mcp stdio args must be strings")
				}
				if err := validateMCPStdioArg(s); err != nil {
					return err
				}
			}
		}
	case "sse", "streamable", "streamable_http", "streamablehttp", "http":
		url, _ := cfg["url"].(string)
		if strings.TrimSpace(url) == "" {
			return apierror.BadRequest("MCP_SERVER", "mcp "+transport+" transport requires url")
		}
		if err := outboundguard.ValidateURL(url); err != nil {
			return apierror.BadRequest("MCP_SERVER", "mcp url failed SSRF check: "+err.Error())
		}
	}
	// Validate OAuth2 token_url regardless of transport: token_url is used by
	// the runtime to fetch access tokens and must not target internal/private
	// networks (SSRF). Applies to all auth types that carry a token_url
	// (oauth2_client_credentials / oauth2_refresh).
	if authRaw, ok := cfg["auth"].(map[string]any); ok {
		if tokenURL, _ := authRaw["token_url"].(string); strings.TrimSpace(tokenURL) != "" {
			if err := outboundguard.ValidateURL(tokenURL); err != nil {
				return apierror.BadRequest("MCP_SERVER", "mcp auth.token_url failed SSRF check: "+err.Error())
			}
		}
	}
	return nil
}

// validateMCPStdioCommand rejects empty commands and shell-injection / path-traversal patterns.
// Command is passed to exec (not a shell), but we still block metacharacters and ".." to reduce
// accidental or malicious config that could confuse wrappers or path resolution.
func validateMCPStdioCommand(cmd string) error {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return apierror.BadRequest("MCP_SERVER", "mcp stdio transport requires command")
	}
	if strings.Contains(cmd, "..") {
		return apierror.BadRequest("MCP_SERVER", "mcp stdio command must not contain path traversal (..)")
	}
	if strings.ContainsAny(cmd, ";&|$`\n\r") {
		return apierror.BadRequest("MCP_SERVER", "mcp stdio command must not contain shell metacharacters")
	}
	return nil
}

func validateMCPStdioArg(arg string) error {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return nil
	}
	if strings.Contains(arg, "..") {
		return apierror.BadRequest("MCP_SERVER", "mcp stdio args must not contain path traversal (..)")
	}
	if strings.ContainsAny(arg, ";&|$`\n\r") {
		return apierror.BadRequest("MCP_SERVER", "mcp stdio args must not contain shell metacharacters")
	}
	return nil
}
