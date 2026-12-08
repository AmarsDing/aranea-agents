package server

import (
	"net/http"
	"os"
	"strings"
	"sync/atomic"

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
	auth.RegisterNoAuthPathPrefix("/gw/")
	srv.HandlePrefix("/gw/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cur := activeLLMGateway.Load(); cur != nil {
			cur.ServeHTTP(w, r)
			return
		}
		http.Error(w, "gateway unavailable", http.StatusServiceUnavailable)
	}))
}
