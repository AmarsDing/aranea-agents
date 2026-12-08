package server

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"aranea-agents/internal/conf"
	"aranea-agents/internal/workspace"
)

// wsConn represents a single WebSocket connection.
type wsConn struct {
	conn        *websocket.Conn
	sessionID   string
	userID      string
	workspaceID string
	channels    map[string]bool
	filterKey   string
	unsubscribe func()
	// tokenVersion 是握手时 JWT 的 tv claim（P1-4）。WS 是长连接，无法逐请求
	// 校验，故记录握手值供吊销时比对（pub/sub 主动关闭 + 周期兜底扫描）。
	tokenVersion int64
	// send is the legacy/system channel (normal priority). eventPump now routes
	// through queues; non-event callers (sendSystemDownstream) still use send.
	// MON-OPT-04: send is kept for backward compat; writePump drains queues first.
	send       chan []byte
	queues     *connQueues // MON-OPT-04 priority lanes
	logEnabled bool
	globalMode bool
	probeMode  bool
	// connCtx is cancelled when this WebSocket connection closes. It governs
	// connection-scoped goroutines (readPump/writePump/eventPump) and short-
	// lived handlers. Turn execution no longer derives from connCtx — turns use
	// appctx.Ctx() and are cancelled via RunRegistry.Cancel (No-Timeout
	// principle, 2026-06-18). Phase 5 Blocker A: the replayDone channel has
	// been removed along with the WS replay path; clients fetch history via
	// ListActivities RPC on reconnect.
	connCtx    context.Context
	connCancel context.CancelFunc
	// stateMu protects channels, logEnabled, filterKey, and capabilities from
	// concurrent read/write between readPump (writes via handleUpstream) and
	// eventPump (reads).
	stateMu sync.RWMutex
	// capabilities is the client-advertised capability set (register_capabilities
	// uplink), e.g. desktop_companion for the Tauri desktop companion that can
	// execute client tools (design 74 §6.2). Nil for plain web clients.
	capabilities map[string]bool
	// closeOnce ensures wc.send is closed at most once, preventing double-close panic
	// when multiple eventPump goroutines might race on high-queue timeout.
	closeOnce sync.Once
	// revokeOnce ensures the revocation close frame is sent at most once, even
	// when the pub/sub push and the periodic safety-net sweep race (P1-4).
	revokeOnce sync.Once
}

type replayFrame struct {
	priority wsPriority
	payload  []byte
}

func (wc *wsConn) beginReplay() {
	wc.queues.replayMu.Lock()
	wc.queues.replaying = true
	wc.queues.replayMu.Unlock()
}

func (wc *wsConn) enqueueReplayAware(cfg conf.RuntimeWSConfig, priority wsPriority, payload []byte) bool {
	return wc.queues.enqueueReplayAware(cfg, priority, payload)
}

// finishReplay closes the live-frame barrier. Already staged frames remain in
// the FIFO for the writer; new frames use their normal priority lanes only
// after that FIFO has been drained.
func (wc *wsConn) finishReplay() {
	wc.queues.replayMu.Lock()
	wc.queues.replaying = false
	wc.queues.replayMu.Unlock()
	wc.wakeWriter()
}

// close performs all connection cleanup: cancel context, unsubscribe from event bus,
// and close the underlying WebSocket connection. It is safe to call multiple times.
// The caller is still responsible for removing the connection from the store (s.removeConn).
func (wc *wsConn) close() {
	wc.connCancel()
	if wc.unsubscribe != nil {
		wc.unsubscribe()
	}
	wc.conn.Close()
}

// closeWithCode sends a WebSocket close frame with the given close code and
// reason, then tears the connection down. Idempotent (once semantics) so the
// pub/sub push and the safety-net sweep can both call it (P1-4).
func (wc *wsConn) closeWithCode(code int, reason string) {
	if wc == nil || wc.conn == nil {
		return
	}
	wc.revokeOnce.Do(func() {
		_ = wc.conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(code, reason),
			time.Now().Add(time.Second),
		)
		wc.close()
	})
}

// sendSystemDownstream marshals and enqueues a system-level downstream message.
func (wc *wsConn) sendSystemDownstream(msg wsDownstream) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	// H-02: route through queues (normal priority) so writePump has a single drain path.
	wc.queues.enqueueSystem(data)
	wc.wakeWriter()
}

// contextOrBackground returns the connection context or context.Background.
func (wc *wsConn) contextOrBackground() context.Context {
	if wc != nil && wc.connCtx != nil {
		return wc.connCtx
	}
	return context.Background()
}

// effectiveWorkspaceID returns the connection's bound workspace ID, falling back
// to workspace.DefaultWorkspaceID when unset (e.g. unit tests constructing wsConn directly).
func (wc *wsConn) effectiveWorkspaceID() string {
	if wc != nil && wc.workspaceID != "" {
		return wc.workspaceID
	}
	return workspace.DefaultWorkspaceID
}

