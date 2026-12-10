package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"aranea-agents/internal/biz/discussion"
	"aranea-agents/internal/biz/fleet"
	"aranea-agents/internal/biz/sourceauto"
	"aranea-agents/internal/llmgateway"
	"aranea-agents/internal/mcphub"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
)

// ExtensionsEndpoints exposes authenticated management HTTP APIs (/v1/extensions/*)
// unifying the 4 open-source inspired layers (LLM Gateway + MCP Hub, Fleet Phase 3,
// Source Auto-Investigation + IM Lockdown, Structured Discussion + Cross-CLI Handoff).
type ExtensionsEndpoints struct {
	fleetUC *fleet.Usecase
	savings *fleet.SmallModelSavingsLedger
	lg      loggateway.Logger
}

// NewExtensionsEndpoints constructs the management endpoints handler.
func NewExtensionsEndpoints(fleetUC *fleet.Usecase, lg loggateway.Logger) *ExtensionsEndpoints {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &ExtensionsEndpoints{
		fleetUC: fleetUC,
		savings: fleet.NewSmallModelSavingsLedger(),
		lg:      lg.With(loggateway.Domain("extensions_http")),
	}
}

// RegisterOnKratos mounts /v1/extensions/* under standard Kratos auth + workspace filters.
func (e *ExtensionsEndpoints) RegisterOnKratos(srv *kratoshttp.Server) {
	if e == nil || srv == nil {
		return
	}
	if hub := ActiveMCPHub(); hub != nil {
		e.registerDefaultHubTools(hub)
	}
	srv.HandleFunc("/v1/extensions/overview", e.handleOverview)
	srv.HandleFunc("/v1/extensions/gateway/members", e.handleRegisterMember)
	srv.HandleFunc("/v1/extensions/gateway/groups", e.handleRegisterGroup)
	srv.HandleFunc("/v1/extensions/gateway/keys", e.handleIssueVirtualKey)
	srv.HandleFunc("/v1/extensions/mcphub/search", e.handleMCPHubSearch)
	srv.HandleFunc("/v1/extensions/fleet/checkpoints", e.handleCheckpoints)
	srv.HandleFunc("/v1/extensions/fleet/quota-pace", e.handleQuotaPace)
	srv.HandleFunc("/v1/extensions/fleet/presets", e.handleFleetPresets)
	srv.HandleFunc("/v1/extensions/discussion/recommend", e.handleDiscussionRecommend)
	srv.HandleFunc("/v1/extensions/handoff/preview", e.handleHandoffPreview)
	srv.HandleFunc("/v1/extensions/sourceauto/simulate", e.handleSourceAutoSimulate)
	srv.HandleFunc("/v1/extensions/lockdown/verify", e.handleLockdownVerify)
}

func (e *ExtensionsEndpoints) registerDefaultHubTools(hub *mcphub.Hub) {
	_ = hub.Register(mcphub.ToolSpec{
		Server:      "aranea_gateway",
		Name:        "gateway_status",
		Description: "Inspect registered compliance AI gateway models, middleware telemetry, and redaction status.",
		AlwaysLoad:  true,
		Handler: func(ctx context.Context, _ map[string]any) (any, error) {
			gw := ActiveLLMGateway()
			if gw == nil {
				return map[string]any{"active": false}, nil
			}
			wsID := strings.TrimSpace(workspace.IDFromContext(ctx))
			return map[string]any{
				"active": true,
				"models": gw.Router().ListModelsForWorkspace(wsID),
			}, nil
		},
	})
	_ = hub.Register(mcphub.ToolSpec{
		Server:      "aranea_fleet",
		Name:        "list_worktree_checkpoints",
		Description: "List active Fleet Git worktree progress checkpoints and branch statuses.",
		Handler: func(ctx context.Context, _ map[string]any) (any, error) {
			if e.fleetUC == nil {
				return []fleet.WorktreeCheckpoint{}, nil
			}
			wsID := strings.TrimSpace(workspace.IDFromContext(ctx))
			all, err := e.fleetUC.ListCheckpoints(ctx)
			if err != nil {
				return nil, err
			}
			return filterCheckpointsByWorkspace(all, wsID), nil
		},
	})
	_ = hub.Register(mcphub.ToolSpec{
		Server:      "aranea_collab",
		Name:        "recommend_discussion_format",
		Description: "Recommend multi-agent group discussion format (roundtable, draft-review, or split-research) for a topic.",
		Handler: func(_ context.Context, args map[string]any) (any, error) {
			topic, _ := args["topic"].(string)
			fmtKind, reason := discussion.RecommendFormat(topic)
			return map[string]any{"format": fmtKind, "reason": reason}, nil
		},
	})
}

