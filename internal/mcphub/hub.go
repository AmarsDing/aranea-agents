package mcphub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"

	"aranea-agents/pkg/loggateway"
)

const (
	// DefaultOnDemandThreshold switches the hub to find_tools/call_tool discovery
	// when a client receives more than 10 tools and lacks native tool search.
	DefaultOnDemandThreshold = 10
	maxFoundDetailed         = 5
	maxFoundBrief            = 15
)

// ToolHandler executes a hub-managed tool with decoded JSON arguments.
type ToolHandler func(ctx context.Context, args map[string]any) (any, error)

// ToolSpec defines one tool aggregated behind the unified Aranea MCP Hub.
type ToolSpec struct {
	Server      string          `json:"server"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
	AlwaysLoad  bool            `json:"alwaysLoad,omitempty"` // _meta.anthropic/alwaysLoad & antigravity/alwaysLoad
	Disabled    bool            `json:"disabled,omitempty"`
	Handler     ToolHandler     `json:"-"`
}

// RouterName returns the canonical `<server>__<tool>` identifier (<=64 chars).
// Names longer than 64 chars get a deterministic 8-char SHA-256 suffix to avoid collisions.
func (t ToolSpec) RouterName() string {
	s := sanitizeIdent(t.Server)
	n := sanitizeIdent(t.Name)
	full := s + "__" + n
	if len(full) <= 64 {
		return full
	}
	sum := sha256.Sum256([]byte(t.Server + "\x00" + t.Name))
	return full[:55] + "_" + hex.EncodeToString(sum[:4])
}

// Hub aggregates multiple MCP servers and native Aranea tools behind a single
// Streamable HTTP MCP endpoint with CJK/English on-demand discovery and run_code batching.
type Hub struct {
	lg                loggateway.Logger
	onDemandThreshold int

	mu       sync.RWMutex
	tools    map[string]ToolSpec // routerName -> spec
	disabled map[string]bool     // routerName -> disabled (applies to static + dynamic tools)
	sources  []DynamicToolSource
}

// New constructs a unified MCP Hub.
func New(lg loggateway.Logger) *Hub {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &Hub{
		lg:                lg.With(loggateway.Domain("mcphub")),
		onDemandThreshold: DefaultOnDemandThreshold,
		tools:             make(map[string]ToolSpec),
		disabled:          make(map[string]bool),
	}
}

// Register adds or updates a tool in the hub.
func (h *Hub) Register(spec ToolSpec) error {
	if strings.TrimSpace(spec.Server) == "" || strings.TrimSpace(spec.Name) == "" {
		return errors.New("server and tool name are required")
	}
	if spec.Handler == nil {
		return errors.New("tool handler is required")
	}
	if len(spec.InputSchema) == 0 {
		spec.InputSchema = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	rname := spec.RouterName()
	h.mu.Lock()
	h.tools[rname] = spec
	h.mu.Unlock()
	return nil
}

// SetToolDisabled toggles a single static or dynamic tool off without unregistering its server.
func (h *Hub) SetToolDisabled(routerName string, disabled bool) {
	rn := strings.TrimSpace(routerName)
	if rn == "" {
		return
	}
	h.mu.Lock()
	if h.disabled == nil {
		h.disabled = make(map[string]bool)
	}
	if disabled {
		h.disabled[rn] = true
	} else {
		delete(h.disabled, rn)
	}
	if spec, ok := h.tools[rn]; ok {
		spec.Disabled = disabled
		h.tools[rn] = spec
	}
	h.mu.Unlock()
}

func (h *Hub) isToolDisabled(routerName string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.disabled[routerName] {
		return true
	}
	if spec, ok := h.tools[routerName]; ok && spec.Disabled {
		return true
	}
	return false
}

// ActiveTools returns sorted enabled tools (static + live dynamic sources).
func (h *Hub) ActiveTools() []ToolSpec {
	return h.ActiveToolsContext(context.Background())
}

// ListForClient returns the MCP tools/list payload for a client.
func (h *Hub) ListForClient(clientSelfSearches bool) []map[string]any {
	return h.ListForClientContext(context.Background(), clientSelfSearches)
}

// ListForClientContext builds the MCP tools/list payload using ctx for dynamic tool sources.
func (h *Hub) ListForClientContext(ctx context.Context, clientSelfSearches bool) []map[string]any {
	active := h.ActiveToolsContext(ctx)
	useOnDemand := !clientSelfSearches && len(active) > h.onDemandThreshold
	if !useOnDemand {
		out := make([]map[string]any, 0, len(active)+1)
		for _, t := range active {
			out = append(out, formatMCPTool(t))
		}
		if len(active) > 0 {
			out = append(out, runCodeToolDecl())
		}
		return out
	}

	out := []map[string]any{
		findToolsDecl(active),
		callToolDecl(),
		runCodeToolDecl(),
	}
	for _, t := range active {
		if t.AlwaysLoad {
			out = append(out, formatMCPTool(t))
		}
	}
	return out
}

// CallTool resolves a tool by exact router name or unambiguous short/suffix name.
func (h *Hub) CallTool(ctx context.Context, name string, args map[string]any) (any, error) {
	name = strings.TrimSpace(name)
	if name == "find_tools" {
		q, _ := args["query"].(string)
		srv, _ := args["server"].(string)
		return h.SearchToolsContext(ctx, q, srv), nil
	}
	if name == "call_tool" {
		target, _ := args["name"].(string)
		target = strings.TrimSpace(target)
		if target == "" {
			return nil, errors.New("call_tool requires non-empty target tool name")
		}
		if target == "call_tool" || target == "run_code" {
			return nil, fmt.Errorf("recursive invocation of %q via call_tool is not permitted", target)
		}
		subArgs := normalizeArgsObject(args["arguments"])
		return h.CallTool(ctx, target, subArgs)
	}
	if name == "run_code" {
		return h.RunCodePipeline(ctx, args)
	}

	spec, err := h.resolveToolContext(ctx, name)
	if err != nil {
		return nil, err
	}
	if spec.Disabled || h.isToolDisabled(spec.RouterName()) {
		return nil, fmt.Errorf("tool %q is disabled", spec.RouterName())
	}
	res, callErr := spec.Handler(ctx, args)
	if callErr != nil {
		h.lg.Warn("mcphub tool execution failed",
			loggateway.Str("tool", spec.RouterName()),
			loggateway.Err(callErr))
	}
	return res, callErr
}

func (h *Hub) resolveToolContext(ctx context.Context, name string) (ToolSpec, error) {
	h.mu.RLock()
	if spec, ok := h.tools[name]; ok {
		h.mu.RUnlock()
		return spec, nil
	}
	staticSnapshot := make([]ToolSpec, 0, len(h.tools))
	for _, spec := range h.tools {
		staticSnapshot = append(staticSnapshot, spec)
	}
	h.mu.RUnlock()

	if spec, matched, err := matchToolList(staticSnapshot, name); matched || err != nil {
		return spec, err
	}
	active := h.ActiveToolsContext(ctx)
	if spec, matched, err := matchToolList(active, name); matched || err != nil {
		return spec, err
	}
	return ToolSpec{}, fmt.Errorf("unknown tool %q", name)
}

func matchToolList(list []ToolSpec, name string) (ToolSpec, bool, error) {
	for _, spec := range list {
		if spec.RouterName() == name {
			return spec, true, nil
		}
	}
	lower := strings.ToLower(name)
	var matches []ToolSpec
	for _, spec := range list {
		rn := strings.ToLower(spec.RouterName())
		if rn == lower || strings.ToLower(spec.Name) == lower || strings.HasSuffix(lower, "__"+rn) {
			matches = append(matches, spec)
		}
	}
	if len(matches) == 0 {
		return ToolSpec{}, false, nil
	}
	if len(matches) == 1 {
		return matches[0], true, nil
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].RouterName() < matches[j].RouterName() })
	names := make([]string, 0, len(matches))
	for _, m := range matches {
		names = append(names, m.RouterName())
	}
	return ToolSpec{}, false, fmt.Errorf("ambiguous tool %q matches %s; specify full router name", name, strings.Join(names, ", "))
}

// ServeHTTP exposes JSON-RPC 2.0 Streamable HTTP MCP endpoint.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var rpcReq struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      any             `json:"id"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&rpcReq); err != nil {
		h.lg.Warn("mcphub rpc parse error", loggateway.Err(err))
		writeRPCError(w, nil, -32700, "parse error")
		return
	}
	switch rpcReq.Method {
	case "initialize":
		writeRPCResult(w, rpcReq.ID, map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": true}},
			"serverInfo":      map[string]any{"name": "aranea-mcp-hub", "version": "1.0.0"},
		})
	case "ping":
		writeRPCResult(w, rpcReq.ID, map[string]any{})
	case "tools/list":
		selfSearch := strings.EqualFold(r.URL.Query().Get("self_search"), "true")
		writeRPCResult(w, rpcReq.ID, map[string]any{"tools": h.ListForClientContext(r.Context(), selfSearch)})
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(rpcReq.Params, &p); err != nil {
			writeRPCError(w, rpcReq.ID, -32602, "invalid params")
			return
		}
		res, err := h.CallTool(r.Context(), p.Name, p.Arguments)
		if err != nil {
			writeRPCResult(w, rpcReq.ID, map[string]any{
				"isError": true,
				"content": []any{map[string]any{"type": "text", "text": err.Error()}},
			})
			return
		}
		b, merr := json.Marshal(res)
		if merr != nil {
			writeRPCError(w, rpcReq.ID, -32603, "failed to encode tool result")
			return
		}
		writeRPCResult(w, rpcReq.ID, map[string]any{
			"content": []any{map[string]any{"type": "text", "text": string(b)}},
		})
	default:
		writeRPCError(w, rpcReq.ID, -32601, "method not found")
	}
}

