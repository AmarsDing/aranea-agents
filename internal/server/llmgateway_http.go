package server

import (
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"aranea-agents/internal/biz/fleet"
	"aranea-agents/internal/llmgateway"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
)

// SavingsLedger exposes the shared SmallModelSavingsLedger displayed by /v1/extensions/overview
// so cmd/admin startup can wire llmgateway's UsageSink directly into it.
func (e *ExtensionsEndpoints) SavingsLedger() *fleet.SmallModelSavingsLedger {
	if e == nil {
		return nil
	}
	return e.savings
}

var (
	activeLLMGateway          atomic.Pointer[llmgateway.Gateway]
	activeExtensionsEndpoints atomic.Pointer[ExtensionsEndpoints]
)

// SetActiveExtensionsEndpoints registers the mounted /v1/extensions/* handler
// so cmd/admin startup can wire llmgateway's usage sink into its shared savings ledger.
func SetActiveExtensionsEndpoints(ep *ExtensionsEndpoints) { activeExtensionsEndpoints.Store(ep) }

// ActiveExtensionsEndpoints returns the currently mounted /v1/extensions/* handler.
func ActiveExtensionsEndpoints() *ExtensionsEndpoints { return activeExtensionsEndpoints.Load() }

// SetLLMGateway registers the active compliance AI Gateway instance mounted at /gw/*.
func SetLLMGateway(gw *llmgateway.Gateway) { activeLLMGateway.Store(gw) }

// ActiveLLMGateway returns the currently mounted gateway (may be nil before initialization).
func ActiveLLMGateway() *llmgateway.Gateway { return activeLLMGateway.Load() }

// registerLLMGatewayRoutes mounts /gw/* endpoints onto Kratos HTTP without altering Wire signatures.
// Authentication is enforced inside llmgateway via short-lived HMAC virtual gateway keys.
func registerLLMGatewayRoutes(srv *kratoshttp.Server, lg loggateway.Logger) {
	if srv == nil {
		return
	}
	gw := activeLLMGateway.Load()
	if gw == nil {
		gw = llmgateway.New(
			llmgateway.NewRouter(),
			llmgateway.NewRedactor(llmgateway.RedactOptions{
				Mode:        llmgateway.RedactModeMask,
				MaskSecrets: true,
				MaskPII:     false,
			}),
			llmgateway.NewMiddlewareChain(&llmgateway.ThinkTagsMiddleware{}),
			llmgateway.NewKeyStore(nil),
			lg,
		)
		if rawHosts := strings.TrimSpace(os.Getenv("ARANEA_GATEWAY_ALLOWED_HOSTS")); rawHosts != "" {
			gw.SetAllowedHosts(strings.Split(rawHosts, ",")...)
		}
		activeLLMGateway.Store(gw)
	}
	fleet.SetGatewayPort(fleetGatewayPort{})
	auth.RegisterNoAuthPathPrefix("/gw/")
	srv.HandlePrefix("/gw/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cur := activeLLMGateway.Load(); cur != nil {
			cur.ServeHTTP(w, r)
			return
		}
		http.Error(w, "gateway unavailable", http.StatusServiceUnavailable)
	}))
}

// fleetGatewayPort 让运行台给接网关的编码工具发「编码命令行」用途的短期密钥（每次取当前网关）。
type fleetGatewayPort struct{}

func gatewayWorkspace(ws string) string {
	if ws = strings.TrimSpace(ws); ws == "" {
		return "default"
	}
	return ws
}

func (fleetGatewayPort) IssueCodingKey(workspaceID, taskID, agent string, models []string, ttl time.Duration) (string, string, error) {
	gw := activeLLMGateway.Load()
	if gw == nil {
		return "", "", errors.New("llm gateway not initialized")
	}
	vk, err := gw.Keys().IssueFor(llmgateway.PurposeCodingCLI, gatewayWorkspace(workspaceID), taskID, agent, models, 0, ttl)
	if err != nil {
		return "", "", err
	}
	return vk.ID, vk.Token, nil
}

func (fleetGatewayPort) RevokeKey(keyID string) {
	if gw := activeLLMGateway.Load(); gw != nil {
		_ = gw.Keys().Revoke(keyID)
	}
}

func (fleetGatewayPort) HasModel(workspaceID, model string) bool {
	gw := activeLLMGateway.Load()
	return gw != nil && slices.Contains(gw.Router().ListModelsForWorkspace(gatewayWorkspace(workspaceID)), strings.TrimSpace(model))
}

func (fleetGatewayPort) Choices(workspaceID string) []fleet.GatewayChoice {
	gw := activeLLMGateway.Load()
	if gw == nil {
		return nil
	}
	ws := gatewayWorkspace(workspaceID)
	rt := gw.Router()
	now := time.Now()
	var out []fleet.GatewayChoice
	for _, m := range rt.MembersForWorkspace(ws) {
		c := fleet.GatewayChoice{
			ID: m.ID, Kind: "member", AuthKind: string(m.AuthKind),
			Label:        strings.Trim(strings.TrimSpace(m.ProviderName)+" · "+m.Model, " ·"),
			Plan:         m.Policy.Scope == llmgateway.ScopeCodingCLI,
			RemainingPct: -1,
			Tokens5h:     rt.MemberUsage(m.WorkspaceID, m.ID).Tokens5h,
		}
		if !m.Policy.QuotaUpdatedAt.IsZero() && now.Sub(m.Policy.QuotaUpdatedAt) < 30*time.Minute {
			c.RemainingPct = int(m.RemainingRatio*100 + 0.5)
			if !m.WindowResetAt.IsZero() {
				c.ResetAt = m.WindowResetAt.UTC().Format(time.RFC3339)
			}
		}
		out = append(out, c)
	}
	for _, g := range rt.GroupsForWorkspace(ws) {
		out = append(out, fleet.GatewayChoice{
			ID: g.ID, Kind: "group", Label: g.ID, RemainingPct: -1,
			Members: g.Members, Strategy: string(g.Strategy),
		})
	}
	return out
}
