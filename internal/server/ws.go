package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	chatv1 "aranea-agents/api/kratos/chat/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/conf"
	"aranea-agents/internal/event"
	"aranea-agents/internal/event/contract"
	"aranea-agents/internal/tools/clientbridge"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"

	"github.com/go-kratos/kratos/v2/transport"
	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/gorilla/websocket"
)

type WSTurnInput struct {
	SessionID   string
	Content     string
	AgentKey    string
	TeamID      string
	Options     WSTurnOptions
	AllowQueue  bool
	AllowStream bool
	// RequestID 是客户端生成的提交幂等键（P3）：wsUpstream.request_id
	// （pending-user-<uuid>），重试复用；空 = 不去重。
	RequestID string
	// Voice 语音输入溯源元数据（M74 V2-T6，/v1/voice 网关注入）；nil = 非语音输入。
	Voice *biz.VoiceTurnMeta
}

type WSTurnOptions struct {
	DialogMode     string
	Provider       string
	Model          string
	AttachmentIDs  []string
	KnowledgeBases []string
}

type WSTurnExecutor interface {
	ExecuteTurn(ctx context.Context, input WSTurnInput) error
}

var _ transport.Server = (*WSServer)(nil)

type RunCanceller interface {
	CancelRun(ctx context.Context, sessionID string) bool
}

// TaskResumer resumes an interrupted v2 task (L3, 2026-07-22). Implemented
// by *service.ChatService; kept narrow for ISP and testability.
type TaskResumer interface {
	ResumeInterruptedTask(ctx context.Context, sessionID, taskID string) error
}

// SkillCatalogPusher pushes the session's agent-visible skill catalog to WS
// clients (design 69 Phase 3). Implemented by *service.ChatService; kept
// narrow for ISP and testability. Best-effort: implementations must not
// return an error — failures are logged and swallowed.
type SkillCatalogPusher interface {
	PushSkillCatalog(ctx context.Context, sessionID string)
}

type ChatSender interface {
	SendChatMessage(ctx context.Context, req *chatv1.SendChatMessageRequest) (*chatv1.SendChatMessageResponse, error)
	EnqueueUserMessage(ctx context.Context, req *chatv1.EnqueueUserMessageRequest) (*chatv1.EnqueueUserMessageResponse, error)
}

// SessionAuthorizer checks whether a user is allowed to subscribe to a
// specific session's WebSocket events. Used by the WS handler to prevent
// users from subscribing to other users' sessions (IDOR protection).
//
// Implementations should return nil if the user owns the session (or is
// otherwise authorized), and a non-nil error otherwise.
type SessionAuthorizer interface {
	CheckOwnership(ctx context.Context, sessionID, userID string) error
}

// WSServer is the WebSocket server coordinator. It delegates to focused sub-modules:
//   - ws_conn.go         — wsConn struct + connStore (connection lifecycle)
//   - ws_conn_manager.go — connection limit checks and removal
//   - ws_codec.go        — protocol types (wsUpstream/wsDownstream)
//   - ws_message_handler.go — upstream message dispatch and business logic
//   - ws_io_pump.go      — read/write/event pump goroutines
//   - ws_event.go        — event subscription and connected handshake
//   - ws_priority.go     — three-priority send queue with backpressure
type WSServer struct {
	store      *connStore
	monitorBus contract.MonitorBus
	// eventBus is the v2 typed EventBus (Phase 3b-D). Used by publishWSErrorActivity
	// to emit a SystemNoticeEvent ("ws_error") plus synthetic v2 Task/Turn/Step
	// failure events for the chat error activity (ws_message_handler.go).
	// The v2 WSV2Subscriber fans these out to WS clients.
	eventBus biz.EventBus
	// outboxSweep bundles the durable critical-event outbox repo (B-06
	// last_event_id replay, optional) with the lifecycle guard of the P1-3
	// compensation sweeper, keeping this coordinator's field count flat
	// (AS-COG-01).
	outboxSweep outboxSweepRuntime
	// revocation 收纳 P1-4 会话吊销（WS 长连接主动关闭）的订阅者与生命周期守卫。
	revocation   revocationRuntime
	canceller    RunCanceller
	sender       ChatSender
	turnExecutor WSTurnExecutor
	// resumer handles "resume_task" upstream messages (L3). Optional: nil
	// rejects resume requests with a ws_error notice.
	resumer TaskResumer
	// catalogPusher pushes the agent-visible skill catalog once per chat
	// session connection (design 69 Phase 3). Optional: nil skips the push.
	catalogPusher SkillCatalogPusher
	// clientBridge coordinates client tool invocations (client_open_app /
	// client_open_url) routed to desktop-companion connections (design 74 §6).
	// Optional: nil rejects client_tool.result uplinks as no-ops.
	clientBridge          *clientbridge.Bridge
	sessionAuth           SessionAuthorizer
	serverConf            *conf.Server
	runtimeConf           *conf.Runtime
	upgrader              websocket.Upgrader
	closed                bool
	maxSessionConns       int
	maxGlobalMonitorConns int
	lg                    loggateway.Logger
	// allowNilSessionAuth, when true, permits sessionAuth == nil to skip
	// ownership checks (test-only). Default false = fail-closed: a nil
	// SessionAuthorizer in production rejects non-admin connections.
	allowNilSessionAuth bool
}

