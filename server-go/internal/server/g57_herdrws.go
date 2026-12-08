package server

// G57: /ws/herdr while Node is idle. The native desktop keeps /ws/herdr
// open from launch (desktop-native/internal/herdr/store.go), as do the
// phone apps on their Agents page, and the socket is Node's (index.ts
// serveEvents), so the proxy started Node for it on every launch. On a
// machine with no herdr at all (G22's idleOffline) the service a woken
// Node builds is offline and stays quiet until herdr comes up, so Go
// takes the socket and sends what Node sends on connect
// (herdr.Service.IdleEvents). Once Node is ready (herdr appearing wakes
// it, g23_herdrwatch.go) Go closes the socket (1012 service restart); the
// clients redial at once after a socket that delivered anything, and
// reach Node's. Node reads nothing on the socket, so neither does Go.
//
// Kill switch ALMA_NODE_GEN_LAZY_HERDRWS=1.

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/terminal"
)

const herdrWSPath = "/ws/herdr"

// herdrWSPing is index.ts PING_MS: a client that misses a pong is dropped.
var herdrWSPing = 20 * time.Second

// herdrWSHandover waits for the Node service the client is handed to.
var herdrWSHandover = func(s *Server, ctx context.Context) error { return s.waitReady(ctx) }

// herdrSocketIdle serves /ws/herdr while Node is idle; false: Node's.
func (s *Server) herdrSocketIdle(w http.ResponseWriter, r *http.Request) bool {
	if s.herdrSvc == nil || terminal.Pathname(r.RequestURI) != herdrWSPath || !s.idleFor("HERDRWS") {
		return false
	}
	if s.revoked(r.Context(), r.Header) {
		return false // Node's close 4403
	}
	// serveEvents: any client but the desktop counts as the phone.
	q, err := url.ParseQuery(rawQuery(r.RequestURI))
	if err != nil {
		return false // a query URLSearchParams reads its own way
	}
	msgs, ok := s.herdrSvc.IdleEvents(r.Context(), q.Get("client") != "desktop")
	if !ok {
		return false
	}
	if isPhoneRequest(r.Header) {
		s.Bridge.PhoneSeen()
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // like the ws package: any Origin
		CompressionMode:    websocket.CompressionDisabled,
	})
	if err != nil {
		return true
	}
	conn.SetReadLimit(100 << 20) // ws's default maxPayload
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, m := range msgs {
		if conn.Write(ctx, websocket.MessageText, jsonx.Marshal(m)) != nil {
			_ = conn.CloseNow()
			return true
		}
	}
	go func() {
		if herdrWSHandover(s, ctx) == nil {
			_ = conn.Close(websocket.StatusServiceRestart, "")
		}
	}()
	go func() { // keepAlive
		t := time.NewTicker(herdrWSPing)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			pctx, pcancel := context.WithTimeout(ctx, herdrWSPing)
			err := conn.Ping(pctx)
			pcancel()
			if err != nil {
				_ = conn.CloseNow()
				return
			}
		}
	}()
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			_ = conn.CloseNow()
			return true
		}
	}
}

// rawQuery is the query of a request URI (after ?, before #).
func rawQuery(uri string) string {
	if i := strings.IndexByte(uri, '#'); i >= 0 {
		uri = uri[:i]
	}
	if i := strings.IndexByte(uri, '?'); i >= 0 {
		return uri[i+1:]
	}
	return ""
}