// sendSystemRaw enqueues raw bytes as a normal-priority system message.
func (wc *wsConn) sendSystemRaw(data []byte) {
	// H-02: route through queues (normal priority).
	wc.queues.enqueueSystem(data)
	wc.wakeWriter()
}

// wakeWriter sends a nil message to the send channel to wake the writePump.
func (wc *wsConn) wakeWriter() {
	if wc == nil || wc.send == nil {
		return
	}
	defer func() {
		_ = recover()
	}()
	select {
	case wc.send <- nil:
	default:
	}
}

// hasChannel reports whether the connection is subscribed to the given channel.
func (wc *wsConn) hasChannel(ch string) bool {
	wc.stateMu.RLock()
	defer wc.stateMu.RUnlock()
	return wc.channels[ch]
}

// subscribedChannels returns a snapshot of all subscribed channel names.
func (wc *wsConn) subscribedChannels() []string {
	wc.stateMu.RLock()
	defer wc.stateMu.RUnlock()
	result := make([]string, 0, len(wc.channels))
	for ch := range wc.channels {
		result = append(result, ch)
	}
	return result
}

// setChannel adds or removes a channel subscription.
func (wc *wsConn) setChannel(ch string, subscribed bool) {
	wc.stateMu.Lock()
	defer wc.stateMu.Unlock()
	if subscribed {
		wc.channels[ch] = true
	} else {
		delete(wc.channels, ch)
	}
}

// isLogEnabled reports whether log events should be delivered.
func (wc *wsConn) isLogEnabled() bool {
	wc.stateMu.RLock()
	defer wc.stateMu.RUnlock()
	return wc.logEnabled
}

// setLogEnabled updates the logEnabled flag.
func (wc *wsConn) setLogEnabled(enabled bool) {
	wc.stateMu.Lock()
	defer wc.stateMu.Unlock()
	wc.logEnabled = enabled
}

// setCapabilities replaces the connection's advertised capability set.
func (wc *wsConn) setCapabilities(caps []string) {
	wc.stateMu.Lock()
	defer wc.stateMu.Unlock()
	wc.capabilities = make(map[string]bool, len(caps))
	for _, c := range caps {
		wc.capabilities[c] = true
	}
}

// hasCapability reports whether the connection advertised the given capability.
func (wc *wsConn) hasCapability(cap string) bool {
	wc.stateMu.RLock()
	defer wc.stateMu.RUnlock()
	return wc.capabilities[cap]
}

// getFilterKey returns the current filter key.
func (wc *wsConn) getFilterKey() string {
	wc.stateMu.RLock()
	defer wc.stateMu.RUnlock()
	return wc.filterKey
}

// setFilterKey updates the filter key.
func (wc *wsConn) setFilterKey(key string) {
	wc.stateMu.Lock()
	defer wc.stateMu.Unlock()
	wc.filterKey = key
}

// closeSend safely closes the send channel at most once.
func (wc *wsConn) closeSend() {
	wc.closeOnce.Do(func() {
		close(wc.send)
	})
}

// wsBuildChannels constructs the initial channel subscription map based on connection mode.
func wsBuildChannels(globalMode, probeMode bool) map[string]bool {
	channels := map[string]bool{
		"chat":   true,
		"system": true,
	}
	if globalMode && !probeMode {
		channels["monitor"] = true
		channels["team"] = true
		channels["graph"] = true
		channels["knowledge"] = true
	}
	return channels
}

// connStore holds the connection map with its mutex.
// Extracted from WSServer to isolate connection lifecycle management.
type connStore struct {
	mu    sync.RWMutex
	conns map[string][]*wsConn
	// byUser 是 userID → 连接集合的次级索引（P1-4 会话吊销按用户踢连接）。
	// 与 conns 同步维护；会话 ID 与用户是一对多，反向也是一对多
	// （同一用户可多端/多会话在线）。
	byUser map[string]map[*wsConn]struct{}
}

func newConnStore() *connStore {
	return &connStore{
		conns:  make(map[string][]*wsConn),
		byUser: make(map[string]map[*wsConn]struct{}),
	}
}

// indexUser 在 conns/byUser 同一把锁内登记（调用方已持锁）。
func (cs *connStore) indexUser(wc *wsConn) {
	if wc.userID == "" {
		return
	}
	set := cs.byUser[wc.userID]
	if set == nil {
		set = make(map[*wsConn]struct{})
		cs.byUser[wc.userID] = set
	}
	set[wc] = struct{}{}
}

// unindexUser 从 byUser 摘除（调用方已持锁）。
func (cs *connStore) unindexUser(wc *wsConn) {
	set := cs.byUser[wc.userID]
	if set == nil {
		return
	}
	delete(set, wc)
	if len(set) == 0 {
		delete(cs.byUser, wc.userID)
	}
}

func (cs *connStore) add(sessionID string, wc *wsConn) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.conns[sessionID] = append(cs.conns[sessionID], wc)
	cs.indexUser(wc)
}

