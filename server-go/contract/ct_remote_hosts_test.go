//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"
)

// Remote hosts are rows in SQLite plus an ssh(1) transport. The only target
// used here is 127.0.0.1 on port 1, where nothing listens: ssh fails fast
// (BatchMode, connection refused) and no real machine is contacted.

var remoteHostShape = obj{"id": "string", "name": "string", "sshTarget": "string", "port": "number|null",
	"identityFile": "string|null", "source": "string", "createdAt": "string", "updatedAt": "string"}

func TestCtRemoteHosts(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")

	// route: GET /api/remote-hosts/ssh-config
	sc := c.get("/api/remote-hosts/ssh-config").Want(200).Arr()
	for _, h := range sc {
		assertShape(t, "ssh-config[]", h, obj{"alias": "string"})
	}

	// route: POST /api/remote-hosts
	wantErr(t, c.post("/api/remote-hosts", map[string]any{}), 400, "sshTarget is required (an ~/.ssh/config alias or user@host)")
	wantErr(t, c.post("/api/remote-hosts", map[string]any{"sshTarget": "   "}), 400, "sshTarget is required (an ~/.ssh/config alias or user@host)")
	target := uniq("ct") + "@127.0.0.1"
	mark := ws.mark()
	h := c.post("/api/remote-hosts", map[string]any{"sshTarget": "  " + target + "  ", "port": 1, "identityFile": "  ", "source": "bogus"}).Want(201).Obj()
	assertShape(t, "create", h, remoteHostShape)
	id := str(h["id"])
	t.Cleanup(func() { c.del("/api/remote-hosts/" + esc(id)) })
	if h["sshTarget"] != target || h["name"] != target || h["port"] != float64(1) || h["identityFile"] != nil || h["source"] != "manual" {
		t.Fatalf("created host: %v", h)
	}
	ev := ws.waitFor(mark, 10*time.Second, "remote_host_created", func(m map[string]any) bool {
		return m["type"] == "remote_host_created" && dig(m, "data", "id") == id
	})
	assertShape(t, "ws remote_host_created", ev["data"], remoteHostShape)

	dup := c.post("/api/remote-hosts", map[string]any{"sshTarget": target})
	wantErr(t, dup, 409, "")
	assertShape(t, "duplicate", dup.Obj(), obj{"error": "Remote host with this target already exists", "host": remoteHostShape})
	if dig(dup.Obj(), "host", "id") != id {
		t.Fatalf("duplicate names another host: %s", dup.Body)
	}

	// A named ssh_config host with a string port: port is dropped.
	alias := uniq("ct-alias")
	h2 := c.post("/api/remote-hosts", map[string]any{"sshTarget": alias, "name": " CT Alias ", "port": "22", "identityFile": " ~/.ssh/ct_none ", "source": "ssh_config"}).Want(201).Obj()
	id2 := str(h2["id"])
	t.Cleanup(func() { c.del("/api/remote-hosts/" + esc(id2)) })
	if h2["name"] != "CT Alias" || h2["port"] != nil || h2["identityFile"] != "~/.ssh/ct_none" || h2["source"] != "ssh_config" {
		t.Fatalf("ssh_config host: %v", h2)
	}

	// route: GET /api/remote-hosts
	list := c.get("/api/remote-hosts").Want(200).Arr()
	found := false
	for _, x := range list {
		assertShape(t, "remote-hosts[]", x, obj{"id": "string", "sshTarget": "string", "status": obj{"state": "string"}, "workspaceCount": "number"})
		if dig(x, "id") == id {
			found = true
			if dig(x, "workspaceCount") != float64(0) || dig(x, "status", "state") != "unknown" {
				t.Fatalf("new host in list: %v", x)
			}
		}
	}
	if !found {
		t.Fatalf("list lacks %s", id)
	}
	// A registered alias is no longer offered from ~/.ssh/config.
	for _, x := range c.get("/api/remote-hosts/ssh-config").Want(200).Arr() {
		if dig(x, "alias") == alias {
			t.Fatalf("ssh-config still offers registered alias %s", alias)
		}
	}

	// route: POST /api/remote-hosts/:id/test
	wantErr(t, c.post("/api/remote-hosts/ct-nope/test", nil), 404, "Remote host not found")
	tr := c.post("/api/remote-hosts/"+esc(id)+"/test", nil).Want(200).Obj()
	assertShape(t, "test", tr, obj{"ok": false, "latencyMs": "number", "error": "string"})
	eventually(t, 10*time.Second, "status error after a failed test", func() bool {
		for _, x := range c.get("/api/remote-hosts").Want(200).Arr() {
			if dig(x, "id") == id {
				return dig(x, "status", "state") == "error"
			}
		}
		return false
	})

	// route: GET /api/remote-hosts/:id/browse
	wantErr(t, c.get("/api/remote-hosts/ct-nope/browse"), 404, "Remote host not found")
	br := c.get("/api/remote-hosts/" + esc(id) + "/browse?path=/tmp")
	if br.Status != 500 || strings.TrimSpace(str(br.Obj()["error"])) == "" {
		t.Fatalf("browse an unreachable host: %d %s", br.Status, br.Body)
	}

	// route: DELETE /api/remote-hosts/:id
	mark = ws.mark()
	c.del("/api/remote-hosts/" + esc(id)).Want(204)
	ev = ws.waitFor(mark, 10*time.Second, "remote_host_deleted", func(m map[string]any) bool {
		return m["type"] == "remote_host_deleted" && dig(m, "data", "id") == id
	})
	assertShape(t, "ws remote_host_deleted", ev["data"], obj{"id": id})
	wantErr(t, c.del("/api/remote-hosts/"+esc(id)), 404, "Remote host not found")
	wantErr(t, c.post("/api/remote-hosts/"+esc(id)+"/test", nil), 404, "Remote host not found")
	for _, x := range c.get("/api/remote-hosts").Want(200).Arr() {
		if dig(x, "id") == id {
			t.Fatalf("deleted host still listed")
		}
	}
	// The target is free again.
	h3 := c.post("/api/remote-hosts", map[string]any{"sshTarget": target}).Want(201).Obj()
	c.del("/api/remote-hosts/" + esc(str(h3["id"]))).Want(204)
}