// SetEventOutbox wires the durable critical-event outbox used for last_event_id replay.
func (s *WSServer) SetEventOutbox(repo biz.EventDeliveryOutboxRepo) {
	if s == nil {
		return
	}
	s.outboxSweep.repo = repo
}

// SetTaskResumer wires the interrupted-task resume handler (L3).
func (s *WSServer) SetTaskResumer(r TaskResumer) {
	if s == nil {
		return
	}
	s.resumer = r
}

// SetSkillCatalogPusher wires the skill-catalog push hook (design 69 Phase 3).
func (s *WSServer) SetSkillCatalogPusher(p SkillCatalogPusher) {
	if s == nil {
		return
	}
	s.catalogPusher = p
}

// SetAllowNilSessionAuth permits sessionAuth == nil to skip ownership checks.
// This is a test-only escape hatch; production must never call it.
func (s *WSServer) SetAllowNilSessionAuth(allow bool) {
	if s == nil {
		return
	}
	s.allowNilSessionAuth = allow
}

// NewWSServerFromInfra uses monitor bus for monitor events and the v2 EventBus
// for chat/system events (AF pipeline via WSV2Subscriber).
func NewWSServerFromInfra(c *conf.Server, infra *event.Infra, canceller RunCanceller, sender ChatSender, turnExecutor WSTurnExecutor, runtimeConf *conf.Runtime, lg loggateway.Logger, eventBus biz.EventBus, sessionAuth SessionAuthorizer) *WSServer {
	if c == nil || c.GetWs() == nil || !c.GetWs().GetEnable() {
		return nil
	}
	if infra == nil {
		infra = event.NewInfra(lg)
	}
	monitor := infra.MonitorEventBus
	wsCfg := runtimeConf.WSConfig()
	return &WSServer{
		store:                 newConnStore(),
		monitorBus:            monitor,
		eventBus:              eventBus,
		canceller:             canceller,
		sender:                sender,
		turnExecutor:          turnExecutor,
		sessionAuth:           sessionAuth,
		serverConf:            c,
		runtimeConf:           runtimeConf,
		maxSessionConns:       envInt("WS_MAX_SESSION_CONNS", int(wsCfg.MaxSessionConns)),
		maxGlobalMonitorConns: envInt("WS_MAX_GLOBAL_MONITOR_CONNS", int(wsCfg.MaxGlobalMonitorConns)),
		lg:                    lg,
		// 评审 2026-11-09 V2：统一走 WSOriginAllowed（与 /v1/voice 同一策略）。
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				if WSOriginAllowed(r) {
					return true
				}
				lg.Warn("WS origin rejected", loggateway.Str("origin", strings.TrimSpace(r.Header.Get("Origin"))), loggateway.Str("remote_addr", r.RemoteAddr))
				return false
			},
		},
	}
}

// wsConfig returns the resolved WebSocket config from Runtime.
func (s *WSServer) wsConfig() conf.RuntimeWSConfig {
	return s.runtimeConf.WSConfig()
}

