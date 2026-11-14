//go:build contract

package contract

import (
	"strings"
	"testing"
)

func TestWeixinNotConnected(t *testing.T) {
	c := newClient(t)
	// route: GET /api/weixin/status
	// The log paths are "" until a bridge exists; B95's QR login creates one
	// earlier in a full run, after which they name today's log files.
	st := c.get("/api/weixin/status").Want(200).Obj()
	for _, k := range []string{"logFile", "bridgeLogFile"} {
		if v, ok := st[k].(string); !ok || (v != "" && !strings.HasSuffix(v, ".log")) {
			t.Fatalf("weixin status %s: %#v", k, st[k])
		}
		st[k] = ""
	}
	assertShape(t, "weixin status", st, obj{
		"running": false, "loggedIn": false, "startedAt": "null", "lastEventTime": "null", "logFile": "", "bridgeLogFile": "",
	})
	// route: POST /api/weixin/logout
	// Without a bridge there is nothing to log out of.
	assertShape(t, "weixin logout", c.post("/api/weixin/logout", map[string]any{}).Want(200).Obj(), obj{"ok": true})
	c.get("/api/weixin/status").Want(200)
	// GET /api/weixin/qrcode is not exercised: it creates the bridge and
	// starts a real WeChat login against Tencent's servers.
}
