//go:build contract

package contract

import (
	"testing"
	"time"
)

// Plugin provider routes. The sandbox has no plugins installed, so these
// cover the not-a-plugin and unknown-plugin answers; signing in to a real
// plugin provider would open a browser.

func TestProviderPluginRoutesRejectNonPlugin(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	p, _ := ctProvider(t, c, llm, "custom")
	id := esc(str(p["id"]))
	// route: POST /api/providers/:id/authenticate
	errContains(t, c.post("/api/providers/"+id+"/authenticate", nil).Want(400), "Not a plugin provider")
	// route: POST /api/providers/:id/logout
	errContains(t, c.post("/api/providers/"+id+"/logout", nil).Want(400), "Not a plugin provider")
	// route: GET /api/providers/:id/accounts
	errContains(t, c.get("/api/providers/"+id+"/accounts").Want(400), "Not a plugin provider")
	// route: DELETE /api/providers/:id/accounts/:accountId
	errContains(t, c.del("/api/providers/"+id+"/accounts/acct-1").Want(400), "Not a plugin provider")
	// route: POST /api/providers/:id/refresh-quotas
	errContains(t, c.post("/api/providers/"+id+"/refresh-quotas", nil).Want(400), "Not a plugin provider")
	// Unknown non-plugin ids answer the same.
	errContains(t, c.post("/api/providers/"+uniq("ct-none")+"/logout", nil).Want(400), "Not a plugin provider")
}

func TestProviderPluginRoutesUnknownPlugin(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/providers")
	id := "plugin:" + uniq("ct-nope")
	eid := esc(id)
	const multi = "Provider does not support multiple accounts"

	// route: GET /api/providers/:id/accounts
	errContains(t, c.get("/api/providers/"+eid+"/accounts").Want(400), multi)
	// route: DELETE /api/providers/:id/accounts/:accountId
	errContains(t, c.del("/api/providers/"+eid+"/accounts/acct-1").Want(400), multi)
	// route: POST /api/providers/:id/refresh-quotas
	errContains(t, c.post("/api/providers/"+eid+"/refresh-quotas", nil).Want(400), multi)

	// route: POST /api/providers/:id/authenticate
	mark := ws.mark()
	r := c.post("/api/providers/"+eid+"/authenticate", nil).Want(200).Obj()
	assertShape(t, "authenticate unknown", r, obj{"success": false, "error": "Provider '" + id + "' not found"})

	// route: POST /api/providers/:id/logout
	assertShape(t, "logout unknown", c.post("/api/providers/"+eid+"/logout", nil).Want(200).Obj(), obj{"success": true})
	// Logout broadcasts even for an unknown plugin; a failed authenticate does not.
	ev := ws.waitFor(mark, 5*time.Second, "provider_updated", isType("provider_updated"))
	if dig(ev, "data", "id") != id {
		t.Fatalf("first provider_updated after a failed authenticate is %v, want the logout's", ev)
	}
}
