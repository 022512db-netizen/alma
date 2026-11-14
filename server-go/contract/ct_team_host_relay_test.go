//go:build contract

package contract

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The team relay tunnel (B18: the Go server runs it, and holds the member
// listener's sockets, when its team-host group is on; Node otherwise). The
// relay is the in-process mock from ct_mobile_relay_link_test.go — no real
// relay or account is contacted — and what crosses it (the register frame,
// member HTTP and a member /ws/team through the tunnel, revocation, the
// tunnel stopping) must match testdata/team-host-relay.golden.txt,
// recorded from Node, in every mode.

func TestCtTeamHostRelay(t *testing.T) {
	c := newClient(t)
	st := c.get("/api/mobile-relay/status").Want(200).Obj()
	if st["hasToken"] == true || st["enabled"] == true {
		t.Skipf("this server already has Remote Access set up (enabled=%v hasToken=%v); the test would replace it", st["enabled"], st["hasToken"])
	}
	beforeRelay, _ := c.get("/api/settings").Want(200).Obj()["mobileRelay"].(map[string]any)
	t.Cleanup(func() {
		c.post("/api/mobile-relay/token", map[string]any{"relayToken": ""})
		restore := map[string]any{"enabled": false, "serverUrl": ""}
		for k, v := range beforeRelay {
			if k != "registrationKey" && k != "retiredCodes" {
				restore[k] = v
			}
		}
		c.put("/api/settings", map[string]any{"mobileRelay": restore})
	})
	relay := newCtMockRelay(t)
	if !strings.HasPrefix(relay.srv.URL, "http://127.0.0.1:") {
		t.Fatalf("mock relay is not local: %s", relay.srv.URL)
	}
	c.put("/api/settings", map[string]any{"mobileRelay": map[string]any{"enabled": false, "serverUrl": relay.srv.URL}}).Want(200)
	c.post("/api/mobile-relay/token", map[string]any{"relayToken": "ct-team-relay-token"}).Want(200)

	h, _ := ctHostTeam(t, c)
	var lines []string
	rec := func(k, v string) { lines = append(lines, k+": "+strings.ReplaceAll(v, h.name, "TEAM")) }
	teamRelay := func() map[string]any {
		return c.get("/api/team/status").Want(200).Obj()["host"].(map[string]any)["relay"].(map[string]any)
	}
	rec("relay off", fmt.Sprintf("%v %v %v", teamRelay()["enabled"], teamRelay()["state"], teamRelay()["url"]))

	// route: POST /api/team/host/enable
	c.post("/api/team/host/enable", map[string]any{"relay": true}).Want(200)
	code := str(dig(c.get("/api/settings").Want(200).Obj(), "team", "host", "relayCode"))
	if code == "" {
		t.Fatal("no team relay code minted")
	}
	a := relay.accept(t, ctSha256Hex(code))
	f := a.next(t)
	var reg map[string]any
	if err := json.Unmarshal(f.data, &reg); err != nil || reg["t"] != "register" || reg["tokenHash"] != a.th {
		t.Fatalf("register: %s", f.data)
	}
	name, _ := reg["name"].(string)
	if !strings.HasPrefix(name, "team:") {
		t.Fatalf("register name %q", name)
	}
	rec("register", strings.Replace(strings.Replace(string(f.data), a.th, "TH", 1), `"name":`+string(must(json.Marshal(name))), `"name":"team:NAME"`, 1))
	a.send(t, map[string]any{"t": "registered", "proto": 2})
	var r map[string]any
	eventually(t, 15*time.Second, "team relay connected", func() bool { r = teamRelay(); return r["state"] == "connected" })
	rec("connected", fmt.Sprintf("%v %v %v %v", r["enabled"], r["signedIn"], r["url"] == relay.srv.URL+"/c/"+code, r["lastError"]))

	// Member HTTP through the tunnel.
	n := 0
	hreq := func(method, path string, headers map[string]any, body string) string {
		n++
		id := fmt.Sprintf("q%d", n)
		m := map[string]any{"t": "hreq", "id": id, "method": method, "path": path, "headers": headers}
		if body != "" {
			m["b"] = base64.StdEncoding.EncodeToString([]byte(body))
		}
		a.send(t, m)
		return a.exchange(t, id)
	}
	rec("ping", hreq("GET", "/api/team/ping", map[string]any{}, ""))
	page := hreq("GET", "/invite", map[string]any{}, "")
	if i := strings.Index(page, " | body "); i >= 0 {
		j := strings.LastIndex(page, " | hend")
		page = page[:i] + " | body sha256=" + ctSha256Hex(strings.ReplaceAll(page[i+len(" | body "):j], h.name, "TEAM")) + " | hend"
	}
	rec("invite", page)
	rec("options", hreq("OPTIONS", "/api/team/channels", map[string]any{"origin": "http://ct.invalid"}, ""))
	rec("me unauthorized", hreq("GET", "/api/team/me", map[string]any{}, ""))
	rec("join no code", hreq("POST", "/api/team/join", map[string]any{"content-type": "application/json"}, `{}`))
	rec("catch-all", hreq("GET", "/api/team/nope", map[string]any{}, ""))
	inv := c.post("/api/team/host/invites", map[string]any{"name": "Relay Member"}).Want(200).Obj()
	joined := hreq("POST", "/api/team/join", map[string]any{"content-type": "application/json"}, `{"code":`+string(must(json.Marshal(inv["code"])))+`,"name":"Relay Member"}`)
	i := strings.Index(joined, " | body ")
	var jb map[string]any
	if i < 0 || json.Unmarshal([]byte(joined[i+len(" | body "):strings.LastIndex(joined, " | hend")]), &jb) != nil || jb["token"] == nil {
		t.Fatalf("join over the relay: %s", joined)
	}
	rec("join", fmt.Sprintf("%s %v %v", joined[:i], dig(jb, "member", "name"), jb["teamName"] == h.name))
	token := str(jb["token"])
	memberID := str(dig(jb, "member", "id"))
	auth := map[string]any{"authorization": "Bearer " + token}
	me := hreq("GET", "/api/team/me", auth, "")
	rec("me", me[:strings.Index(me, " | body ")])
	rec("policy", hreq("GET", "/api/team/policy", auth, ""))

	// A member socket through the tunnel: the member list, then the hello.
	frame := func() map[string]any {
		f := a.next(t)
		if !f.text {
			// [kind, len(id), id, payload]: 4 a text message, 3 binary.
			if len(f.data) < 2 || len(f.data) < 2+int(f.data[1]) {
				t.Fatalf("frame %q", f.data)
			}
			k := int(f.data[0])
			return map[string]any{"t": "wmsg", "kind": k, "id": string(f.data[2 : 2+int(f.data[1])]), "s": string(f.data[2+int(f.data[1]):])}
		}
		var m map[string]any
		if err := json.Unmarshal(f.data, &m); err != nil {
			t.Fatalf("frame %q", f.data)
		}
		return m
	}
	msgType := func(m map[string]any) string {
		s, _ := m["s"].(string)
		if b, ok := m["b"].(string); ok {
			raw, _ := base64.StdEncoding.DecodeString(b)
			s = string(raw)
		}
		var v map[string]any
		_ = json.Unmarshal([]byte(s), &v)
		return fmt.Sprintf("wmsg kind=%v %v team=%v", m["kind"], v["type"], v["team"])
	}
	a.send(t, map[string]any{"t": "wopen", "id": "w1", "path": "/ws/team?token=" + token})
	rec("wopen", fmt.Sprint(frame()))
	for _, k := range []string{"ws first", "ws second"} {
		m := frame()
		if m["t"] != "wmsg" {
			rec(k, fmt.Sprint(m))
			continue
		}
		rec(k, msgType(m))
	}
	a.send(t, map[string]any{"t": "wopen", "id": "w2", "path": "/ws/team?token=alma_tm_bogus"})
	rec("wopen bad token", fmt.Sprint(frame()))

	// Revoking the member closes its socket.
	c.post("/api/team/host/members/"+esc(memberID)+"/revoke", nil).Want(200)
	for {
		m := frame()
		if m["t"] == "wclose" {
			rec("revoked", fmt.Sprint(m))
			break
		}
		rec("before close", msgType(m))
	}
	rec("me revoked", hreq("GET", "/api/team/me", auth, ""))

	// Turning the relay off stops the tunnel.
	c.post("/api/team/host/enable", map[string]any{"relay": false}).Want(200)
	rec("relay off closed", a.waitClosed(t))
	eventually(t, 15*time.Second, "team relay stopped", func() bool { r = teamRelay(); return r["state"] == "stopped" })
	rec("stopped", fmt.Sprintf("%v %v %v", r["enabled"], r["url"], r["lastError"]))

	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "team-host-relay.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, _ := os.ReadFile(golden)
	if got == string(want) {
		return
	}
	wl := strings.Split(string(want), "\n")
	gl := strings.Split(got, "\n")
	for i := 0; i < len(gl) || i < len(wl); i++ {
		var g, w string
		if i < len(gl) {
			g = gl[i]
		}
		if i < len(wl) {
			w = wl[i]
		}
		if g != w {
			t.Errorf("line %d:\n got %.2000s\nwant %.2000s", i+1, g, w)
			break
		}
	}
	t.Fatalf("differs from %s; got:\n%s", golden, got)
}