// tryAdd atomically enforces the connection limit AND registers the
// connection under one lock (M1, 2026-10-18). The previous
// canAcceptConnection(count) → upgrade → add sequence had a TOCTOU window:
// N concurrent handshakes could each pass the count check and all register,
// overshooting the limit. limit<=0 disables that check. Returns false when
// the limit was reached and the connection was NOT registered.
func (cs *connStore) tryAdd(sessionID string, wc *wsConn, maxSession, maxGlobal int, globalMode, probeMode bool) bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if globalMode && !probeMode && maxGlobal > 0 {
		n := 0
		for _, c := range cs.conns["*"] {
			if c != nil && !c.probeMode {
				n++
			}
		}
		if n >= maxGlobal {
			return false
		}
	} else if !globalMode && maxSession > 0 {
		if len(cs.conns[sessionID]) >= maxSession {
			return false
		}
	}
	cs.conns[sessionID] = append(cs.conns[sessionID], wc)
	cs.indexUser(wc)
	return true
}

func (cs *connStore) remove(wc *wsConn) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	conns := cs.conns[wc.sessionID]
	for i, c := range conns {
		if c == wc {
			cs.conns[wc.sessionID] = append(conns[:i], conns[i+1:]...)
			break
		}
	}
	if len(cs.conns[wc.sessionID]) == 0 {
		delete(cs.conns, wc.sessionID)
	}
	cs.unindexUser(wc)
}

func (cs *connStore) count(sessionID string) int {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	return len(cs.conns[sessionID])
}

func (cs *connStore) countGlobalMonitorConns() int {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	conns := cs.conns["*"]
	n := 0
	for _, wc := range conns {
		if wc != nil && !wc.probeMode {
			n++
		}
	}
	return n
}

func (cs *connStore) forEachConn(fn func(wc *wsConn)) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	for _, conns := range cs.conns {
		for _, wc := range conns {
			fn(wc)
		}
	}
}

// forEachConnForUser 遍历某用户的所有在线连接（P1-4 会话吊销）。
//
// 先持读锁取快照，再在锁外回调：回调会关闭连接，进而触发
// readPump → removeConn → cs.remove（写锁），在同一把锁内回调即自死锁。
func (cs *connStore) forEachConnForUser(userID string, fn func(wc *wsConn)) {
	if userID == "" {
		return
	}
	cs.mu.RLock()
	set := cs.byUser[userID]
	snapshot := make([]*wsConn, 0, len(set))
	for wc := range set {
		snapshot = append(snapshot, wc)
	}
	cs.mu.RUnlock()
	for _, wc := range snapshot {
		fn(wc)
	}
}

// userIDs returns a snapshot of all user IDs with at least one live connection
// (P1-4 兜底扫描用)。
func (cs *connStore) userIDs() []string {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	out := make([]string, 0, len(cs.byUser))
	for uid := range cs.byUser {
		out = append(out, uid)
	}
	return out
}

// forEachConnForSession iterates over connections subscribed to a specific
// session ID, and also fans out to global (session_id=*) subscribers.
// Used by WSV2Subscriber so admin/session-list clients receive background
// turn completions (E2E-P1-06).
func (cs *connStore) forEachConnForSession(sessionID string, fn func(wc *wsConn)) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	for _, wc := range cs.conns[sessionID] {
		fn(wc)
	}
	if sessionID == "*" {
		return
	}
	for _, wc := range cs.conns["*"] {
		if wc != nil && !wc.probeMode {
			fn(wc)
		}
	}
}

// forEachConnForSessionSplit is like forEachConnForSession but hands session
// connections to fnSession and global monitor (session_id=*) connections to
// fnGlobal separately, so callers can degrade the payload for the global
// audience (S-7). Snapshots connection slices and releases cs.mu BEFORE invoking
// callbacks so blocking HighBlockTimeout sends never stall WS handshakes or
// disconnects server-wide.
func (cs *connStore) forEachConnForSessionSplit(sessionID string, fnSession, fnGlobal func(wc *wsConn)) {
	cs.mu.RLock()
	var sessionTargets []*wsConn
	if m := cs.conns[sessionID]; len(m) > 0 {
		sessionTargets = make([]*wsConn, 0, len(m))
		for _, wc := range m {
			sessionTargets = append(sessionTargets, wc)
		}
	}
	var globalTargets []*wsConn
	if sessionID != "*" {
		if gm := cs.conns["*"]; len(gm) > 0 {
			globalTargets = make([]*wsConn, 0, len(gm))
			for _, wc := range gm {
				if wc != nil && !wc.probeMode {
					globalTargets = append(globalTargets, wc)
				}
			}
		}
	}
	cs.mu.RUnlock()

	for _, wc := range sessionTargets {
		fnSession(wc)
	}
	for _, wc := range globalTargets {
		fnGlobal(wc)
	}
}