func formatMCPTool(t ToolSpec) map[string]any {
	var schema any
	_ = json.Unmarshal(t.InputSchema, &schema)
	m := map[string]any{
		"name":        t.RouterName(),
		"description": t.Description,
		"inputSchema": schema,
	}
	if t.AlwaysLoad {
		m["_meta"] = map[string]any{"anthropic/alwaysLoad": true, "antigravity/alwaysLoad": true}
	}
	return m
}

func findToolsDecl(active []ToolSpec) map[string]any {
	servers := map[string]bool{}
	for _, t := range active {
		servers[t.Server] = true
	}
	srvList := make([]string, 0, len(servers))
	for s := range servers {
		srvList = append(srvList, s)
	}
	sort.Strings(srvList)
	return map[string]any{
		"name":        "find_tools",
		"description": "Search available MCP tools across servers (" + strings.Join(srvList, ", ") + ") by English or CJK keywords.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query":  map[string]any{"type": "string", "description": "Keywords to search; empty lists all tool names"},
				"server": map[string]any{"type": "string", "description": "Optional server name filter"},
			},
		},
	}
}

func callToolDecl() map[string]any {
	return map[string]any{
		"name":        "call_tool",
		"description": "Invoke any hub tool discovered via find_tools by its router name.",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []string{"name"},
			"properties": map[string]any{
				"name":      map[string]any{"type": "string"},
				"arguments": map[string]any{"type": "object"},
			},
		},
	}
}

func runCodeToolDecl() map[string]any {
	return map[string]any{
		"name":        "run_code",
		"description": "Execute a bounded multi-step tool batching pipeline (max 8 concurrent calls, max 100 total calls, 50s timeout) and return filtered output without flooding context.",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []string{"steps"},
			"properties": map[string]any{
				"steps": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type":     "object",
						"required": []string{"id", "tool"},
						"properties": map[string]any{
							"id":        map[string]any{"type": "string"},
							"tool":      map[string]any{"type": "string"},
							"arguments": map[string]any{"type": "object"},
							"parallel":  map[string]any{"type": "boolean"},
						},
					},
				},
			},
		},
	}
}

func normalizeArgsObject(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	if s, ok := v.(string); ok {
		var m map[string]any
		if json.Unmarshal([]byte(s), &m) == nil {
			return m
		}
	}
	return map[string]any{}
}

func writeRPCResult(w http.ResponseWriter, id any, result any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func writeRPCError(w http.ResponseWriter, id any, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg},
	})
}