func (e *ExtensionsEndpoints) requireAuthenticatedAdmin(w http.ResponseWriter, r *http.Request) (*auth.Auth, string, bool) {
	principal, ok := auth.FromContext(r.Context())
	if !ok || principal == nil {
		e.lg.Warn("extensions endpoint unauthorized request", loggateway.Str("path", r.URL.Path))
		writeExtError(w, http.StatusUnauthorized, "authentication required")
		return nil, "", false
	}
	if principal.ForceReset {
		e.lg.Warn("extensions endpoint blocked force_reset principal",
			loggateway.Int64("user_id", int64(principal.UserID)),
			loggateway.Str("path", r.URL.Path))
		writeExtError(w, http.StatusForbidden, "password reset required")
		return nil, "", false
	}
	if !principal.HasPermission("coding.manage") &&
		!principal.HasPermission("system.setting") {
		e.lg.Warn("extensions endpoint permission denied",
			loggateway.Int64("user_id", int64(principal.UserID)),
			loggateway.Str("path", r.URL.Path))
		writeExtError(w, http.StatusForbidden, "admin or coding.manage permission required")
		return nil, "", false
	}
	wsID := strings.TrimSpace(workspace.IDFromContext(r.Context()))
	if wsID == "" {
		wsID = strings.TrimSpace(principal.WorkspaceID)
	}
	if wsID == "" {
		wsID = "default"
	}
	return principal, wsID, true
}

func (e *ExtensionsEndpoints) handleOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeExtError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	_, wsID, ok := e.requireAuthenticatedAdmin(w, r)
	if !ok {
		return
	}

	gwInfo := map[string]any{"active": false, "models": []string{}, "recent_requests": 0, "total_cost_micro": int64(0), "redacted_hits": 0}
	if gw := ActiveLLMGateway(); gw != nil {
		recent := gw.RecentUsage(100)
		var cost int64
		var redHits, reqCount int
		for _, ev := range recent {
			if ev.WorkspaceID == wsID {
				reqCount++
				cost += ev.CostMicroUSD
				redHits += ev.Timing.RedactedCount
			}
		}
		gwInfo = map[string]any{
			"active":           true,
			"models":           gw.Router().ListModelsForWorkspace(wsID),
			"recent_requests":  reqCount,
			"total_cost_micro": cost,
			"redacted_hits":    redHits,
		}
	}

	hubInfo := map[string]any{"active": false, "tool_count": 0, "on_demand_threshold": mcphub.DefaultOnDemandThreshold}
	if hub := ActiveMCPHub(); hub != nil {
		tools := hub.ActiveToolsContext(r.Context())
		names := make([]string, 0, len(tools))
		for _, t := range tools {
			names = append(names, t.RouterName())
		}
		hubInfo = map[string]any{
			"active":              true,
			"tool_count":          len(tools),
			"on_demand_threshold": mcphub.DefaultOnDemandThreshold,
			"tools":               names,
		}
	}

	var checkpoints []fleet.WorktreeCheckpoint
	if e.fleetUC != nil {
		allCP, _ := e.fleetUC.ListCheckpoints(r.Context())
		checkpoints = filterCheckpointsByWorkspace(allCP, wsID)
	}
	if checkpoints == nil {
		checkpoints = []fleet.WorktreeCheckpoint{}
	}

	writeExtJSON(w, http.StatusOK, map[string]any{
		"workspace_id": wsID,
		"gateway":      gwInfo,
		"mcphub":       hubInfo,
		"fleet_phase3": map[string]any{
			"checkpoints":      checkpoints,
			"hibernation_idle": fleet.DefaultHibernationIdleWindow.String(),
			"savings_summary":  e.savings.SummaryForWorkspace(wsID),
			"resumable_agents": []string{"claude", "codex", "gemini", "opencode", "antigravity"},
		},
		"duty_engine": map[string]any{
			"max_daily_claims":        sourceauto.DefaultDailyClaimsPerSource,
			"max_questions_per_cycle": sourceauto.MaxQuestionsPerCycle,
			"max_rework_cycles":       sourceauto.MaxReworkCycles,
			"max_pr_handbacks":        sourceauto.MaxPRHandbacks,
			"observation_days":        int(sourceauto.MaxObservationWindow.Hours() / 24),
			"reconcile_minutes":       int(sourceauto.ReconcileInterval.Minutes()),
			"lockdown_agents":         []string{"claude", "codex"},
		},
	})
}