// Start is invoked by kratos with the app-lifetime context (WSServer is a
// registered transport.Server, app.go EP-OBS-03). It launches the P1-3 outbox
// compensation sweeper; the sweep loop exits when ctx is cancelled at
// shutdown. The HTTP upgrade path is registered separately via
// RegisterOnKratos, so there is nothing to listen on here.
func (s *WSServer) Start(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if s.outboxSweep.repo != nil && s.outboxSweep.started.CompareAndSwap(false, true) {
		sw := newEventOutboxSweeper(s.outboxSweep.repo, s.BroadcastCriticalToSession, s.lg)
		// D7-2（ARANEA_OUTBOX_SWEEP_CLAIM=on）：认领化清扫——多副本经
		// SKIP LOCKED 分片积压行不重复广播。repo 未实现认领端口时 Warn
		// 回落旧全扫（行为不中断）；flag 开启时机须全副本带新二进制
		// （迁移 20261304 列先行，混版本窗口重复广播由 at-least-once
		// 契约容重——记档 98 三件套）。
		if ResolveOutboxSweepClaimMode(os.Getenv) == OutboxSweepClaimOn {
			if claimer, ok := s.outboxSweep.repo.(biz.EventOutboxClaimer); ok && claimer != nil {
				sw.EnableClaiming(claimer, "", 0)
			} else {
				s.lg.Warn("outbox sweep claim flag=on 但 repo 未实现认领端口，回落 ListPending 全扫",
					loggateway.StepID("ws.outbox_sweeper"))
			}
		}
		sw.Start(ctx)
	}
	// P1-4: 会话吊销对长连接生效（pub/sub 即时关闭 + 周期兜底扫描）。
	s.startSessionRevocation(ctx)
	return nil
}

func (s *WSServer) Stop(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.closed = true
	s.broadcastShutdown()
	return nil
}

func (s *WSServer) RegisterOnKratos(srv *kratoshttp.Server) {
	if s == nil || srv == nil {
		return
	}
	// Exemption from red-line #12 (no business routes in Server layer):
	// WebSocket upgrade cannot be defined via proto; HandleFunc is the only way.
	srv.HandleFunc("/v1/ws", s.handleWS)
}

