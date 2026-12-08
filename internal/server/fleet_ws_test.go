package server

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/fleet"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"

	"github.com/gorilla/websocket"
)

// memPipeListener serves real HTTP/WebSocket traffic over in-memory net.Pipe
// pairs so tests run hermetically without binding OS loopback TCP sockets.
type memPipeListener struct {
	ch     chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newMemPipeListener() *memPipeListener {
	return &memPipeListener{
		ch:     make(chan net.Conn, 8),
		closed: make(chan struct{}),
	}
}

func (l *memPipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *memPipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *memPipeListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

func (l *memPipeListener) DialContext(context.Context, string, string) (net.Conn, error) {
	clientConn, serverConn := net.Pipe()
	select {
	case l.ch <- serverConn:
		return clientConn, nil
	case <-l.closed:
		_ = clientConn.Close()
		_ = serverConn.Close()
		return nil, net.ErrClosed
	}
}

type fakeFleetTerminalSession struct {
	id        string
	mu        sync.Mutex
	frames    chan fleet.Frame
	cancelled bool
}

func newFakeFleetTerminalSession(id string) *fakeFleetTerminalSession {
	return &fakeFleetTerminalSession{
		id:     id,
		frames: make(chan fleet.Frame, 4),
	}
}

func (f *fakeFleetTerminalSession) ID() string { return f.id }

func (f *fakeFleetTerminalSession) Subscribe() ([]byte, <-chan fleet.Frame, func()) {
	cancel := func() {
		f.mu.Lock()
		f.cancelled = true
		f.mu.Unlock()
	}
	return nil, f.frames, cancel
}

func (f *fakeFleetTerminalSession) Write([]byte) error { return nil }
func (f *fakeFleetTerminalSession) Resize(int, int)    {}

func dialFleetTerminalTest(t *testing.T, wsSrv *WSServer, userID int64, tv int64, termID string) *websocket.Conn {
	t.Helper()
	t.Setenv("KRATOS_HTTP_AUTH_DISABLED", "")
	t.Setenv("DEPLOY_ENV", "production")
	prev := auth.SetSecretForTesting(testSecret)
	t.Cleanup(func() { auth.SetSecretForTesting(prev) })

	token, err := auth.IssueTokenForPrincipal(auth.Principal{
		UserID:       userID,
		Access:       "admin",
		Roles:        []string{"superadmin"},
		TokenVersion: tv,
	}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	sess := newFakeFleetTerminalSession(termID)
	ep := NewFleetEndpoints(nil, loggateway.NewNoop())
	ep.SetRevocationRegistrar(wsSrv)
	ep.sessionLookup = func(_ context.Context, id string) (fleetTerminalSession, bool) {
		if id == termID {
			return sess, true
		}
		return nil, false
	}

	ln := newMemPipeListener()
	srv := &http.Server{Handler: http.HandlerFunc(ep.handleTerminal)}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
	})

	uidStr := strconv.FormatInt(userID, 10)
	before := extraConnCountForUser(wsSrv, uidStr)
	dialer := websocket.Dialer{NetDialContext: ln.DialContext}
	wsURL := "ws://127.0.0.1/v1/fleet/terminal-ws?id=" + termID
	hdr := http.Header{"Authorization": []string{"Bearer " + token}}
	conn, _, err := dialer.Dial(wsURL, hdr)
	if err != nil {
		t.Fatalf("dial fleet terminal ws: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	waitExtraConnCount(t, wsSrv, uidStr, before+1)
	return conn
}

// expectCloseCodeAsync starts reading from client in the background so
// synchronous net.Pipe() writes (WriteControl close frame) never deadlock
// waiting for a reader before the server closes the connection.
func expectCloseCodeAsync(t *testing.T, client *websocket.Conn, want int) func() {
	t.Helper()
	errCh := make(chan error, 1)
	go func() {
		_ = client.SetReadDeadline(time.Now().Add(3 * time.Second))
		for {
			if _, _, err := client.ReadMessage(); err != nil {
				errCh <- err
				return
			}
		}
	}()
	return func() {
		t.Helper()
		select {
		case err := <-errCh:
			var ce *websocket.CloseError
			if !websocket.IsCloseError(err, want) {
				if cErr, ok := err.(*websocket.CloseError); ok {
					ce = cErr
				}
				t.Fatalf("close err = %v (code=%v), want close code %d", err, ce, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for close code %d", want)
		}
	}
}

func TestFleetWS_RevokeUserConnectionsClosesWith4401(t *testing.T) {
	wsSrv := newRevocationTestWSServer(t)
	client := dialFleetTerminalTest(t, wsSrv, 7, 1, "term-1")
	waitClose := expectCloseCodeAsync(t, client, wsCloseCodeSessionRevoked)

	wsSrv.revokeUserConnections(7, "session_revoked")

	waitClose()
	waitExtraConnCount(t, wsSrv, "7", 0)
}

func TestFleetWS_SweepClosesStaleAndDeletedAccountWith4401(t *testing.T) {
	t.Run("bumped token version", func(t *testing.T) {
		wsSrv := newRevocationTestWSServer(t)
		auth.SetTokenVersionChecker(fakeTvChecker{versions: map[int64]int64{7: 1}})
		defer auth.SetTokenVersionChecker(nil)

		client := dialFleetTerminalTest(t, wsSrv, 7, 1, "term-stale")
		waitClose := expectCloseCodeAsync(t, client, wsCloseCodeSessionRevoked)

		// Bump version on server side and sweep.
		auth.SetTokenVersionChecker(fakeTvChecker{versions: map[int64]int64{7: 2}})
		wsSrv.sweepRevokedConnections(context.Background())

		waitClose()
		waitExtraConnCount(t, wsSrv, "7", 0)
	})

	t.Run("deleted account", func(t *testing.T) {
		wsSrv := newRevocationTestWSServer(t)
		auth.SetTokenVersionChecker(fakeTvChecker{versions: map[int64]int64{7: 1}})
		defer auth.SetTokenVersionChecker(nil)

		client := dialFleetTerminalTest(t, wsSrv, 7, 1, "term-deleted")
		waitClose := expectCloseCodeAsync(t, client, wsCloseCodeSessionRevoked)

		auth.SetTokenVersionChecker(fakeTvChecker{err: biz.ErrAdminNotFound})
		wsSrv.sweepRevokedConnections(context.Background())

		waitClose()
		waitExtraConnCount(t, wsSrv, "7", 0)
	})
}

func TestFleetWS_NaturalCloseUnregistersConn(t *testing.T) {
	wsSrv := newRevocationTestWSServer(t)
	client := dialFleetTerminalTest(t, wsSrv, 7, 0, "term-natural")

	_ = client.Close()
	waitExtraConnCount(t, wsSrv, "7", 0)
}