func (e *ExtensionsEndpoints) handleRegisterMember(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		e.handleListMembers(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeExtError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	principal, wsID, ok := e.requireAuthenticatedAdmin(w, r)
	if !ok {
		return
	}
	gw := ActiveLLMGateway()
	if gw == nil {
		writeExtError(w, http.StatusServiceUnavailable, "llm gateway not initialized")
		return
	}
	var in struct {
		ID             string                    `json:"id"`
		ProviderName   string                    `json:"provider_name"`
		Protocol       llmgateway.Protocol       `json:"protocol"`
		BaseURL        string                    `json:"base_url"`
		APIKey         string                    `json:"api_key"`
		Model          string                    `json:"model"`
		AuthKind       llmgateway.AuthSourceKind `json:"auth_kind"`
		Unredacted     bool                      `json:"unredacted"`
		RPM            int                       `json:"rpm"`
		InputMicroUSD  int64                     `json:"input_micro_usd"`
		OutputMicroUSD int64                     `json:"output_micro_usd"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeExtError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	// Restrict local_model (loopback dial) and unredacted bypass strictly to platform superadmins (P0-2).
	if (in.AuthKind == llmgateway.AuthLocalModel || in.Unredacted) && !principal.HasPermission("*") {
		e.lg.Warn("extensions blocked non-superadmin local_model/unredacted member registration",
			loggateway.Int64("user_id", int64(principal.UserID)),
			loggateway.Str("auth_kind", string(in.AuthKind)))
		writeExtError(w, http.StatusForbidden, "platform superadmin role required for local_model or unredacted upstream")
		return
	}
	if in.Protocol == "" {
		in.Protocol = llmgateway.ProtoOpenAIChat
	}
	err := gw.Router().RegisterMember(llmgateway.UpstreamMember{
		ID:           strings.TrimSpace(in.ID),
		WorkspaceID:  wsID,
		ProviderName: strings.TrimSpace(in.ProviderName),
		Protocol:     in.Protocol,
		BaseURL:      strings.TrimSpace(in.BaseURL),
		APIKey:       strings.TrimSpace(in.APIKey),
		Model:        strings.TrimSpace(in.Model),
		AuthKind:     in.AuthKind,
		Unredacted:   in.Unredacted,
		RPM:          in.RPM,
		Pricing: llmgateway.MemberPricing{
			InputMicroUSD:  in.InputMicroUSD,
			OutputMicroUSD: in.OutputMicroUSD,
		},
	})
	if err != nil {
		writeGatewayMutationError(w, err)
		return
	}
	writeExtJSON(w, http.StatusOK, map[string]any{"ok": true, "models": gw.Router().ListModelsForWorkspace(wsID)})
}

func (e *ExtensionsEndpoints) handleRegisterGroup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeExtError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	_, wsID, ok := e.requireAuthenticatedAdmin(w, r)
	if !ok {
		return
	}
	gw := ActiveLLMGateway()
	if gw == nil {
		writeExtError(w, http.StatusServiceUnavailable, "llm gateway not initialized")
		return
	}
	var in struct {
		ID            string                     `json:"id"`
		Strategy      llmgateway.RoutingStrategy `json:"strategy"`
		Members       []string                   `json:"members"`
		CacheSticky   bool                       `json:"cache_sticky"`
		IntentRouting bool                       `json:"intent_routing"`
		FastMemberID  string                     `json:"fast_member_id"`
		StrongMember  string                     `json:"strong_member_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeExtError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	err := gw.Router().RegisterGroup(llmgateway.RoutingGroup{
		ID:            strings.TrimSpace(in.ID),
		WorkspaceID:   wsID,
		Strategy:      in.Strategy,
		Members:       in.Members,
		CacheSticky:   in.CacheSticky,
		IntentRouting: in.IntentRouting,
		FastMemberID:  strings.TrimSpace(in.FastMemberID),
		StrongMember:  strings.TrimSpace(in.StrongMember),
	})
	if err != nil {
		writeGatewayMutationError(w, err)
		return
	}
	writeExtJSON(w, http.StatusOK, map[string]any{"ok": true, "models": gw.Router().ListModelsForWorkspace(wsID)})
}

