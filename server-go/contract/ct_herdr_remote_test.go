//go:build contract

package contract

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// /api/herdr-remote/<token>/<host><rest> reaches another computer's herdr
// through the relay. The token is a per-launch secret only the renderer is
// given (over Electron IPC), so a black-box client never holds one: every
// path it can send is an unknown path. The proxying itself is not
// reachable from here (no server but Electron's configures a tunnel);
// TestCtHerdrRemoteGo sends well-formed paths with the token contract.sh
// fixes for both servers.

func TestCtHerdrRemoteUnknownPath(t *testing.T) {
	c := newClient(t)
	want := obj{"error": obj{"code": "not_found", "message": "unknown remote path"}}
	// route: USE /api/herdr-remote/
	for _, p := range []string{
		"/api/herdr-remote/",
		"/api/herdr-remote/abc",
		"/api/herdr-remote/abc/0123456789abcdef/api/herdr/info",
		"/api/herdr-remote/" + strings.Repeat("a", 64) + "/0123456789abcdef/api/herdr/mutes",
		"/api/herdr-remote/abc/not-a-host/api/herdr/info",
	} {
		assertShape(t, "GET "+p, c.get(p).Want(404).Obj(), want)
	}
	assertShape(t, "POST", c.post("/api/herdr-remote/abc/0123456789abcdef/api/herdr/rpc", map[string]any{"method": "ping"}).Want(404).Obj(), want)
	assertShape(t, "PUT", c.put("/api/herdr-remote/abc/0123456789abcdef/api/herdr/mutes", map[string]any{"tab": "x"}).Want(404).Obj(), want)
	assertShape(t, "DELETE", c.del("/api/herdr-remote/abc/0123456789abcdef/api/herdr/live-activity").Want(404).Obj(), want)
}

func TestCtHerdrRemoteSocketUnknownPath(t *testing.T) {
	// route: WS /api/herdr-remote/:rest
	for _, p := range []string{
		"/api/herdr-remote/abc/0123456789abcdef/ws/herdr",
		"/api/herdr-remote/nothing",
	} {
		u := "ws" + strings.TrimPrefix(ctBase, "http") + p
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		conn, _, err := websocket.Dial(ctx, u, nil)
		if err != nil {
			cancel()
			t.Fatalf("dial %s: %v", p, err)
		}
		_, _, err = conn.Read(ctx)
		cancel()
		var ce websocket.CloseError
		if !errors.As(err, &ce) || ce.Code != 4404 || ce.Reason != "unknown remote path" {
			t.Fatalf("%s: read err %v, want close 4404 \"unknown remote path\"", p, err)
		}
		conn.CloseNow()
	}
}
