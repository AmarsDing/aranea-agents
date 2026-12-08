package server

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"aranea-agents/internal/mcphub"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"
)

func TestMCPHubHTTPRBACEnforcement(t *testing.T) {
	prev := ActiveMCPHub()
	defer SetMCPHub(prev)

	hub := mcphub.New(loggateway.NewNoop())
	_ = hub.Register(mcphub.ToolSpec{
		Server:      "aranea_gateway",
		Name:        "gateway_status",
		Description: "Check gateway status",
		Handler: func(_ context.Context, _ map[string]any) (any, error) {
			return map[string]any{"active": true}, nil
		},
	})
	SetMCPHub(hub)

	newReq := func(principal *auth.Auth) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/mcp/hub/claude", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		if principal != nil {
			req = req.WithContext(auth.NewContext(req.Context(), principal))
		}
		return req
	}

	// 1. Unauthenticated -> 401
	recUnauth := httptest.NewRecorder()
	serveMCPHubHTTP(recUnauth, newReq(nil))
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated request, got %d", recUnauth.Code)
	}

	// 2. Viewer without coding.manage or mcp.manage -> 403
	recViewer := httptest.NewRecorder()
	serveMCPHubHTTP(recViewer, newReq(&auth.Auth{UserID: 2, WorkspaceID: "ws-1", Access: "viewer"}))
	if recViewer.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer, got %d: %s", recViewer.Code, recViewer.Body.String())
	}

	// 3. Authorized roles/permissions -> 200
	cases := []struct {
		name      string
		principal *auth.Auth
	}{
		{"admin", &auth.Auth{UserID: 1, WorkspaceID: "ws-1", Access: "admin"}},
		{"sysadmin_coding_manage", &auth.Auth{UserID: 3, WorkspaceID: "ws-1", Access: "member", Roles: []string{"sysadmin"}}},
		{"superadmin_mcp_manage", &auth.Auth{UserID: 4, WorkspaceID: "ws-1", Access: "member", Roles: []string{"superadmin"}}},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		serveMCPHubHTTP(rec, newReq(tc.principal))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "aranea_gateway__gateway_status") {
			t.Fatalf("%s: expected 200 with tool list, got %d: %s", tc.name, rec.Code, rec.Body.String())
		}
	}
}
