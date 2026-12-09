package llmgateway

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"aranea-agents/pkg/loggateway"
)

const maxRecentUsageEvents = 1000

// UsageObserver receives completed UsageEvents (e.g., to persist into Aranea's usage ledger).
type UsageObserver func(ev UsageEvent)

// Gateway is Aranea's compliance-first, multi-protocol embedded AI Gateway (<=15 fields).
type Gateway struct {
	router        *Router
	redactor      *Redactor
	middleware    *MiddlewareChain
	keys          *KeyStore
	remoteClient  *http.Client
	localClient   *http.Client
	lg            loggateway.Logger
	maxBody       int64
	allowLoopback bool

	mu           sync.Mutex
	observers    []UsageObserver
	usageSink    UsageSink
	recent       []UsageEvent
	allowedHosts map[string]bool
}

// New constructs a Gateway with injected logger (no log/slog, no Global()),
// SSRF-hardened dialers, and redirect-disabled HTTP clients.
func New(router *Router, redactor *Redactor, mw *MiddlewareChain, keys *KeyStore, lg loggateway.Logger) *Gateway {
	if router == nil {
		router = NewRouter()
	}
	if keys == nil {
		keys = NewKeyStore(nil)
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	keys.SetLogger(lg)
	return &Gateway{
		router:       router,
		redactor:     redactor,
		middleware:   mw,
		keys:         keys,
		remoteClient: newUpstreamHTTPClient(false),
		localClient:  newUpstreamHTTPClient(true),
		lg:           lg.With(loggateway.Domain("llmgateway")),
		maxBody:      DefaultMaxBodyBytes,
	}
}

func newUpstreamHTTPClient(allowLocal bool) *http.Client {
	tr := &http.Transport{
		DialContext:           SafeDialContext(allowLocal),
		MaxIdleConns:          64,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
	}
	return &http.Client{
		Timeout:   5 * time.Minute,
		Transport: tr,
		// Never follow upstream 3xx redirects (prevents redirect-based SSRF).
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// Router returns the gateway's routing table for registration and updates.
func (g *Gateway) Router() *Router { return g.router }

// Keys returns the virtual key store.
func (g *Gateway) Keys() *KeyStore { return g.keys }

// AddUsageObserver subscribes a callback to completed request usage events.
func (g *Gateway) AddUsageObserver(fn UsageObserver) {
	if fn == nil {
		return
	}
	g.mu.Lock()
	g.observers = append(g.observers, fn)
	g.mu.Unlock()
}

// RecentUsage returns up to limit recent usage events (newest last).
func (g *Gateway) RecentUsage(limit int) []UsageEvent {
	g.mu.Lock()
	defer g.mu.Unlock()
	if limit <= 0 || limit > len(g.recent) {
		limit = len(g.recent)
	}
	start := len(g.recent) - limit
	out := make([]UsageEvent, limit)
	copy(out, g.recent[start:])
	return out
}

// ServeHTTP dispatches all /gw/... routes with Origin/CSRF protection and virtual key auth.
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if g.isForbiddenBrowserRequest(r) {
		g.lg.Warn("gateway blocked forbidden browser origin",
			loggateway.Str("origin", r.Header.Get("Origin")),
			loggateway.Str("sec_fetch_site", r.Header.Get("Sec-Fetch-Site")),
			loggateway.Str("path", r.URL.Path))
		writeGatewayError(w, ProtoOpenAIChat, http.StatusForbidden, "forbidden_origin", "cross-origin browser request blocked")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/gw")
	switch {
	case path == "/v1/status" && r.Method == http.MethodGet:
		g.handleStatus(w, r)
	case path == "/v1/models" && r.Method == http.MethodGet:
		g.handleModels(w, r)
	case path == "/v1/usage/summary" && r.Method == http.MethodGet:
		g.handleUsageSummary(w, r)
	case (path == "/v1/chat/completions" || path == "/chat/completions") && r.Method == http.MethodPost:
		g.handleInference(w, r, ProtoOpenAIChat, "", false)
	case (path == "/v1/responses" || path == "/responses") && r.Method == http.MethodPost:
		g.handleInference(w, r, ProtoOpenAIResponses, "", false)
	case (path == "/v1/messages" || path == "/messages") && r.Method == http.MethodPost:
		g.handleInference(w, r, ProtoAnthropic, "", false)
	case strings.HasPrefix(path, "/v1beta/models/") && r.Method == http.MethodPost:
		model, stream := parseGeminiPath(strings.TrimPrefix(path, "/v1beta/models/"))
		g.handleInference(w, r, ProtoGemini, model, stream)
	default:
		writeGatewayError(w, ProtoOpenAIChat, http.StatusNotFound, "not_found", "unknown gateway endpoint")
	}
}

func (g *Gateway) authenticate(r *http.Request, allowQueryKey bool) (*VirtualKey, error) {
	if authz := strings.TrimSpace(r.Header.Get("Authorization")); authz != "" {
		fields := strings.Fields(authz)
		if len(fields) == 2 && strings.EqualFold(fields[0], "Bearer") {
			return g.keys.Authenticate(fields[1])
		}
	}
	if key := strings.TrimSpace(r.Header.Get("x-api-key")); key != "" {
		return g.keys.Authenticate(key)
	}
	if key := strings.TrimSpace(r.Header.Get("x-goog-api-key")); key != "" {
		return g.keys.Authenticate(key)
	}
	if allowQueryKey {
		if key := strings.TrimSpace(r.URL.Query().Get("key")); key != "" {
			return g.keys.Authenticate(key)
		}
	}
	return nil, ErrInvalidGatewayKey
}

func (g *Gateway) handleStatus(w http.ResponseWriter, r *http.Request) {
	vk, err := g.authenticate(r, false)
	if err != nil {
		g.lg.Warn("gateway status auth failed", loggateway.Str("path", r.URL.Path))
		writeGatewayError(w, ProtoOpenAIChat, http.StatusUnauthorized, "unauthorized", err.Error())
		return
	}
	visible := g.router.ListModelsForWorkspace(vk.WorkspaceID)
	allowed := make([]string, 0, len(visible))
	for _, id := range visible {
		if g.keys.CheckAccess(vk, id) == nil {
			allowed = append(allowed, id)
		}
	}
	var mwStats []MiddlewareStats
	if g.middleware != nil {
		mwStats = g.middleware.Stats()
	}
	mode := RedactModeOff
	if g.redactor != nil {
		mode = g.redactor.Options().Mode
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":          true,
		"models":      allowed,
		"middlewares": mwStats,
		"redact_mode": mode,
	})
}

func (g *Gateway) handleModels(w http.ResponseWriter, r *http.Request) {
	vk, err := g.authenticate(r, false)
	if err != nil {
		writeGatewayError(w, ProtoOpenAIChat, http.StatusUnauthorized, "unauthorized", err.Error())
		return
	}
	all := g.router.ListModelsForWorkspace(vk.WorkspaceID)
	data := make([]map[string]any, 0, len(all))
	for _, id := range all {
		if g.keys.CheckAccess(vk, id) == nil {
			data = append(data, map[string]any{"id": id, "object": "model", "owned_by": "aranea-gateway"})
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
}

func (g *Gateway) handleUsageSummary(w http.ResponseWriter, r *http.Request) {
	vk, err := g.authenticate(r, false)
	if err != nil {
		writeGatewayError(w, ProtoOpenAIChat, http.StatusUnauthorized, "unauthorized", err.Error())
		return
	}
	events := g.RecentUsage(200)
	filtered := make([]UsageEvent, 0, len(events))
	var totalCost, totalIn, totalOut, totalCacheRead int64
	for _, ev := range events {
		if ev.WorkspaceID != vk.WorkspaceID {
			continue
		}
		filtered = append(filtered, ev)
		totalCost += ev.CostMicroUSD
		totalIn += ev.Usage.InputTokens
		totalOut += ev.Usage.OutputTokens
		totalCacheRead += ev.Usage.CacheReadTokens
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"workspace_id":      vk.WorkspaceID,
		"requests":          len(filtered),
		"total_cost_micro":  totalCost,
		"input_tokens":      totalIn,
		"output_tokens":     totalOut,
		"cache_read_tokens": totalCacheRead,
		"recent":            filtered,
	})
}

func (g *Gateway) handleInference(w http.ResponseWriter, r *http.Request, protoIn Protocol, pathModel string, forceStream bool) {
	started := time.Now()
	vk, err := g.authenticate(r, protoIn == ProtoGemini)
	if err != nil {
		g.lg.Warn("gateway inference auth failed", loggateway.Str("protocol", string(protoIn)))
		writeGatewayError(w, protoIn, http.StatusUnauthorized, "unauthorized", err.Error())
		return
	}
	body, err := ReadBoundedBody(r, g.maxBody)
	if err != nil {
		if errors.Is(err, ErrPayloadTooLarge) {
			writeGatewayError(w, protoIn, http.StatusRequestEntityTooLarge, "request_too_large", err.Error())
			return
		}
		if errors.Is(err, ErrUnsupportedEncoding) {
			writeGatewayError(w, protoIn, http.StatusUnsupportedMediaType, "unsupported_encoding", err.Error())
			return
		}
		writeGatewayError(w, protoIn, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	req, err := DecodeRequest(protoIn, body, pathModel)
	if err != nil {
		writeGatewayError(w, protoIn, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if forceStream {
		req.Stream = true
	}
	req.SessionID = firstNonEmptyHeader(r, "X-Conversation-ID", "X-Claude-Code-Session-Id", "X-Aranea-Session-Id")
	req.ClientAgent = vk.AgentKey
	if req.ClientAgent == "" {
		req.ClientAgent = strings.SplitN(r.UserAgent(), "/", 2)[0]
	}

	if err := g.keys.CheckAccess(vk, req.Model); err != nil {
		g.writeAccessError(w, protoIn, err)
		return
	}
	const minBudgetReservation int64 = 1
	if err := g.keys.ReserveBudget(vk.ID, minBudgetReservation); err != nil {
		g.writeAccessError(w, protoIn, err)
		return
	}
	settled := false
	defer func() {
		if !settled {
			g.keys.SettleBudget(vk.ID, minBudgetReservation, 0)
		}
	}()

	origModel := req.Model
	mctx := &MiddlewareContext{
		WorkspaceID: vk.WorkspaceID,
		ClientAgent: req.ClientAgent,
		ProtocolIn:  protoIn,
		state:       map[string]any{},
	}
	if g.middleware != nil {
		req, err = g.middleware.RunRequest(r.Context(), req, mctx)
		if err != nil {
			var rej *RejectError
			if errors.As(err, &rej) {
				writeGatewayError(w, protoIn, rej.Status, "middleware_rejected", rej.Message)
				return
			}
		}
	}
	// Re-validate model ACL if an untrusted middleware mutated req.Model outside ModelMapMiddleware.
	if req.Model != origModel {
		v, _ := mctx.GetState("model-map:trusted_target")
		trustedTarget, _ := v.(string)
		if req.Model != trustedTarget {
			if err := g.keys.CheckAccess(vk, req.Model); err != nil {
				g.writeAccessError(w, protoIn, err)
				return
			}
		}
	}

	requestedModel := req.Model
	routeRes, err := g.router.ResolveForWorkspace(r.Context(), vk.WorkspaceID, req)
	if err != nil {
		code := http.StatusNotFound
		if errors.Is(err, ErrNoHealthyCandidate) {
			code = http.StatusServiceUnavailable
		}
		writeGatewayError(w, protoIn, code, "routing_error", err.Error())
		return
	}
	// 用途闸（D1/D4）：编码套餐只给编码命令行的密钥用，个人套餐不给局域网共享。
	if kept, refused := filterForPurpose(routeRes.Candidates, vk.Purpose); refused > 0 {
		if len(kept) == 0 {
			g.lg.Warn("gateway request refused by plan scope",
				loggateway.Str("model", requestedModel),
				loggateway.Str("key_purpose", string(vk.Purpose)))
			writeGatewayError(w, protoIn, http.StatusForbidden, "plan_scope", ErrPlanScope.Error())
			return
		}
		routeRes.Candidates = kept
	}

	scopeKey := vk.WorkspaceID + "|" + req.SessionID + "|" + requestedModel
	routeReq, redactedCount, redirectBlocked := g.applyRedaction(w, protoIn, vk.WorkspaceID, scopeKey, req, &routeRes)
	if redirectBlocked {
		return
	}

	settled = g.dispatchCandidates(w, r, vk, protoIn, origModel, requestedModel, scopeKey, routeReq, routeRes, mctx, started, redactedCount, minBudgetReservation)
}

func (g *Gateway) writeAccessError(w http.ResponseWriter, protoIn Protocol, err error) {
	if errors.Is(err, ErrBudgetExceeded) {
		writeGatewayError(w, protoIn, http.StatusPaymentRequired, "budget_exceeded", err.Error())
		return
	}
	writeGatewayError(w, protoIn, http.StatusForbidden, "model_forbidden", err.Error())
}

func (g *Gateway) applyRedaction(
	w http.ResponseWriter, protoIn Protocol, workspaceID, scopeKey string,
	req *CanonicalRequest, routeRes *RouteResult,
) (*CanonicalRequest, int, bool) {
	if g.redactor == nil || g.redactor.Options().Mode == RedactModeOff || allMembersUnredacted(routeRes.Candidates) {
		return req, 0, false
	}
	if g.redactor.Options().FailClosed && g.redactor.HealthError() != nil {
		g.lg.Warn("gateway redactor fail-closed", loggateway.Str("workspace_id", workspaceID))
		writeGatewayError(w, protoIn, http.StatusServiceUnavailable, "redactor_unavailable", ErrRedactorUnavailable.Error())
		return nil, 0, true
	}
	masked, hits, blocked := g.redactor.MaskRequest(scopeKey, req)
	if blocked {
		g.lg.Warn("gateway privacy policy blocked request",
			loggateway.Str("workspace_id", workspaceID),
			loggateway.Int("hits", len(hits)))
		writeGatewayError(w, protoIn, http.StatusForbidden, "privacy_blocked", "request contains blocked sensitive data")
		return nil, 0, true
	}
	if len(hits) > 0 && g.redactor.Options().LocalModelRoute != "" {
		if localM, ok := g.router.MemberForWorkspace(workspaceID, g.redactor.Options().LocalModelRoute); ok && localM.Unredacted {
			routeRes.Candidates = []UpstreamMember{localM}
			routeRes.RedirectedTo = localM.ID
			return req, 0, false
		}
	}
	return masked, len(hits), false
}

func (g *Gateway) recordUsage(ctx context.Context, ev UsageEvent) {
	g.mu.Lock()
	if len(g.recent) >= maxRecentUsageEvents {
		copy(g.recent, g.recent[1:])
		g.recent[len(g.recent)-1] = ev
	} else {
		g.recent = append(g.recent, ev)
	}
	obs := append([]UsageObserver(nil), g.observers...)
	sink := g.usageSink
	g.mu.Unlock()
	for _, fn := range obs {
		fn(ev)
	}
	if sink != nil {
		sink(ctx, ev)
	}
}

// SetAllowedHosts configures non-loopback hostnames permitted for browser Origin/Host requests.
func (g *Gateway) SetAllowedHosts(hosts ...string) {
	g.mu.Lock()
	m := make(map[string]bool, len(hosts))
	for _, h := range hosts {
		if norm := extractHostOnly(h); norm != "" {
			m[norm] = true
		}
	}
	g.allowedHosts = m
	g.mu.Unlock()
}

func (g *Gateway) isPermittedGatewayHost(host string) bool {
	if host == "127.0.0.1" || host == "localhost" || host == "::1" {
		return true
	}
	g.mu.Lock()
	ok := g.allowedHosts[host]
	g.mu.Unlock()
	return ok
}

// isForbiddenBrowserRequest blocks cross-site/same-site browser requests, null/file
// origins, untrusted Referers, and plain-HTTP DNS-rebinding GET/POST requests (P2-16, P2-1).
func (g *Gateway) isForbiddenBrowserRequest(r *http.Request) bool {
	if secFetchSite := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")); secFetchSite != "" {
		if !strings.EqualFold(secFetchSite, "same-origin") && !strings.EqualFold(secFetchSite, "none") {
			return true
		}
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		if strings.EqualFold(origin, "null") {
			return true
		}
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return true
		}
		if !g.isPermittedGatewayHost(extractHostOnly(u.Host)) {
			return true
		}
	}
	if referer := strings.TrimSpace(r.Header.Get("Referer")); referer != "" {
		u, err := url.Parse(referer)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return true
		}
		if !g.isPermittedGatewayHost(extractHostOnly(u.Host)) {
			return true
		}
	}
	// Always validate the Host header when present so plain-HTTP DNS-rebinding GET requests
	// (which omit Origin and Sec-Fetch-* on non-trustworthy origins) cannot reach loopback (P2-1).
	if reqHost := extractHostOnly(r.Host); reqHost != "" && !g.isPermittedGatewayHost(reqHost) {
		return true
	}
	return false
}

func extractHostOnly(hostport string) string {
	h := strings.TrimSpace(hostport)
	if h == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	h = strings.ToLower(strings.Trim(h, "[]"))
	return strings.TrimSuffix(h, ".")
}