func (s *WSServer) broadcastShutdown() {
	msg := wsDownstream{
		Direction: "server_to_client",
		Channel:   "system",
		Type:      "server_shutdown",
		Payload: map[string]any{
			"reason":      "server_shutting_down",
			"server_time": time.Now().UTC().Format(time.RFC3339Nano),
		},
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	s.store.forEachConn(func(wc *wsConn) {
		wc.sendSystemRaw(data)
	})
}

// handleWS is the main WebSocket HTTP handler. It orchestrates authentication,
// connection limit checks, WebSocket upgrade, and goroutine startup.
func (s *WSServer) handleWS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	if sessionID == "" {
		http.Error(w, "session_id is required", http.StatusBadRequest)
		return
	}

	globalMode := sessionID == "*"
	probeMode := globalMode && wsProbeMode(r)

	// Authentication
	claims, err := wsAuthenticate(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	userID := fmt.Sprintf("%d", claims.UserID)

	// Global mode (session_id=*) requires admin access or system.monitor
	// permission — prevents ordinary users from subscribing to all sessions'
	// monitor events while letting monitor-role operators connect.
	if globalMode && !claims.HasAdminAccess() && !claims.HasPermission("system.monitor") {
		http.Error(w, "admin access or system.monitor permission required for global subscription", http.StatusForbidden)
		return
	}

	// Non-global mode: verify session ownership — prevents users from
	// subscribing to other users' sessions (IDOR protection). Admins
	// bypass this check. A nil SessionAuthorizer is fail-closed unless
	// explicitly allowed via SetAllowNilSessionAuth (test-only).
	if !globalMode && !claims.HasAdminAccess() {
		if s.sessionAuth == nil && !s.allowNilSessionAuth {
			s.lg.Warn("WS session ownership check unavailable (sessionAuth nil), rejecting connection",
				loggateway.StepID("ws.ownership_unavailable"),
				loggateway.Str("session_id", sessionID),
				loggateway.Str("user_id", userID),
			)
			http.Error(w, "session ownership check unavailable", http.StatusServiceUnavailable)
			return
		}
		if s.sessionAuth != nil {
			if err := s.sessionAuth.CheckOwnership(r.Context(), sessionID, userID); err != nil {
				s.lg.Warn("WS session ownership denied",
					loggateway.StepID("ws.ownership_denied"),
					loggateway.Str("session_id", sessionID),
					loggateway.Str("user_id", userID),
					loggateway.Err(err),
				)
				http.Error(w, "session ownership required", http.StatusForbidden)
				return
			}
		}
	}

	// Connection limit check
	if code, msg := s.canAcceptConnection(sessionID, globalMode, probeMode); code != 0 {
		http.Error(w, msg, code)
		return
	}

	// WebSocket upgrade
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.lg.Warn("WebSocket 升级失败", loggateway.StepID("ws.upgrade_failed"), loggateway.Err(err))
		s.newWSFlowEmitter(r.Context(), sessionID).LogError("system.ws.upgrade_failed", "WebSocket 升级握手失败",
			event.P("error", err.Error()))
		return
	}

	// Build connection object
	workspaceID := workspace.IDFromContext(r.Context())
	if claims != nil {
		if bound := claims.EffectiveWorkspaceID(); bound != "" {
			workspaceID = bound
		}
	}
	wc := s.newWSConn(conn, sessionID, userID, workspaceID, claims.TokenVersion, globalMode, probeMode, r)
	if !globalMode && !probeMode {
		wc.beginReplay()
	}

	// Register connection with atomic limit admission (M1): the HTTP 429
	// precheck above is only a cheap early filter; handshakes that raced past
	// it are authoritatively rejected here, after the upgrade, with a WS close.
	// Admission must precede setupEventSubscription so a rejected connection
	// never leaks a bus subscription.
	if !s.store.tryAdd(sessionID, wc, s.maxSessionConns, s.maxGlobalMonitorConns, globalMode, probeMode) {
		s.lg.Warn("WS connection rejected by atomic limit admission",
			loggateway.StepID("ws.conn_limit"),
			loggateway.Str("session_id", sessionID))
		wc.connCancel()
		_ = conn.WriteMessage(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "connection limit reached"))
		_ = conn.Close()
		return
	}

	// Event subscription
	var monitorCh <-chan contract.MonitorEvent
	if !probeMode {
		monitorCh = s.setupEventSubscription(wc, globalMode)
	}

	// B-06: replay missed critical outbox frames before "connected" so the
	// client applies them prior to treating the stream as caught up.
	lastEventID := strings.TrimSpace(r.URL.Query().Get("last_event_id"))
	if !globalMode && !probeMode {
		s.replayOutbox(wc, sessionID, lastEventID)
		wc.finishReplay()
	}

	// Send connected message
	s.sendConnected(wc, sessionID, lastEventID)

	// Design 69 Phase 3: push the agent-visible skill catalog once per chat
	// session connection so the frontend can render the skill entry strip.
	// Async + best-effort: DB lookups must not delay the WS handshake; the
	// connection is already registered (store.add above), so the bus fan-out
	// reaches it. connCtx lives for the connection lifetime — a dropped
	// connection aborts the push.
	if !globalMode && !probeMode && s.catalogPusher != nil {
		safego.Go(wc.connCtx, "ws-skill-catalog-push", func() {
			s.catalogPusher.PushSkillCatalog(wc.connCtx, sessionID)
		})
	}

	s.lg.Info("WebSocket 连接建立",
		loggateway.StepID("ws.connected"),
		loggateway.SessionID(sessionID),
		loggateway.Str("mode", wsConnModeLabel(globalMode, probeMode)),
		loggateway.Str("user_id", userID),
	)

	// Start goroutines
	connCtx := r.Context()
	safego.Go(connCtx, "ws-write-pump", func() { s.writePump(wc) })
	safego.Go(connCtx, "ws-read-pump", func() { s.readPump(wc) })

	if !probeMode {
		if monitorCh != nil {
			safego.Go(connCtx, "ws-monitor-pump", func() { s.monitorEventPump(wc, monitorCh) })
		}
	}
}

