package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"aranea-agents/internal/llmgateway"
	"aranea-agents/internal/mcphub"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"
)

func withTestAdminAuth(req *http.Request) *http.Request {
	ctx := auth.NewContext(req.Context(), &auth.Auth{UserID: 1, WorkspaceID: "ws-demo", Access: "admin"})
	ctx = workspace.WithContext(ctx, "ws-demo")
	return req.WithContext(ctx)
}

func TestExtensionsEndpointsEndToEnd(t *testing.T) {
	SetLLMGateway(llmgateway.New(
		llmgateway.NewRouter(),
		llmgateway.NewRedactor(llmgateway.RedactOptions{Mode: llmgateway.RedactModeMask, MaskSecrets: true}),
		llmgateway.NewMiddlewareChain(&llmgateway.ThinkTagsMiddleware{}),
		llmgateway.NewKeyStore([]byte("ext-test-secret")),
		loggateway.NewNoop(),
	))
	hub := mcphub.New(loggateway.NewNoop())
	SetMCPHub(hub)

	ep := NewExtensionsEndpoints(nil, loggateway.NewNoop())
	ep.registerDefaultHubTools(hub)

	// 1. Unauthenticated request must return 401; low-privilege user must return 403.
	unauthRec := httptest.NewRecorder()
	ep.handleOverview(unauthRec, httptest.NewRequest(http.MethodGet, "/v1/extensions/overview", nil))
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated request, got %d", unauthRec.Code)
	}
	lowPrivReq := httptest.NewRequest(http.MethodGet, "/v1/extensions/overview", nil)
	lowPrivReq = lowPrivReq.WithContext(auth.NewContext(lowPrivReq.Context(), &auth.Auth{UserID: 2, WorkspaceID: "ws-demo", Access: "viewer"}))
	lowPrivRec := httptest.NewRecorder()
	ep.handleOverview(lowPrivRec, lowPrivReq)
	if lowPrivRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer without coding.manage/admin, got %d", lowPrivRec.Code)
	}
	// ForceReset admin must also be blocked with 403 on both /v1/extensions/* and /mcp/hub/*.
	frReq := httptest.NewRequest(http.MethodGet, "/v1/extensions/overview", nil)
	frReq = frReq.WithContext(auth.NewContext(frReq.Context(), &auth.Auth{UserID: 3, WorkspaceID: "ws-demo", Access: "admin", ForceReset: true}))
	frRec := httptest.NewRecorder()
	ep.handleOverview(frRec, frReq)
	if frRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for ForceReset principal on extensions, got %d", frRec.Code)
	}
	frHubRec := httptest.NewRecorder()
	serveMCPHubHTTP(frHubRec, frReq)
	if frHubRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for ForceReset principal on mcp hub, got %d", frHubRec.Code)
	}

	// 2. Register compliant member -> 200; non-compliant auth -> 400.
	badRec := httptest.NewRecorder()
	ep.handleRegisterMember(badRec, withTestAdminAuth(httptest.NewRequest(http.MethodPost, "/v1/extensions/gateway/members",
		bytes.NewBufferString(`{"id":"bad","model":"m","base_url":"http://127.0.0.1:1","auth_kind":"consumer_oauth"}`))))
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-compliant auth kind, got %d", badRec.Code)
	}
	// Non-superadmin user (e.g. sysadmin) must be blocked (403) from registering local_model or unredacted upstream (P0-2).
	nonAdminReq := httptest.NewRequest(http.MethodPost, "/v1/extensions/gateway/members",
		bytes.NewBufferString(`{"id":"loc","model":"m","base_url":"http://127.0.0.1:11434","auth_kind":"local_model"}`))
	nonAdminReq = nonAdminReq.WithContext(workspace.WithContext(
		auth.NewContext(nonAdminReq.Context(), &auth.Auth{UserID: 4, WorkspaceID: "ws-demo", Roles: []string{"sysadmin"}}),
		"ws-demo",
	))
	nonAdminRec := httptest.NewRecorder()
	ep.handleRegisterMember(nonAdminRec, nonAdminReq)
	if nonAdminRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-superadmin local_model registration, got %d", nonAdminRec.Code)
	}
	// Downgraded account with stale Access=admin + explicit viewer role must also be blocked (403).
	downgradedReq := httptest.NewRequest(http.MethodGet, "/v1/extensions/overview", nil)
	downgradedReq = downgradedReq.WithContext(auth.NewContext(downgradedReq.Context(), &auth.Auth{UserID: 5, WorkspaceID: "ws-demo", Access: "admin", Roles: []string{"viewer"}}))
	downgradedRec := httptest.NewRecorder()
	ep.handleOverview(downgradedRec, downgradedReq)
	if downgradedRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for downgraded viewer with stale Access=admin, got %d", downgradedRec.Code)
	}

	okRec := httptest.NewRecorder()
	ep.handleRegisterMember(okRec, withTestAdminAuth(httptest.NewRequest(http.MethodPost, "/v1/extensions/gateway/members",
		bytes.NewBufferString(`{"id":"ds-v4","provider_name":"deepseek","protocol":"openai-chat","model":"deepseek-chat","base_url":"https://api.deepseek.com","auth_kind":"api_key"}`))))
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 registering compliant member, got %d: %s", okRec.Code, okRec.Body.String())
	}

	// 3. Issue virtual gateway key -> returns arn-gw- token + fleet_env.
	keyRec := httptest.NewRecorder()
	ep.handleIssueVirtualKey(keyRec, withTestAdminAuth(httptest.NewRequest(http.MethodPost, "/v1/extensions/gateway/keys",
		bytes.NewBufferString(`{"agent_key":"claude","budget_micro_usd":100000,"ttl_minutes":60}`))))
	if keyRec.Code != http.StatusOK || !strings.Contains(keyRec.Body.String(), "arn-gw-") {
		t.Fatalf("expected issued virtual key, got %d: %s", keyRec.Code, keyRec.Body.String())
	}

	// 4. MCP Hub search finds seeded tools.
	searchRec := httptest.NewRecorder()
	ep.handleMCPHubSearch(searchRec, withTestAdminAuth(httptest.NewRequest(http.MethodPost, "/v1/extensions/mcphub/search",
		bytes.NewBufferString(`{"query":"gateway status"}`))))
	if searchRec.Code != http.StatusOK || !strings.Contains(searchRec.Body.String(), "aranea_gateway__gateway_status") {
		t.Fatalf("expected mcp hub search match, got %d: %s", searchRec.Code, searchRec.Body.String())
	}

	// 5. Discussion format recommendation + Lockdown outbound check + Overview.
	discRec := httptest.NewRecorder()
	ep.handleDiscussionRecommend(discRec, withTestAdminAuth(httptest.NewRequest(http.MethodPost, "/v1/extensions/discussion/recommend",
		bytes.NewBufferString(`{"topic":"起草一份统一网关 RFC 文档","summary":"采用四协议互转"}`))))
	if discRec.Code != http.StatusOK || !strings.Contains(discRec.Body.String(), `"review"`) {
		t.Fatalf("unexpected discussion recommend: %d %s", discRec.Code, discRec.Body.String())
	}

	lockRec := httptest.NewRecorder()
	ep.handleLockdownVerify(lockRec, withTestAdminAuth(httptest.NewRequest(http.MethodPost, "/v1/extensions/lockdown/verify",
		bytes.NewBufferString(`{"agent":"claude","platform":"feishu","sample_text":"<at user_id=\"all\"> sk-proj-TestSecretKey1234567890"}`))))
	if lockRec.Code != http.StatusOK || !strings.Contains(lockRec.Body.String(), `"redacted":true`) {
		t.Fatalf("unexpected lockdown verify: %d %s", lockRec.Code, lockRec.Body.String())
	}

	ovRec := httptest.NewRecorder()
	ep.handleOverview(ovRec, withTestAdminAuth(httptest.NewRequest(http.MethodGet, "/v1/extensions/overview", nil)))
	if ovRec.Code != http.StatusOK {
		t.Fatalf("overview failed: %d %s", ovRec.Code, ovRec.Body.String())
	}
	var ov map[string]any
	if err := json.Unmarshal(ovRec.Body.Bytes(), &ov); err != nil || ov["workspace_id"] != "ws-demo" {
		t.Fatalf("unexpected overview payload: %s", ovRec.Body.String())
	}
}
