//go:build contract

package contract

import (
	"testing"
)

// Edges of the remote_hosts writes the Go server owns (internal/remotehosts):
// field types Node coerces or throws on, and the list order.

func TestCtRemoteHostsEdges(t *testing.T) {
	c := newClient(t)
	cleanup := func(id string) { t.Cleanup(func() { c.del("/api/remote-hosts/" + esc(id)) }) }

	// route: POST /api/remote-hosts
	// Falsy targets are missing; a truthy non-string throws in Node (500).
	for _, v := range []any{nil, false, 0, ""} {
		wantErr(t, c.post("/api/remote-hosts", map[string]any{"sshTarget": v}), 400, "sshTarget is required (an ~/.ssh/config alias or user@host)")
	}
	if r := c.post("/api/remote-hosts", map[string]any{"sshTarget": 5}); r.Status != 500 {
		t.Fatalf("numeric sshTarget: %d %s", r.Status, r.Body)
	}

	// A blank name falls back to the target; null identityFile stays null.
	a := uniq("ct-edge-a")
	h := c.post("/api/remote-hosts", map[string]any{"sshTarget": a, "name": "  ", "identityFile": nil, "port": nil}).Want(201).Obj()
	cleanup(str(h["id"]))
	if h["name"] != a || h["identityFile"] != nil || h["port"] != nil || h["source"] != "manual" {
		t.Fatalf("blank name: %v", h)
	}
	// A duplicate is refused before the other fields are read.
	dup := c.post("/api/remote-hosts", map[string]any{"sshTarget": " " + a, "name": 7})
	wantErr(t, dup, 409, "Remote host with this target already exists")

	// A fractional port is stored as given.
	b := uniq("ct-edge-b")
	h2 := c.post("/api/remote-hosts", map[string]any{"sshTarget": b, "port": 22.5}).Want(201).Obj()
	cleanup(str(h2["id"]))
	if h2["port"] != 22.5 {
		t.Fatalf("fractional port: %v", h2)
	}
	// A non-string name throws once the target is free.
	if r := c.post("/api/remote-hosts", map[string]any{"sshTarget": uniq("ct-edge-c"), "name": 7}); r.Status != 500 {
		t.Fatalf("numeric name: %d %s", r.Status, r.Body)
	}

	// route: GET /api/remote-hosts
	// Newest first.
	list := c.get("/api/remote-hosts").Want(200).Arr()
	ia, ib := -1, -1
	for i, x := range list {
		switch dig(x, "id") {
		case h["id"]:
			ia = i
		case h2["id"]:
			ib = i
		}
	}
	if ia < 0 || ib < 0 || (h["createdAt"] != h2["createdAt"] && ib > ia) {
		t.Fatalf("list order: a=%d b=%d", ia, ib)
	}

	// route: DELETE /api/remote-hosts/:id
	// Deleting an unknown host is a 404 (its daemon is disposed anyway).
	wantErr(t, c.del("/api/remote-hosts/"+esc(uniq("ct-none"))), 404, "Remote host not found")
}