func (e *ExtensionsEndpoints) handleIssueVirtualKey(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeExtError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	_, wsID, ok := e.requireAuthenticatedAdmin(w, r)
	if !ok {
		return
	}
	gw := ActiveLLMGateway()
	if gw == nil {
		writeExtError(w, http.StatusServiceUnavailable, "llm gateway not initialized")
		return
	}
	var in struct {
		TaskID         string                `json:"task_id"`
		AgentKey       string                `json:"agent_key"`
		AllowedModels  []string              `json:"allowed_models"`
		BudgetMicroUSD int64                 `json:"budget_micro_usd"`
		TTLMinutes     int                   `json:"ttl_minutes"`
		Purpose        llmgateway.KeyPurpose `json:"purpose"` // "" 平台 / coding_cli / lan
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeExtError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	ttl := time.Duration(in.TTLMinutes) * time.Minute
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	vk, err := gw.Keys().IssueFor(in.Purpose, wsID, strings.TrimSpace(in.TaskID), strings.TrimSpace(in.AgentKey), in.AllowedModels, in.BudgetMicroUSD, ttl)
	if err != nil {
		writeGatewayMutationError(w, err)
		return
	}
	scheme := "http://"
	if r.TLS != nil {
		scheme = "https://"
	}
	cleanHost := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "").Replace(r.Host))
	if cleanHost == "" {
		cleanHost = "127.0.0.1:8810"
	}
	baseURL := scheme + cleanHost
	writeExtJSON(w, http.StatusOK, map[string]any{
		"id":               vk.ID,
		"token":            vk.Token,
		"workspace_id":     vk.WorkspaceID,
		"budget_micro_usd": vk.BudgetMicroUSD,
		"expires_at":       vk.ExpiresAt,
		"purpose":          vk.Purpose,
		"fleet_env":        llmgateway.FleetGatewayEnv(baseURL, vk.Token),
	})
}

// filterCheckpointsByWorkspace fails closed when wsID is empty and strictly matches
// TenantWorkspaceID (or legacy CLI checkpoints without TenantWorkspaceID only for "default").
func filterCheckpointsByWorkspace(items []fleet.WorktreeCheckpoint, wsID string) []fleet.WorktreeCheckpoint {
	wsID = strings.TrimSpace(wsID)
	if wsID == "" {
		return []fleet.WorktreeCheckpoint{}
	}
	out := make([]fleet.WorktreeCheckpoint, 0, len(items))
	for _, cp := range items {
		tenant := strings.TrimSpace(cp.TenantWorkspaceID)
		if tenant == wsID || (tenant == "" && wsID == "default") {
			out = append(out, cp)
		}
	}
	return out
}

func writeExtJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeGatewayMutationError(w http.ResponseWriter, err error) {
	if errors.Is(err, llmgateway.ErrPersistenceFailed) {
		writeExtError(w, http.StatusInternalServerError, "failed to persist gateway configuration")
		return
	}
	writeExtError(w, http.StatusBadRequest, err.Error())
}

func writeExtError(w http.ResponseWriter, status int, msg string) {
	writeExtJSON(w, status, map[string]any{"error": msg})
}

// gatewayMemberView 是网关成员的只读视图（不含 Key）：用途、个人专属、额度读数与网关自记用量。
type gatewayMemberView struct {
	ID             string                    `json:"id"`
	ProviderName   string                    `json:"provider_name"`
	Model          string                    `json:"model"`
	Protocol       llmgateway.Protocol       `json:"protocol"`
	AuthKind       llmgateway.AuthSourceKind `json:"auth_kind"`
	Shared         bool                      `json:"shared"` // 平台共享（非本工作区登记）
	Policy         llmgateway.MemberPolicy   `json:"policy"`
	RemainingRatio *float64                  `json:"remaining_ratio,omitempty"` // 读数新鲜时才给
	WindowResetAt  *time.Time                `json:"window_reset_at,omitempty"`
	Usage          llmgateway.MemberUsage    `json:"usage"`
}

func (e *ExtensionsEndpoints) handleListMembers(w http.ResponseWriter, r *http.Request) {
	_, wsID, ok := e.requireAuthenticatedAdmin(w, r)
	if !ok {
		return
	}
	gw := ActiveLLMGateway()
	if gw == nil {
		writeExtError(w, http.StatusServiceUnavailable, "llm gateway not initialized")
		return
	}
	rt := gw.Router()
	members := rt.MembersForWorkspace(wsID)
	out := make([]gatewayMemberView, 0, len(members))
	now := time.Now()
	for _, m := range members {
		v := gatewayMemberView{
			ID: m.ID, ProviderName: m.ProviderName, Model: m.Model, Protocol: m.Protocol,
			AuthKind: m.AuthKind, Shared: m.WorkspaceID == "", Policy: m.Policy,
			Usage: rt.MemberUsage(m.WorkspaceID, m.ID),
		}
		if !m.Policy.QuotaUpdatedAt.IsZero() && now.Sub(m.Policy.QuotaUpdatedAt) < 30*time.Minute {
			ratio := m.RemainingRatio
			v.RemainingRatio = &ratio
			if !m.WindowResetAt.IsZero() {
				at := m.WindowResetAt
				v.WindowResetAt = &at
			}
		}
		out = append(out, v)
	}
	writeExtJSON(w, http.StatusOK, map[string]any{"members": out})
}

func (e *ExtensionsEndpoints) handleFleetPresets(w http.ResponseWriter, r *http.Request) {
	principal, _, ok := e.requireAuthenticatedAdmin(w, r)
	if !ok {
		return
	}
	if !principal.HasPermission("coding.manage") {
		writeExtError(w, http.StatusForbidden, "coding.manage permission required")
		return
	}

	switch r.Method {
	case http.MethodGet:
		writeExtJSON(w, http.StatusOK, map[string]any{
			"cli_root": fleet.CLIRoot(),
			"items":    fleet.ListPresetConfigs(),
		})
	case http.MethodPost, http.MethodPut:
		var body fleet.AgentPreset
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
			writeExtError(w, http.StatusBadRequest, "invalid preset JSON: "+err.Error())
			return
		}
		saved, err := fleet.UpsertCustomPreset(body)
		if err != nil {
			writeExtError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeExtJSON(w, http.StatusOK, map[string]any{"preset": saved})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if err := fleet.DeleteCustomPreset(id); err != nil {
			writeExtError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeExtJSON(w, http.StatusOK, map[string]any{"deleted": id})
	default:
		writeExtError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
