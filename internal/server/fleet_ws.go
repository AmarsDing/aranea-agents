package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz/fleet"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/gorilla/websocket"
)

// ============================================================================
// Harness 多任务运行台的两个非 proto 入口（WebSocket/裸 POST 无法用 proto 定义）：
//
//   GET  /v1/fleet/terminal-ws?id=<终端>   浏览器终端字节流。JWT 认证（cookie/
//        Bearer/token 查询参数）+ coding.manage + Origin 白名单（同 /v1/ws）。
//        服务端→浏览器：二进制帧 = 终端输出；文本帧 = {"type":"exit","code":N}。
//        浏览器→服务端：文本帧 {"type":"input","data":"..."} / {"type":"resize","cols":C,"rows":R}。
//   POST /v1/fleet/cli                     agent 终端里 fleetctl 的命令入口。
//        不走 JWT：按每个终端独立的随机令牌（ARANEA_FLEET_TOKEN）识别身份，
//        且只接受本机回环来源——agent 与服务同机运行。
// ============================================================================

// FleetRevocationRegistrar 是运行台终端 WS 接入 WSServer 会话吊销的窄口
// （与 VoiceRevocationRegistrar 同构）：握手成功的 /v1/fleet/terminal-ws 连接
// 经它纳入「pub/sub bump 即时 4401 关闭 + 周期 tv/删号兜底扫描」。
type FleetRevocationRegistrar interface {
	RegisterRevocableConn(c RevocableConn)
	UnregisterRevocableConn(c RevocableConn)
}

type fleetTerminalSession interface {
	ID() string
	Subscribe() ([]byte, <-chan fleet.Frame, func())
	Write(p []byte) error
	Resize(cols, rows int)
}

type fleetSessionLookup func(ctx context.Context, id string) (fleetTerminalSession, bool)

type realFleetTerminalSession struct{ s *fleet.Session }

func (r realFleetTerminalSession) ID() string { return r.s.Info().ID }
func (r realFleetTerminalSession) Subscribe() ([]byte, <-chan fleet.Frame, func()) {
	return r.s.Subscribe()
}
func (r realFleetTerminalSession) Write(p []byte) error  { return r.s.Write(p) }
func (r realFleetTerminalSession) Resize(cols, rows int) { r.s.Resize(cols, rows) }

// FleetEndpoints 挂运行台的终端流与 fleetctl 入口。
type FleetEndpoints struct {
	uc            *fleet.Usecase
	lg            loggateway.Logger
	upgrader      websocket.Upgrader
	revocation    FleetRevocationRegistrar
	sessionLookup fleetSessionLookup
}

// SetRevocationRegistrar 注入会话吊销登记端口（组合根由 NewHTTPServer 传入 *WSServer）。
func (f *FleetEndpoints) SetRevocationRegistrar(r FleetRevocationRegistrar) {
	if f == nil {
		return
	}
	f.revocation = r
}

// NewFleetEndpoints 装配；uc 为空时不注册任何路由。
func NewFleetEndpoints(uc *fleet.Usecase, lg loggateway.Logger) *FleetEndpoints {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &FleetEndpoints{
		uc: uc, lg: lg,
		upgrader: websocket.Upgrader{
			ReadBufferSize: 16 << 10, WriteBufferSize: 64 << 10,
			CheckOrigin: func(r *http.Request) bool {
				if WSOriginAllowed(r) {
					return true
				}
				lg.Warn("fleet WS origin rejected", loggateway.Str("origin", strings.TrimSpace(r.Header.Get("Origin"))))
				return false
			},
		},
	}
}

// RegisterOnKratos 注册路由。
func (f *FleetEndpoints) RegisterOnKratos(srv *kratoshttp.Server) {
	if f == nil || f.uc == nil {
		return
	}
	auth.RegisterNoAuthPath("/v1/fleet/cli")
	srv.HandleFunc("/v1/fleet/terminal-ws", f.handleTerminal)
	srv.HandleFunc("/v1/fleet/cli", f.handleCLI)
	if f.uc.HasRemoteRunners() {
		auth.RegisterNoAuthPath("/v1/fleet/runner")
		srv.HandleFunc("/v1/fleet/runner", f.handleRemoteRunner)
	}
}