// wsAuthenticate validates the request and returns the authenticated claims.
func wsAuthenticate(r *http.Request) (*auth.Auth, error) {
	if auth.HTTPAuthBypassEnabled() {
		claims := auth.DevBypassPrincipal()
		return claims, nil
	}
	tokenStr := auth.TokenFromHTTPRequest(r)
	if tokenStr == "" {
		return nil, errors.New("unauthorized")
	}
	claims, err := auth.ParseTokenFromRequest(tokenStr)
	if err != nil {
		return nil, errors.New("invalid token")
	}
	// P1 补漏·强制改密门:置位账号不允许持有 WS 长连接(改密页无 WS 需求,
	// 防止绕过 rpc 门直接 WS 操作)。
	if claims.ForceReset {
		return nil, errors.New("password reset required")
	}
	return claims, nil
}

// newWSConn creates a wsConn from the upgraded WebSocket connection and request parameters.
// tokenVersion 是握手期 JWT 的 tv claim，供 P1-4 会话吊销比对（长连接不逐请求校验）。
func (s *WSServer) newWSConn(conn *websocket.Conn, sessionID, userID, workspaceID string, tokenVersion int64, globalMode, probeMode bool, r *http.Request) *wsConn {
	logEnabled := r.URL.Query().Get("log_enabled") == "1" || r.URL.Query().Get("log_enabled") == "true"
	if globalMode && !probeMode && !logEnabled && s.serverConf != nil && s.serverConf.ProcessLogEnabled() {
		logEnabled = true
	}
	filterKey := strings.TrimSpace(r.URL.Query().Get("filter_key"))

	wcCtx, wcCancel := context.WithCancel(context.Background())
	cfg := s.wsConfig()
	queues := newConnQueues(cfg)
	flow := s.newWSFlowEmitter(wcCtx, sessionID)
	queues.flow = flow
	queues.onLaneDrop = makeSendDropHook(flow)
	return &wsConn{
		conn:         conn,
		sessionID:    sessionID,
		userID:       userID,
		workspaceID:  workspaceID,
		tokenVersion: tokenVersion,
		channels:     wsBuildChannels(globalMode, probeMode),
		filterKey:    filterKey,
		send:         make(chan []byte, cfg.NormalCap),
		queues:       queues,
		logEnabled:   logEnabled,
		globalMode:   globalMode,
		probeMode:    probeMode,
		connCtx:      wcCtx,
		connCancel:   wcCancel,
	}
}

// newWSFlowEmitter builds a system-domain flow-log emitter bound to a WS
// connection (or a failed upgrade attempt). Nil-safe: when s.monitorBus is
// nil the emitter only writes process logs.
func (s *WSServer) newWSFlowEmitter(ctx context.Context, sessionID string) *event.TraceEmitter {
	return event.NewTraceEmitterForRun(event.TraceEmitterOpts{
		Ctx:       ctx,
		SessionID: sessionID,
		Domain:    event.TraceDomainSystem,
		LG:        s.lg,
		Infra:     event.NewInfraFromBus(s.monitorBus),
	})
}

// wsSendDropFlowInterval throttles system.ws.send_drop flow logs: at most one
// entry per connection per interval; drops in between are counted and
// reported via the "suppressed" extra field.
const wsSendDropFlowInterval = 30 * time.Second

// makeSendDropHook returns the connQueues.onLaneDrop callback emitting the
// throttled system.ws.send_drop flow log. Returns nil when flow is nil.
func makeSendDropHook(flow *event.TraceEmitter) func(wsPriority) {
	if flow == nil {
		return nil
	}
	var lastNano atomic.Int64
	var suppressed atomic.Uint64
	return func(prio wsPriority) {
		lane := "normal"
		if prio == wsPriorityLow {
			lane = "low"
		}
		now := time.Now().UnixNano()
		last := lastNano.Load()
		if last != 0 && now-last < int64(wsSendDropFlowInterval) {
			suppressed.Add(1)
			return
		}
		if !lastNano.CompareAndSwap(last, now) {
			suppressed.Add(1)
			return
		}
		flow.LogWarn("system.ws.send_drop", "", "连接发送缓冲区已满，消息被丢弃",
			event.P("lane", lane),
			event.P("suppressed", suppressed.Swap(0)),
		)
	}
}

// wsConnModeLabel returns the connection mode label for logs.
func wsConnModeLabel(globalMode, probeMode bool) string {
	switch {
	case probeMode:
		return "probe"
	case globalMode:
		return "global"
	default:
		return "session"
	}
}
