//go:build contract

package contract

import (
	"reflect"
	"testing"
	"time"
)

// GET /api/herdr/computers and /api/herdr/computers/<id>/<rest>
// (electron/herdr/computers.ts): the herdr ops the native app answers on
// its in-app browser host socket. A fake host stands in for the app.
func TestCtHerdrComputers(t *testing.T) {
	// route: GET /api/herdr/computers
	c := newClient(t)
	iabNoHost(t, c)
	noApp := map[string]any{"error": map[string]any{
		"code":    "computers_unavailable",
		"message": "other computers are reached through the Alma desktop app, which isn't connected to this server",
	}}
	const id = "0123456789abcdef"
	if got := c.get("/api/herdr/computers").Want(503).Obj(); !reflect.DeepEqual(got, noApp) {
		t.Fatalf("no app: %v", got)
	}
	if got := c.post("/api/herdr/computers/"+id+"/send", map[string]any{}).Want(503).Obj(); !reflect.DeepEqual(got, noApp) {
		t.Fatalf("no app remote: %v", got)
	}

	h := iabHost(t, c, nil, 0)
	h.p.waitMsg(5*time.Second, "welcome", func(m map[string]any) bool { return m["type"] == "welcome" })
	eventually(t, 5*time.Second, "host connected", func() bool {
		return c.get("/api/iab/host").Want(200).Obj()["connected"] == true
	})
	echo := func(op string, body any) map[string]any {
		return map[string]any{"ct": "host", "op": op, "body": body}
	}
	if got := c.get("/api/herdr/computers").Want(200).Obj(); !reflect.DeepEqual(got, echo("herdr-computers", map[string]any{})) {
		t.Fatalf("list: %v", got)
	}
	got := c.post("/api/herdr/computers/"+id+"/send?x=1&y=%20", map[string]any{"thread_id": "t", "text": "hi", "message_id": "m"}).Want(200).Obj()
	want := echo("herdr-remote", map[string]any{"host": id, "method": "POST", "path": "/api/herdr/send?x=1&y=%20", "body": map[string]any{"text": "hi"}})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("send: %v", got)
	}
	got = c.get("/api/herdr/computers/" + id + "/workspaces").Want(200).Obj()
	if want := echo("herdr-remote", map[string]any{"host": id, "method": "GET", "path": "/api/herdr/workspaces"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("workspaces: %v", got)
	}
	h.mu.Lock()
	h.reply = func(op string, body map[string]any) (any, any, bool) {
		return 502, map[string]any{"error": "tunnel closed"}, true
	}
	h.mu.Unlock()
	if got := c.get("/api/herdr/computers/" + id + "/workspaces").Want(502).Obj(); !reflect.DeepEqual(got, map[string]any{"error": "tunnel closed"}) {
		t.Fatalf("status: %v", got)
	}
}
