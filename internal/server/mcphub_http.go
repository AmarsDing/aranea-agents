package server

import (
	"net/http"
	"sync/atomic"

	"aranea-agents/internal/mcphub"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
)

var (
	activeMCPHub atomic.Pointer[mcphub.Hub]
	mcpHubLogger atomic.Pointer[loggateway.Logger]
)

// SetMCPHub sets the active unified MCP Hub mounted at /mcp/hub/*.
func SetMCPHub(h *mcphub.Hub) { activeMCPHub.Store(h) }

// ActiveMCPHub returns the mounted MCP Hub.
func ActiveMCPHub() *mcphub.Hub { return activeMCPHub.Load() }

func requireMCPHubAccess(w http.ResponseWriter, r *http.Request) bool {
	principal, ok := auth.FromContext(r.Context())
	if !ok || principal == nil {
		logMCPHubWarn("mcphub unauthorized access rejected", loggateway.Str("path", r.URL.Path))
		writeExtError(w, http.StatusUnauthorized, "authentication required")
		return false
	}
	if principal.ForceReset {
		logMCPHubWarn("mcphub force_reset principal rejected", loggateway.Int64("user_id", int64(principal.UserID)))
		writeExtError(w, http.StatusForbidden, "password reset required before accessing mcp hub")
		return false
	}
	if !principal.HasAdminAccess() &&
		!principal.HasPermission("coding.manage") &&
		!principal.HasPermission("mcp.manage") {
		logMCPHubWarn("mcphub forbidden access rejected", loggateway.Int64("user_id", int64(principal.UserID)), loggateway.Str("path", r.URL.Path))
		writeExtError(w, http.StatusForbidden, "admin, coding.manage, or mcp.manage permission required")
		return false
	}
	return true
}

func logMCPHubWarn(msg string, fields ...loggateway.Field) {
	if lp := mcpHubLogger.Load(); lp != nil && *lp != nil {
		(*lp).Warn(msg, fields...)
	}
}

func serveMCPHubHTTP(w http.ResponseWriter, r *http.Request) {
	if !requireMCPHubAccess(w, r) {
		return
	}
	if cur := activeMCPHub.Load(); cur != nil {
		cur.ServeHTTP(w, r)
		return
	}
	http.Error(w, "mcp hub unavailable", http.StatusServiceUnavailable)
}

// registerMCPHubRoutes mounts /mcp/hub/* onto Kratos HTTP with ForceReset + RBAC enforcement.
func registerMCPHubRoutes(srv *kratoshttp.Server, lg loggateway.Logger) {
	if srv == nil {
		return
	}
	if lg != nil {
		scoped := lg.With(loggateway.Domain("mcphub_http"))
		mcpHubLogger.Store(&scoped)
	}
	if activeMCPHub.Load() == nil {
		activeMCPHub.Store(mcphub.New(lg))
	}
	srv.HandlePrefix("/mcp/hub/", http.HandlerFunc(serveMCPHubHTTP))
}