type fleetClientMsg struct {
	Type string `json:"type"`
	Data string `json:"data"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

func (f *FleetEndpoints) handleTerminal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	claims, err := wsAuthenticate(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	if !claims.HasPermission("coding.manage") {
		http.Error(w, "coding.manage permission required", http.StatusForbidden)
		return
	}
	var sess fleetTerminalSession
	var ok bool
	termQueryID := strings.TrimSpace(r.URL.Query().Get("id"))
	authCtx := auth.NewContext(r.Context(), claims)
	if f.sessionLookup != nil {
		sess, ok = f.sessionLookup(authCtx, termQueryID)
	} else if f.uc != nil {
		if rawSess, found := f.uc.Session(termQueryID); found && f.uc.TerminalAccess(authCtx, rawSess.Info().ID) == nil {
			sess, ok = realFleetTerminalSession{s: rawSess}, true
		}
	}
	if !ok || sess == nil {
		http.Error(w, "terminal not found", http.StatusNotFound)
		return
	}
	conn, err := f.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	if f.revocation != nil {
		revEntry := &fleetRevocableConn{
			userID:       strconv.FormatInt(claims.UserID, 10),
			sessionID:    "fleet:" + sess.ID(),
			tokenVersion: claims.TokenVersion,
			conn:         conn,
		}
		f.revocation.RegisterRevocableConn(revEntry)
		defer f.revocation.UnregisterRevocableConn(revEntry)
	}

	snapshot, frames, cancel := sess.Subscribe()
	defer cancel()
	done := make(chan struct{})

	// 读：键盘输入与尺寸变化。
	safego.Go(r.Context(), "fleet.ws.read", func() {
		defer close(done)
		conn.SetReadLimit(1 << 20)
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var m fleetClientMsg
			if json.Unmarshal(raw, &m) != nil {
				continue
			}
			switch m.Type {
			case "input":
				_ = sess.Write([]byte(m.Data))
			case "resize":
				sess.Resize(m.Cols, m.Rows)
			}
		}
	})

	write := func(kind int, data []byte) error {
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMessage(kind, data)
	}
	for len(snapshot) > 0 {
		n := min(len(snapshot), 64<<10)
		if write(websocket.BinaryMessage, snapshot[:n]) != nil {
			return
		}
		snapshot = snapshot[n:]
	}
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-done:
			return
		case <-ping.C:
			if write(websocket.PingMessage, nil) != nil {
				return
			}
		case fr, ok := <-frames:
			if !ok {
				// 订阅被断开（输出太快跟不上）或进程退出：让前端重连回放。
				_ = write(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "resubscribe"))
				return
			}
			if fr.Exit {
				msg, _ := json.Marshal(map[string]any{"type": "exit", "code": fr.ExitCode})
				_ = write(websocket.TextMessage, msg)
				continue
			}
			if write(websocket.BinaryMessage, fr.Data) != nil {
				return
			}
		}
	}
}

type fleetCLIRequest struct {
	Cmd  string            `json:"cmd"`
	Args map[string]string `json:"args"`
}

type fleetCLIResponse struct {
	OK     bool   `json:"ok"`
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
}

func (f *FleetEndpoints) handleCLI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	reply := func(status int, resp fleetCLIResponse) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(resp)
	}
	if r.Method != http.MethodPost {
		reply(http.StatusMethodNotAllowed, fleetCLIResponse{Error: "POST only"})
		return
	}
	if !isLoopback(r.RemoteAddr) {
		reply(http.StatusForbidden, fleetCLIResponse{Error: "fleetctl 只接受本机调用"})
		return
	}
	token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	body, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	if err != nil {
		reply(http.StatusBadRequest, fleetCLIResponse{Error: "read body failed"})
		return
	}
	var req fleetCLIRequest
	if err := json.Unmarshal(body, &req); err != nil || strings.TrimSpace(req.Cmd) == "" {
		reply(http.StatusBadRequest, fleetCLIResponse{Error: "body must be {\"cmd\":...,\"args\":{...}}"})
		return
	}
	out, err := f.uc.HandleCLI(r.Context(), token, strings.TrimSpace(req.Cmd), req.Args)
	if err != nil {
		status := http.StatusBadRequest
		msg := err.Error()
		if ae, ok := apierror.From(err); ok {
			msg = ae.Message
			switch ae.Code {
			case apierror.CodeUnauthorized:
				status = http.StatusUnauthorized
			case apierror.CodeNotFound:
				status = http.StatusNotFound
			case apierror.CodeForbidden:
				status = http.StatusForbidden
			}
		}
		reply(status, fleetCLIResponse{Error: msg})
		return
	}
	reply(http.StatusOK, fleetCLIResponse{OK: true, Output: out})
}

func isLoopback(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func (f *FleetEndpoints) handleRemoteRunner(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(code int, message string) {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(fleetCLIResponse{Error: message})
	}
	if r.Method != http.MethodPost {
		fail(http.StatusMethodNotAllowed, "POST only")
		return
	}
	if r.TLS == nil && !isLoopback(r.RemoteAddr) {
		fail(http.StatusForbidden, "runner connection requires TLS")
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(token) == 0 || len(token) > 512 {
		fail(http.StatusUnauthorized, "runner authentication failed")
		return
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, f.uc.RemoteRunnerBodyLimit(token)))
	decoder.DisallowUnknownFields()
	var call fleet.RemoteRunnerCall
	if err := decoder.Decode(&call); err != nil || decoder.Decode(new(any)) != io.EOF {
		fail(http.StatusBadRequest, "invalid runner request")
		return
	}
	reply, err := f.uc.HandleRemoteRunner(r.Context(), token, call)
	if err == nil {
		_ = json.NewEncoder(w).Encode(reply)
		return
	}
	if ae, ok := apierror.From(err); ok {
		switch ae.Code {
		case apierror.CodeUnauthorized:
			fail(http.StatusUnauthorized, ae.Message)
			return
		case apierror.CodeBadRequest:
			fail(http.StatusBadRequest, ae.Message)
			return
		case apierror.CodeConflict, apierror.CodeNotFound, apierror.CodeFailedPrecondition:
			fail(http.StatusConflict, ae.Message)
			return
		}
	}
	fail(http.StatusServiceUnavailable, "runner operation could not be recorded")
}

// fleetRevocableConn 把一条运行台终端 WS 连接适配进 WSServer 的会话吊销机制
// （实现 server.RevocableConn，与 voiceRevocableConn 同构）。
type fleetRevocableConn struct {
	userID       string
	sessionID    string
	tokenVersion int64
	conn         *websocket.Conn
	closeOnce    sync.Once
}

func (c *fleetRevocableConn) RevokeUserID() string      { return c.userID }
func (c *fleetRevocableConn) RevokeTokenVersion() int64 { return c.tokenVersion }
func (c *fleetRevocableConn) RevokeSessionID() string   { return c.sessionID }

func (c *fleetRevocableConn) RevokeClose(code int, reason string) {
	c.closeOnce.Do(func() {
		_ = c.conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(code, reason),
			time.Now().Add(time.Second),
		)
		_ = c.conn.Close()
	})
}
