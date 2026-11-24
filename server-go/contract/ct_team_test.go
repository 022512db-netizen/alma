//go:build contract

package contract

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Team: the loopback /api/team/* routes are scope-agnostic. Hosting, they
// read the local ledger; joined, they relay to the host with the member's
// Bearer token; neither, the relayed ones are 409 "Not a member of any
// team". Hosting runs a second listener (team-host group, see
// ct_team_host_test.go) on a port the test picks, with the relay off, so
// nothing leaves the machine. Member mode joins a fake host served by the
// test itself.

var teamHostShape = obj{
	"enabled": "bool", "port": "number|null", "name": "string", "teamName": "string", "email": "string", "avatar": "string|null",
	"relay": "object", "relayCode": "string", "running": "bool", "connectedMembers": "array",
	"channels": "number", "members": "number", "lanAddresses": "array",
}

var teamRelayShape = obj{
	"enabled": "bool", "signedIn": "bool", "accountEmail": "string|null", "url": "string|null",
	"state": "string", "lastError": "string|null",
}

var teamClientShape = obj{
	"joined": "bool", "hostUrl": "string|null", "memberId": "string|null", "name": "string|null",
	"email": "string|null", "avatar": "string|null", "teamName": "string|null",
	"state": "string", "lastError": "string|null",
}

var teamChannelShape = obj{"threadId": "string", "name": "string", "kind": "string", "createdAt": "string", "archivedAt": "string|null"}

var teamChannelViewShape = obj{
	"threadId": "string", "name": "string", "kind": "string", "createdAt": "string", "archivedAt": "string|null",
	"generating": "bool", "messageCount": "number", "lastMessageAt": "string|null",
}

var teamMemberShape = obj{
	"id": "string", "name": "string", "avatar": "string|null", "role": "string", "status": "string",
	"invitedAt": "string", "joinedAt": "string|null", "revokedAt": "string|null", "lastSeenAt": "string|null",
}

var teamPolicyShape = obj{
	"mode": "string", "topics": "array", "rate": obj{"perMember": "number|null", "perChannel": "number|null"},
	"updatedAt": "string|null",
}

var teamSubmitShape = obj{"asked": "bool", "steered": "bool", "reason": "string"}

// wantErr asserts status and the {error} body.
func wantErr(t *testing.T, r *ctResp, status int, msg string) {
	t.Helper()
	if r.Status != status {
		t.Fatalf("%s: status %d, want %d; body %s", r.what, r.Status, status, r.Body)
	}
	if msg != "" {
		assertShape(t, r.what, r.Obj(), obj{"error": msg})
	}
}

func ctRequireTeamNone(t *testing.T, c *ctClient) map[string]any {
	t.Helper()
	st := c.get("/api/team/status").Want(200).Obj()
	if st["mode"] != "none" {
		t.Fatalf("team mode is %v at test start; an earlier test left the team on", st["mode"])
	}
	return st
}

type ctTeam struct {
	c    *ctClient
	port int
	name string
	base string // the member listener, http://127.0.0.1:<port>
}

// listener returns a client for the member listener, authorized with token
// when it is not empty.
func (h *ctTeam) listener(t *testing.T, token string) *ctClient {
	lc := &ctClient{t: t, base: h.base, hc: &http.Client{Timeout: 30 * time.Second}, hdr: http.Header{}}
	if token != "" {
		lc.hdr.Set("Authorization", "Bearer "+token)
	}
	return lc
}

// join redeems a fresh invite on the listener and returns the token and
// member; the member is revoked when hosting ends.
func (h *ctTeam) join(t *testing.T, name string) (string, map[string]any) {
	t.Helper()
	inv := h.c.post("/api/team/host/invites", map[string]any{"name": name}).Want(200).Obj()
	r := h.listener(t, "").post("/api/team/join", map[string]any{"code": inv["code"], "name": name}).Want(200).Obj()
	return str(r["token"]), r["member"].(map[string]any)
}

// ctHostTeam starts hosting on a free port with the relay off and stops it
// when the test ends: channels the test created are deleted, members that
// joined are revoked and the policy is back to its default.
func ctHostTeam(t *testing.T, c *ctClient) (*ctTeam, map[string]any) {
	t.Helper()
	ctRequireTeamNone(t, c)
	start := time.Now().UTC().Add(-2 * time.Second).Format(time.RFC3339)
	h := &ctTeam{c: c, port: ctFreePort(t), name: uniq("CT Org")}
	h.base = "http://127.0.0.1:" + itoa(h.port)
	activeBefore := map[string]bool{}
	for _, m := range c.get("/api/team/host/members").Want(200).Obj()["members"].([]any) {
		if dig(m, "status") == "active" {
			activeBefore[str(dig(m, "id"))] = true
		}
	}
	// route: POST /api/team/host/enable
	res := c.post("/api/team/host/enable", map[string]any{"port": h.port, "name": h.name, "email": "", "relay": false}).Want(200).Obj()
	t.Cleanup(func() {
		c.del("/api/team/drafts")
		c.put("/api/team/policy", map[string]any{"mode": "on_mention", "topics": []any{}, "rate": map[string]any{"perMember": nil, "perChannel": nil}})
		if r := c.get("/api/team/channels"); r.Status == 200 {
			for _, ch := range r.Obj()["channels"].([]any) {
				id := str(dig(ch, "threadId"))
				if dig(ch, "kind") == "thread" {
					c.del("/api/team/host/channels/" + esc(id))
				} else if str(dig(ch, "createdAt")) >= start {
					c.del("/api/threads/" + esc(id))
				}
			}
		}
		for _, m := range c.get("/api/team/host/members").Obj()["members"].([]any) {
			id := str(dig(m, "id"))
			if dig(m, "status") == "active" && !activeBefore[id] {
				c.post("/api/team/host/members/"+esc(id)+"/revoke", nil)
			}
		}
		c.post("/api/team/host/disable", nil)
	})
	return h, res
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestCtTeamNoneMode(t *testing.T) {
	c := newClient(t)
	// route: GET /api/team/status
	st := ctRequireTeamNone(t, c)
	assertShape(t, "status", st, obj{"mode": "none", "host": teamHostShape, "client": teamClientShape, "me": "null"})
	assertShape(t, "status.host.relay", dig(st, "host", "relay"), teamRelayShape)
	if dig(st, "host", "running") != false || dig(st, "client", "joined") != false || dig(st, "client", "state") != "idle" {
		t.Fatalf("status outside a team: %v", st)
	}

	// route: PUT /api/team/me
	// Outside a team (and hosting) the profile is the organizer's, stored in
	// settings.team.host; email stays local and only its hash is shown.
	oldName := str(dig(st, "host", "name"))
	oldEmail := str(dig(st, "host", "email"))
	t.Cleanup(func() { c.put("/api/team/me", map[string]any{"name": oldName, "email": oldEmail}) })
	name := uniq("CT Me")
	me := c.put("/api/team/me", map[string]any{"name": "  " + name + "  ", "email": " CT@Example.invalid "}).Want(200).Obj()
	sum := sha256.Sum256([]byte("ct@example.invalid"))
	assertShape(t, "PUT me", me, obj{"id": "organizer", "name": name, "email": "CT@Example.invalid", "avatar": hex.EncodeToString(sum[:])})
	// A blank name is ignored; email "" clears the avatar (unless a relay
	// account supplies one).
	me = c.put("/api/team/me", map[string]any{"name": "   ", "email": ""}).Want(200).Obj()
	if me["name"] != name || me["email"] != "" {
		t.Fatalf("PUT me blank name: %v", me)
	}
	st = c.get("/api/team/status").Want(200).Obj()
	if dig(st, "host", "name") != name {
		t.Fatalf("status host.name %v, want %q", dig(st, "host", "name"), name)
	}

	// Relayed routes need a team.
	notMember := "Not a member of any team"
	// route: GET /api/team/channels
	wantErr(t, c.get("/api/team/channels"), 409, notMember)
	// route: GET /api/team/channels/:id/messages
	wantErr(t, c.get("/api/team/channels/nope/messages"), 409, notMember)
	// route: POST /api/team/channels/:id/submit
	wantErr(t, c.post("/api/team/channels/nope/submit", map[string]any{"text": "hi"}), 409, notMember)
	// route: GET /api/team/files/:name
	wantErr(t, c.get("/api/team/files/x.png"), 409, notMember)
	// route: GET /api/team/search
	wantErr(t, c.get("/api/team/search?q=x"), 409, notMember)
	// route: GET /api/team/policy
	wantErr(t, c.get("/api/team/policy"), 409, notMember)
	// route: GET /api/team/members
	wantErr(t, c.get("/api/team/members"), 409, notMember)

	// Drafts are loopback-only, but a draft must name a channel.
	// route: POST /api/team/drafts
	wantErr(t, c.post("/api/team/drafts", map[string]any{}), 400, "threadId required")
	wantErr(t, c.post("/api/team/drafts", map[string]any{"threadId": "nope", "text": "x"}), 409, notMember)
	// route: DELETE /api/team/drafts
	assertShape(t, "DELETE drafts", c.del("/api/team/drafts").Want(200).Obj(), obj{"draft": "null"})
	// route: GET /api/team/drafts
	assertShape(t, "GET drafts", c.get("/api/team/drafts").Want(200).Obj(), obj{"draft": "null"})

	// Organizer-only routes.
	// route: PUT /api/team/policy
	wantErr(t, c.put("/api/team/policy", map[string]any{"mode": "silent"}), 409, "Only the organizer sets the policy")
	// route: POST /api/team/host/invites
	wantErr(t, c.post("/api/team/host/invites", map[string]any{}), 409, "Enable hosting first")
	// route: PUT /api/team/host/channels/:id/archived
	wantErr(t, c.put("/api/team/host/channels/nope/archived", map[string]any{"archived": true}), 409, "Enable hosting first")
	// route: POST /api/team/host/members/:id/revoke
	wantErr(t, c.post("/api/team/host/members/m_nope/revoke", nil), 404, "No such member")
	// route: DELETE /api/team/host/channels/:id
	// Unsharing something that is not a channel is a no-op.
	assertShape(t, "unshare unknown", c.del("/api/team/host/channels/nope").Want(200).Obj(), obj{"ok": true})
	// route: POST /api/team/host/channels/share
	wantErr(t, c.post("/api/team/host/channels/share", map[string]any{}), 400, "threadId required")
	wantErr(t, c.post("/api/team/host/channels/share", map[string]any{"threadId": "  "}), 400, "threadId required")
	wantErr(t, c.post("/api/team/host/channels/share", map[string]any{"threadId": "ct-no-such-thread"}), 404, "No such thread")
	// route: POST /api/team/host/channels
	wantErr(t, c.post("/api/team/host/channels", map[string]any{}), 400, "name required")
	wantErr(t, c.post("/api/team/host/channels", map[string]any{"name": "   "}), 400, "name required")
	// route: PUT /api/team/host/relay
	wantErr(t, c.put("/api/team/host/relay", map[string]any{}), 400, "enabled must be a boolean")
	wantErr(t, c.put("/api/team/host/relay", map[string]any{"enabled": "yes"}), 400, "enabled must be a boolean")

	// route: GET /api/team/host/invites
	inv := c.get("/api/team/host/invites").Want(200).Obj()
	assertShape(t, "invites", inv, obj{"invites": "array"})
	for _, e := range inv["invites"].([]any) {
		assertShape(t, "invites[]", e, obj{"name": "string|null", "createdAt": "string", "expiresAt": "string", "usedBy": "string|null", "usedAt": "string|null"})
	}
	// route: GET /api/team/host/members
	mem := c.get("/api/team/host/members").Want(200).Obj()
	assertShape(t, "host members", mem, obj{"members": "array"})
	for _, m := range mem["members"].([]any) {
		assertShape(t, "members[]", m, obj{"id": "string", "name": "string", "avatar": "string|null", "role": "string", "status": "string",
			"invitedAt": "string", "joinedAt": "string|null", "revokedAt": "string|null", "lastSeenAt": "string|null", "online": false})
	}

	// route: POST /api/team/leave
	// Leaving when not joined just reports the (idle) client.
	l := c.post("/api/team/leave", nil).Want(200).Obj()
	assertShape(t, "leave", l, teamClientShape)
	if l["joined"] != false || l["state"] != "idle" {
		t.Fatalf("leave outside a team: %v", l)
	}

	// route: POST /api/team/join
	wantErr(t, c.post("/api/team/join", map[string]any{}), 400, "hostUrl and code required")
	wantErr(t, c.post("/api/team/join", map[string]any{"hostUrl": "http://127.0.0.1:1", "code": "  "}), 400, "hostUrl and code required")
	wantErr(t, c.post("/api/team/join", map[string]any{"invite": "not a link"}), 400, "Invite link not recognized")
	// A bare hostUrl without code is parsed as an invite link.
	wantErr(t, c.post("/api/team/join", map[string]any{"hostUrl": "http://127.0.0.1:1"}), 400, "hostUrl and code required")
	wantErr(t, c.post("/api/team/join", map[string]any{"hostUrl": "ftp://127.0.0.1:1", "code": "abc"}), 400, "hostUrl must start with http:// or https://")
	// Nothing listens on port 1: 502 naming the address.
	r := c.post("/api/team/join", map[string]any{"invite": "http://127.0.0.1:1#ctcode"})
	if r.Status != 502 || !strings.HasPrefix(str(r.Obj()["error"]), "Couldn't reach the host — http://127.0.0.1:1:") {
		t.Fatalf("join unreachable host: %d %s", r.Status, r.Body)
	}
	// LAN hints after the code are tried too.
	r = c.post("/api/team/join", map[string]any{"invite": "http://127.0.0.1:1#ctcode,127.0.0.1:2"})
	if r.Status != 502 || !strings.HasPrefix(str(r.Obj()["error"]), "Couldn't reach the host at any address — ") || !strings.Contains(str(r.Obj()["error"]), "http://127.0.0.1:2") {
		t.Fatalf("join unreachable host with LAN hints: %d %s", r.Status, r.Body)
	}
	ctRequireTeamNone(t, c)
}

func TestCtTeamHostLifecycle(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/team")
	mark := ws.mark()
	h, res := ctHostTeam(t, c)

	assertShape(t, "enable", res, teamHostShape)
	assertShape(t, "enable.relay", res["relay"], teamRelayShape)
	if res["enabled"] != true || res["running"] != true || res["port"] != float64(h.port) || res["name"] != h.name {
		t.Fatalf("enable: %v", res)
	}
	if dig(res, "relay", "enabled") != false || dig(res, "relay", "state") != "stopped" || dig(res, "relay", "url") != nil {
		t.Fatalf("enable relay off: %v", res["relay"])
	}
	// The host always has a channel: "general" is created when there is none.
	if n, _ := res["channels"].(float64); n < 1 {
		t.Fatalf("enable: no channels: %v", res)
	}
	// (The socket's own connect-time team_status carries the client status,
	// and a stop left over from an earlier test can still be in flight:
	// wait for the running one.)
	st := ws.waitFor(mark, 10*time.Second, "team_status", func(m map[string]any) bool {
		return m["type"] == "team_status" && dig(m, "data", "running") == true
	})
	assertShape(t, "ws team_status", st, obj{"type": "team_status", "data": obj{"running": true, "port": float64(h.port), "connectedMembers": "array", "channels": "number", "members": "number"}, "timestamp": "string", "team": true})

	s := c.get("/api/team/status").Want(200).Obj()
	assertShape(t, "status hosting", s, obj{"mode": "host", "host": teamHostShape, "client": teamClientShape, "me": obj{"id": "organizer", "name": h.name, "email": "", "avatar": "string|null"}})
	if dig(s, "host", "running") != true || dig(s, "host", "port") != float64(h.port) {
		t.Fatalf("status host: %v", s["host"])
	}
	// Enabling again with the same port is idempotent.
	c.post("/api/team/host/enable", map[string]any{"port": h.port}).Want(200)

	// The listener is up.
	h.listener(t, "").get("/api/team/ping").Want(200)

	// Can't join another team while hosting.
	wantErr(t, c.post("/api/team/join", map[string]any{"invite": "http://127.0.0.1:1#ctcode"}), 409, "This instance is hosting a team; disable hosting to join another")

	// Relay: off → invites only go to the LAN (reason relay_off).
	rel := c.put("/api/team/host/relay", map[string]any{"enabled": false}).Want(200).Obj()
	assertShape(t, "PUT relay", rel, teamHostShape)
	inv := c.post("/api/team/host/invites", map[string]any{"name": "  ct invitee  "}).Want(200).Obj()
	assertShape(t, "invite", inv, obj{"code": "string", "expiresAt": "string", "hostUrls": "array", "link": "string|null",
		"viaRelay": false, "reason": "relay_off", "relayError": "null"})
	code := str(inv["code"])
	for _, u := range inv["hostUrls"].([]any) {
		if !strings.HasSuffix(str(u), ":"+itoa(h.port)) || !strings.HasPrefix(str(u), "http://") {
			t.Fatalf("invite hostUrls: %v", inv["hostUrls"])
		}
	}
	if link, ok := inv["link"].(string); ok && !strings.Contains(link, "#"+code) {
		t.Fatalf("invite link %q lacks #%s", link, code)
	}
	invs := c.get("/api/team/host/invites").Want(200).Obj()["invites"].([]any)
	if len(invs) == 0 || dig(invs[0], "name") != "ct invitee" || dig(invs[0], "usedBy") != nil {
		t.Fatalf("invites list (newest first): %v", invs)
	}

	// Relay on without a relay sign-in: never connects; the invite says to sign in.
	relayStatus := c.get("/api/mobile-relay/status").Want(200).Obj()
	if relayStatus["hasToken"] == false {
		rel = c.put("/api/team/host/relay", map[string]any{"enabled": true}).Want(200).Obj()
		assertShape(t, "relay on", rel["relay"], obj{"enabled": true, "signedIn": false, "accountEmail": "any", "url": "null", "state": "stopped", "lastError": "null"})
		if !regexpMatch(`^[A-Za-z0-9_-]{16,128}$`, str(rel["relayCode"])) {
			t.Fatalf("relayCode not minted when the relay is turned on: %v", rel["relayCode"])
		}
		inv2 := c.post("/api/team/host/invites", nil).Want(200).Obj()
		if inv2["reason"] != "sign_in" || inv2["viaRelay"] != false {
			t.Fatalf("invite with relay on but signed out: %v", inv2)
		}
		c.put("/api/team/host/relay", map[string]any{"enabled": false}).Want(200)
	}

	// route: POST /api/team/host/relay/sign-in
	// Only mints the URL to open; nothing is opened or contacted.
	si := c.post("/api/team/host/relay/sign-in", nil).Want(200).Obj()
	assertShape(t, "relay sign-in", si, obj{"url": "string", "state": "string"})
	if !strings.Contains(str(si["url"]), "/connect-desktop?redirect_port=") || !strings.HasSuffix(str(si["url"]), "state="+str(si["state"])) {
		t.Fatalf("relay sign-in url: %v", si)
	}

	// A member joins through the listener with the code.
	lc := h.listener(t, "")
	mname := uniq("CT Member")
	j := lc.post("/api/team/join", map[string]any{"code": code, "name": mname}).Want(200).Obj()
	member := j["member"].(map[string]any)
	token := str(j["token"])
	if !strings.HasPrefix(token, "alma_tm_") {
		t.Fatalf("join token %q", token)
	}
	invs = c.get("/api/team/host/invites").Want(200).Obj()["invites"].([]any)
	used := false
	for _, e := range invs {
		if dig(e, "usedBy") == member["id"] {
			used = dig(e, "name") == "ct invitee" && dig(e, "usedAt") != nil
		}
	}
	if !used {
		t.Fatalf("invite not marked used by %v: %v", member["id"], invs)
	}

	// Connected over the listener WS → online everywhere.
	mark = ws.mark()
	mws := teamListenerWS(t, h, token)
	hello := mws.waitFor(0, 10*time.Second, "team_hello", isType("team_hello"))
	if dig(hello, "data", "member", "id") != member["id"] || dig(hello, "data", "teamName") != h.name {
		t.Fatalf("team_hello: %v", hello)
	}
	ws.waitFor(mark, 10*time.Second, "team_members_changed", func(m map[string]any) bool {
		if m["type"] != "team_members_changed" {
			return false
		}
		for _, x := range dig(m, "data", "members").([]any) {
			if dig(x, "id") == member["id"] && dig(x, "online") == true {
				return true
			}
		}
		return false
	})
	hm := c.get("/api/team/host/members").Want(200).Obj()["members"].([]any)
	found := false
	for _, m := range hm {
		if dig(m, "id") == member["id"] {
			found = true
			assertShape(t, "host member", m, obj{"id": "string", "name": mname, "avatar": "null", "role": "member", "status": "active",
				"invitedAt": "string", "joinedAt": "string", "revokedAt": "null", "lastSeenAt": "string|null", "online": true})
		}
	}
	if !found {
		t.Fatalf("host/members lacks %v", member["id"])
	}
	mv := c.get("/api/team/members").Want(200).Obj()
	assertShape(t, "members view", mv, obj{"organizer": obj{"id": "organizer", "name": h.name, "avatar": "string|null"}, "members": "array", "teamName": "string"})
	found = false
	for _, m := range mv["members"].([]any) {
		assertShape(t, "members view[]", m, obj{"id": "string", "name": "string", "avatar": "string|null", "status": "string", "online": "bool"})
		if dig(m, "id") == member["id"] {
			found = dig(m, "online") == true && dig(m, "status") == "active"
		}
	}
	if !found {
		t.Fatalf("members view lacks online %v: %v", member["id"], mv)
	}
	s = c.get("/api/team/status").Want(200).Obj()
	if !containsAny(dig(s, "host", "connectedMembers").([]any), member["id"]) {
		t.Fatalf("status connectedMembers: %v", dig(s, "host", "connectedMembers"))
	}

	// People: a team member becomes a person record.
	// route: POST /api/people/from-team
	t.Cleanup(func() { c.del("/api/people/" + esc(mname)); c.del("/api/people/" + esc(h.name)) })
	p := c.post("/api/people/from-team", map[string]any{"memberId": member["id"]}).Want(200).Obj()
	assertShape(t, "from-team", p, obj{"person": personShape, "created": true})
	if dig(p, "person", "name") != mname || dig(p, "person", "frontmatter", "team_member_id") != member["id"] || dig(p, "person", "frontmatter", "team") != h.name {
		t.Fatalf("from-team person: %v", p)
	}
	if dig(p, "person", "content") != `Member of the "`+h.name+`" team.`+"\n" {
		t.Fatalf("from-team content: %q", dig(p, "person", "content"))
	}
	// Again: the record exists, notes are kept.
	c.put("/api/people/"+esc(mname), map[string]any{"content": "My notes.\n", "frontmatter": map[string]any{"role": "x"}}).Want(200)
	p = c.post("/api/people/from-team", map[string]any{"memberId": member["id"]}).Want(200).Obj()
	if p["created"] != false || dig(p, "person", "content") != "My notes.\n" || dig(p, "person", "frontmatter", "role") != "x" || dig(p, "person", "frontmatter", "team_member_id") != member["id"] {
		t.Fatalf("from-team on an existing person: %v", p)
	}
	p = c.post("/api/people/from-team", map[string]any{"memberId": "organizer"}).Want(200).Obj()
	if dig(p, "person", "name") != h.name || p["created"] != true {
		t.Fatalf("from-team organizer: %v", p)
	}
	wantErr(t, c.post("/api/people/from-team", map[string]any{"memberId": "m_nope"}), 404, "No such member")
	// A name override is cleaned into one path segment (B64).
	t.Cleanup(func() { c.del("/api/people/" + esc("ct lead x")) })
	p = c.post("/api/people/from-team", map[string]any{"memberId": member["id"], "name": "  ct: lead /\t x "}).Want(200).Obj()
	if dig(p, "person", "name") != "ct lead x" || p["created"] != true || dig(p, "person", "frontmatter", "team_member_id") != member["id"] {
		t.Fatalf("from-team name override: %v", p)
	}
	wantErr(t, c.post("/api/people/from-team", map[string]any{"memberId": member["id"], "name": "/:"}), 400, "The member has no usable name")

	// route: POST /api/team/host/members/:id/revoke
	mark = ws.mark()
	rv := c.post("/api/team/host/members/"+esc(str(member["id"]))+"/revoke", nil).Want(200).Obj()
	assertShape(t, "revoke", rv, obj{"member": teamMemberShape})
	if dig(rv, "member", "status") != "revoked" || dig(rv, "member", "revokedAt") == nil {
		t.Fatalf("revoke: %v", rv)
	}
	ws.waitFor(mark, 10*time.Second, "team_status after revoke", isType("team_status"))
	// The token is dead and the socket is closed.
	wantErr(t, h.listener(t, token).get("/api/team/me"), 401, "Unauthorized")
	mws.waitClosed(t, 10*time.Second)

	// route: POST /api/team/host/disable
	d := c.post("/api/team/host/disable", nil).Want(200).Obj()
	assertShape(t, "disable", d, obj{"enabled": false, "running": false, "port": "null", "connectedMembers": arr{}, "channels": "number", "members": "number",
		"name": h.name, "teamName": "string", "email": "string", "avatar": "string|null", "relay": false, "relayCode": "string"})
	ctRequireTeamNone(t, c)
	if _, err := (&http.Client{Timeout: 3 * time.Second}).Get(h.base + "/api/team/ping"); err == nil {
		t.Fatalf("listener still answers after disable")
	}
}

func TestCtTeamChannels(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/team")
	h, _ := ctHostTeam(t, c)

	// route: POST /api/team/host/channels
	mark := ws.mark()
	chName := uniq("ct-chan")
	ch := c.post("/api/team/host/channels", map[string]any{"name": "  " + chName + "  "}).Want(200).Obj()
	assertShape(t, "create channel", ch, obj{"channel": teamChannelShape})
	id := str(dig(ch, "channel", "threadId"))
	t.Cleanup(func() { c.del("/api/threads/" + esc(id)) })
	if dig(ch, "channel", "name") != chName || dig(ch, "channel", "kind") != "channel" || dig(ch, "channel", "archivedAt") != nil {
		t.Fatalf("create channel: %v", ch)
	}
	ws.waitFor(mark, 10*time.Second, "team_channels_changed", func(m map[string]any) bool {
		return m["type"] == "team_channels_changed" && channelIn(dig(m, "data", "channels"), id) != nil
	})
	// The channel is a thread flagged teamChannel.
	th := c.get("/api/threads/" + esc(id)).Want(200).Obj()
	if dig(th, "metadata", "teamChannel") != true || dig(th, "title") != chName {
		t.Fatalf("channel thread: %v", th)
	}

	// route: GET /api/team/channels
	chs := c.get("/api/team/channels").Want(200).Obj()
	assertShape(t, "channels", chs, obj{"channels": "array"})
	for _, x := range chs["channels"].([]any) {
		assertShape(t, "channels[]", x, teamChannelViewShape)
	}
	cv := channelIn(chs["channels"], id)
	if cv == nil || cv["generating"] != false || cv["messageCount"] != float64(0) {
		t.Fatalf("channel view: %v", cv)
	}

	// route: GET /api/team/channels/:id/messages
	assertShape(t, "messages", c.get("/api/team/channels/"+esc(id)+"/messages").Want(200).Obj(), obj{"messages": arr{}})
	wantErr(t, c.get("/api/team/channels/ct-nope/messages"), 404, "Not a team channel")

	// route: POST /api/team/channels/:id/submit
	sub := "/api/team/channels/" + esc(id) + "/submit"
	wantErr(t, c.post("/api/team/channels/ct-nope/submit", map[string]any{"text": "x"}), 404, "Not a team channel")
	wantErr(t, c.post(sub, map[string]any{"text": "   "}), 400, "Empty submission")
	wantErr(t, c.post(sub, map[string]any{"text": strings.Repeat("a", 20001)}), 413, "Submission too long")
	wantErr(t, c.post(sub, map[string]any{"text": "x", "quote": "q"}), 400, "A quote needs a reply target")
	wantErr(t, c.post(sub, map[string]any{"text": "x", "quote": strings.Repeat("q", 2001), "replyToSlotId": "s"}), 413, "Quote too long")
	wantErr(t, c.post(sub, map[string]any{"text": "x", "files": "nope"}), 400, "files must be an array")
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("ct"))
	seven := []any{}
	for i := 0; i < 7; i++ {
		seven = append(seven, map[string]any{"url": png, "mediaType": "image/png"})
	}
	wantErr(t, c.post(sub, map[string]any{"text": "x", "files": seven}), 400, "At most 6 images per post")
	wantErr(t, c.post(sub, map[string]any{"text": "x", "files": []any{map[string]any{"url": png}}}), 400, "Bad file part")
	wantErr(t, c.post(sub, map[string]any{"text": "x", "files": []any{map[string]any{"url": "data:text/plain;base64,eA==", "mediaType": "text/plain"}}}), 400, "Only images can be posted to a channel")
	wantErr(t, c.post(sub, map[string]any{"text": "x", "files": []any{map[string]any{"url": "https://example.invalid/a.png", "mediaType": "image/png"}}}), 400, "Image must be a data: URL")
	// Nothing was stored by the rejected posts.
	if n := len(c.get("/api/team/channels/" + esc(id) + "/messages").Want(200).Obj()["messages"].([]any)); n != 0 {
		t.Fatalf("rejected submissions stored %d messages", n)
	}

	// A plain post: stored, not answered (on_mention and no @alma).
	word := uniq("ctword")
	mark = ws.mark()
	r := c.post(sub, map[string]any{"text": "hello " + word, "timeZone": "Asia/Tokyo"}).Want(200).Obj()
	assertShape(t, "submit", r, obj{"asked": false, "steered": false, "reason": "not_addressed"})
	added := ws.waitFor(mark, 10*time.Second, "message_added", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "threadId") == id
	})
	assertShape(t, "ws message_added", added, obj{"type": "message_added", "team": true, "timestamp": "string",
		"data": obj{"id": "string", "threadId": id, "role": "user", "parts": "array", "timestamp": "string", "metadata": "object"}})
	if dig(added, "data", "metadata", "teamAuthor", "memberId") != "organizer" || dig(added, "data", "metadata", "teamAuthor", "name") != h.name ||
		dig(added, "data", "metadata", "source") != "team" || dig(added, "data", "metadata", "sentAtTimeZone") != "Asia/Tokyo" {
		t.Fatalf("message_added metadata: %v", dig(added, "data", "metadata"))
	}
	msgs := c.get("/api/team/channels/" + esc(id) + "/messages").Want(200).Obj()["messages"].([]any)
	if len(msgs) != 1 || dig(msgs[0], "parts", 0, "text") != "hello "+word {
		t.Fatalf("messages after submit: %v", msgs)
	}

	// An image post: the bytes move to the gallery cache and are served as
	// /api/team/files/<name>.
	img := make([]byte, 24)
	copy(img, "\x89PNG\r\n\x1a\n")
	copy(img[8:], uniq("x"))
	r = c.post(sub, map[string]any{"text": "", "files": []any{map[string]any{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(img), "mediaType": "IMAGE/PNG", "filename": "pic.png"}}}).Want(200).Obj()
	if r["reason"] != "not_addressed" {
		t.Fatalf("image submit: %v", r)
	}
	msgs = c.get("/api/team/channels/" + esc(id) + "/messages").Want(200).Obj()["messages"].([]any)
	last := msgs[len(msgs)-1]
	fileURL := str(dig(last, "parts", 0, "url"))
	if dig(last, "parts", 0, "type") != "file" || dig(last, "parts", 0, "mediaType") != "image/png" || !strings.HasPrefix(fileURL, "/api/team/files/") {
		t.Fatalf("image message: %v", last)
	}
	// route: GET /api/team/files/:name
	fr := c.get(fileURL).Want(200)
	if !bytes.Equal(fr.Body, img) || !strings.HasPrefix(fr.Header.Get("Content-Type"), "image/png") || fr.Header.Get("Cache-Control") != "private, max-age=86400" {
		t.Fatalf("team file: %q %v", fr.Body, fr.Header)
	}
	wantErr(t, c.get("/api/team/files/inline-0000000000000000.png"), 404, "Not found")
	wantErr(t, c.get("/api/team/files/.hidden"), 404, "Not found")
	wantErr(t, c.get("/api/team/files/..%2Fsettings.json"), 404, "Not found")

	// route: GET /api/team/search
	assertShape(t, "empty search", c.get("/api/team/search?q=%20").Want(200).Obj(), obj{"results": arr{}})
	assertShape(t, "search no q", c.get("/api/team/search").Want(200).Obj(), obj{"results": arr{}})
	sr := c.get("/api/team/search?q=" + strings.ToUpper(word)).Want(200).Obj()["results"].([]any)
	if len(sr) != 1 || dig(sr[0], "channelName") != chName || dig(sr[0], "channelKind") != "channel" || dig(sr[0], "threadId") != id {
		t.Fatalf("search: %v", sr)
	}

	// Drafts: the local Alma proposes, the person posts.
	// route: POST /api/team/drafts
	wantErr(t, c.post("/api/team/drafts", map[string]any{"threadId": "ct-nope", "text": "x"}), 404, "Not a team channel")
	wantErr(t, c.post("/api/team/drafts", map[string]any{"threadId": id, "text": "  "}), 400, "Empty draft")
	wantErr(t, c.post("/api/team/drafts", map[string]any{"threadId": id, "text": strings.Repeat("d", 20001)}), 413, "Draft too long")
	mark = ws.mark()
	dr := c.post("/api/team/drafts", map[string]any{"threadId": id, "text": " a draft ", "replyToSlotId": ""}).Want(200).Obj()
	draftShape := obj{"threadId": id, "text": "a draft", "replyToSlotId": "null", "createdAt": "string"}
	assertShape(t, "draft", dr, obj{"draft": draftShape})
	ev := ws.waitFor(mark, 10*time.Second, "team_draft", isType("team_draft"))
	assertShape(t, "ws team_draft", ev, obj{"type": "team_draft", "data": draftShape, "timestamp": "string", "team": true})
	// route: GET /api/team/drafts
	assertShape(t, "GET draft", c.get("/api/team/drafts").Want(200).Obj(), obj{"draft": draftShape})
	// route: DELETE /api/team/drafts
	assertShape(t, "DELETE draft", c.del("/api/team/drafts").Want(200).Obj(), obj{"draft": "null"})
	assertShape(t, "GET after delete", c.get("/api/team/drafts").Want(200).Obj(), obj{"draft": "null"})

	// Archive: readable, not postable.
	// route: PUT /api/team/host/channels/:id/archived
	arch := "/api/team/host/channels/" + esc(id) + "/archived"
	wantErr(t, c.put(arch, map[string]any{}), 400, "archived required")
	wantErr(t, c.put("/api/team/host/channels/ct-nope/archived", map[string]any{"archived": true}), 404, "Not a team channel")
	mark = ws.mark()
	a := c.put(arch, map[string]any{"archived": true}).Want(200).Obj()
	assertShape(t, "archive", a, obj{"channel": obj{"threadId": id, "name": chName, "kind": "channel", "createdAt": "string", "archivedAt": "string"}})
	ws.waitFor(mark, 10*time.Second, "team_channels_changed (archived)", func(m map[string]any) bool {
		cv := channelIn(dig(m, "data", "channels"), id)
		return m["type"] == "team_channels_changed" && cv != nil && cv["archivedAt"] != nil
	})
	wantErr(t, c.post(sub, map[string]any{"text": "late"}), 409, "This channel is archived")
	c.get("/api/team/channels/" + esc(id) + "/messages").Want(200)
	a = c.put(arch, map[string]any{"archived": false}).Want(200).Obj()
	if dig(a, "channel", "archivedAt") != nil {
		t.Fatalf("unarchive: %v", a)
	}
	c.post(sub, map[string]any{"text": "open again"}).Want(200)

	// route: DELETE /api/team/host/channels/:id
	wantErr(t, c.del("/api/team/host/channels/"+esc(id)), 400, "Not a shared thread")

	// Deleting the channel's thread removes the channel.
	mark = ws.mark()
	c.del("/api/threads/"+esc(id)).Want(200, 204)
	ws.waitFor(mark, 10*time.Second, "team_channels_changed (deleted)", func(m map[string]any) bool {
		return m["type"] == "team_channels_changed" && channelIn(dig(m, "data", "channels"), id) == nil
	})
	if channelIn(c.get("/api/team/channels").Want(200).Obj()["channels"], id) != nil {
		t.Fatalf("deleted thread still a channel")
	}
	wantErr(t, c.get("/api/team/channels/"+esc(id)+"/messages"), 404, "Not a team channel")
}

func TestCtTeamShareThread(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/team")
	tws := wsDial(t, "/ws/threads")
	ctHostTeam(t, c)
	th := ctThread(t, c, nil)
	id := str(th["id"])

	// route: POST /api/team/host/channels/share
	mark, tmark := ws.mark(), tws.mark()
	sh := c.post("/api/team/host/channels/share", map[string]any{"threadId": " " + id + " "}).Want(200).Obj()
	assertShape(t, "share", sh, obj{"channel": obj{"threadId": id, "name": th["title"], "kind": "thread", "createdAt": "string", "archivedAt": "null"}})
	tws.waitFor(tmark, 10*time.Second, "thread_updated teamShared", func(m map[string]any) bool {
		return m["type"] == "thread_updated" && dig(m, "data", "id") == id && dig(m, "data", "metadata", "teamShared") == true
	})
	ws.waitFor(mark, 10*time.Second, "team_channels_changed (shared)", func(m map[string]any) bool {
		return m["type"] == "team_channels_changed" && channelIn(dig(m, "data", "channels"), id) != nil
	})
	if dig(c.get("/api/threads/"+esc(id)).Want(200).Obj(), "metadata", "teamShared") != true {
		t.Fatalf("shared thread lacks metadata.teamShared")
	}
	// Idempotent: the same registration.
	again := c.post("/api/team/host/channels/share", map[string]any{"threadId": id}).Want(200).Obj()
	if dig(again, "channel", "createdAt") != dig(sh, "channel", "createdAt") {
		t.Fatalf("share again: %v vs %v", again, sh)
	}
	// A shared thread is listed under its (current) title.
	newTitle := uniq("ct renamed")
	c.put("/api/threads/"+esc(id), map[string]any{"title": newTitle}).Want(200)
	eventually(t, 10*time.Second, "shared thread renamed in channels", func() bool {
		cv := channelIn(c.get("/api/team/channels").Want(200).Obj()["channels"], id)
		return cv != nil && cv["name"] == newTitle
	})
	// Members can post to it like any channel.
	c.post("/api/team/channels/"+esc(id)+"/submit", map[string]any{"text": "in a shared thread"}).Want(200)

	// route: DELETE /api/team/host/channels/:id
	mark, tmark = ws.mark(), tws.mark()
	assertShape(t, "unshare", c.del("/api/team/host/channels/"+esc(id)).Want(200).Obj(), obj{"ok": true})
	tws.waitFor(tmark, 10*time.Second, "thread_updated teamShared=false", func(m map[string]any) bool {
		return m["type"] == "thread_updated" && dig(m, "data", "id") == id && dig(m, "data", "metadata", "teamShared") == false
	})
	ws.waitFor(mark, 10*time.Second, "team_channels_changed (unshared)", func(m map[string]any) bool {
		return m["type"] == "team_channels_changed" && channelIn(dig(m, "data", "channels"), id) == nil
	})
	// The thread and the posts stay the organizer's.
	c.get("/api/threads/" + esc(id)).Want(200)
	wantErr(t, c.get("/api/team/channels/"+esc(id)+"/messages"), 404, "Not a team channel")
}

func TestCtTeamPolicy(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/team")
	h, _ := ctHostTeam(t, c)
	c.put("/api/team/policy", map[string]any{"mode": "on_mention", "topics": []any{}, "rate": map[string]any{"perMember": nil, "perChannel": nil}}).Want(200)

	// route: GET /api/team/policy
	p := c.get("/api/team/policy").Want(200).Obj()
	assertShape(t, "policy", p, obj{"policy": teamPolicyShape})
	if dig(p, "policy", "mode") != "on_mention" || len(dig(p, "policy", "topics").([]any)) != 0 || dig(p, "policy", "rate", "perMember") != nil {
		t.Fatalf("default policy: %v", p)
	}

	// route: PUT /api/team/policy
	wantErr(t, c.put("/api/team/policy", map[string]any{"mode": "loud"}), 400, "mode must be one of silent, on_mention, topics")
	wantErr(t, c.put("/api/team/policy", map[string]any{"topics": "a"}), 400, "topics must be an array of strings")
	wantErr(t, c.put("/api/team/policy", map[string]any{"rate": 3}), 400, "rate must be an object")
	wantErr(t, c.put("/api/team/policy", map[string]any{"rate": nil}), 400, "rate must be an object")
	mark := ws.mark()
	topic := uniq("Topic")
	np := c.put("/api/team/policy", map[string]any{"mode": "topics", "topics": []any{" " + topic + " ", strings.ToLower(topic), 7, ""}, "rate": map[string]any{"perMember": 2.7, "perChannel": 0}}).Want(200).Obj()
	want := obj{"mode": "topics", "topics": arr{topic}, "rate": obj{"perMember": float64(2), "perChannel": "null"}, "updatedAt": "string"}
	assertShape(t, "PUT policy", np, obj{"policy": want})
	ev := ws.waitFor(mark, 10*time.Second, "team_policy", isType("team_policy"))
	assertShape(t, "ws team_policy", ev, obj{"type": "team_policy", "data": want, "timestamp": "string", "team": true})
	// A partial patch keeps the rest.
	np = c.put("/api/team/policy", map[string]any{"rate": map[string]any{"perChannel": "5"}}).Want(200).Obj()
	assertShape(t, "partial PUT policy", np, obj{"policy": obj{"mode": "topics", "topics": arr{topic}, "rate": obj{"perMember": float64(2), "perChannel": float64(5)}, "updatedAt": "string"}})
	assertShape(t, "GET policy after PUT", c.get("/api/team/policy").Want(200).Obj(), obj{"policy": obj{"mode": "topics", "topics": arr{topic}, "rate": "object", "updatedAt": "string"}})

	// Members are held to the policy: silent mutes even @alma.
	ch := c.post("/api/team/host/channels", map[string]any{"name": uniq("ct-policy")}).Want(200).Obj()
	id := str(dig(ch, "channel", "threadId"))
	t.Cleanup(func() { c.del("/api/threads/" + esc(id)) })
	token, member := h.join(t, uniq("CT Policy Member"))
	mc := h.listener(t, token)
	sub := "/api/team/channels/" + esc(id) + "/submit"
	c.put("/api/team/policy", map[string]any{"mode": "silent"}).Want(200)
	r := mc.post(sub, map[string]any{"text": "@alma please answer"}).Want(200).Obj()
	assertShape(t, "member submit, silent", r, teamSubmitShape)
	if r["asked"] != false || r["reason"] != "silent" {
		t.Fatalf("silent policy: %v", r)
	}
	r = mc.post(sub, map[string]any{"text": "just chatting"}).Want(200).Obj()
	if r["asked"] != false || r["reason"] != "not_addressed" {
		t.Fatalf("member plain post: %v", r)
	}
	msgs := c.get("/api/team/channels/" + esc(id) + "/messages").Want(200).Obj()["messages"].([]any)
	if len(msgs) != 2 || dig(msgs[0], "metadata", "teamAuthor", "memberId") != member["id"] || dig(msgs[0], "metadata", "teamAuthor", "name") != member["name"] {
		t.Fatalf("member posts: %v", msgs)
	}
	// Back to on_mention: a member's @alma is answered (the answer itself is
	// the chat contract; here only the receipt).
	c.put("/api/team/policy", map[string]any{"mode": "on_mention", "rate": map[string]any{"perMember": nil, "perChannel": nil}}).Want(200)
	llm := ctLLM(t)
	ctProvider(t, c, llm, "custom")
	r = mc.post(sub, map[string]any{"text": "@alma what is up"}).Want(200).Obj()
	if r["asked"] != true || r["reason"] != "mention" || r["steered"] != false {
		t.Fatalf("member @alma: %v", r)
	}
	eventually(t, 30*time.Second, "answer turn finished", func() bool {
		cv := channelIn(c.get("/api/team/channels").Want(200).Obj()["channels"], id)
		ms := c.get("/api/team/channels/" + esc(id) + "/messages").Want(200).Obj()["messages"].([]any)
		return cv != nil && cv["generating"] == false && len(ms) >= 4
	})
}

// ---- member mode against a fake host ---------------------------------

type fakeTeamReq struct {
	Method, Path, Query, Auth string
	Body                      map[string]any
}

type fakeTeamHost struct {
	t        *testing.T
	srv      *httptest.Server
	mu       sync.Mutex
	reqs     []fakeTeamReq
	conns    []*websocket.Conn
	code     string
	token    string
	memberID string
	channel  string
	other    string
	reject   bool
	img      []byte
}

func newFakeTeamHost(t *testing.T) *fakeTeamHost {
	f := &fakeTeamHost{t: t, code: "ctcode" + uniq("x")[2:], token: "alma_tm_" + uniq("fake"), memberID: "m_" + uniq("me")[3:],
		channel: uniq("fake-chan"), other: uniq("CT Other"), img: []byte("\x89PNG fake host image")}
	now := time.Now().UTC().Format(time.RFC3339)
	mux := http.NewServeMux()
	ok := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	fail := func(w http.ResponseWriter, status int, msg string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"error": msg})
	}
	auth := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			reject := f.reject
			f.mu.Unlock()
			if reject || r.Header.Get("Authorization") != "Bearer "+f.token {
				fail(w, 401, "Unauthorized")
				return
			}
			next(w, r)
		}
	}
	memberRow := func(name string, avatar any) map[string]any {
		return map[string]any{"id": f.memberID, "name": name, "avatar": avatar, "role": "member", "status": "active",
			"invitedAt": now, "joinedAt": now, "revokedAt": nil, "lastSeenAt": nil}
	}
	mux.HandleFunc("POST /api/team/join", func(w http.ResponseWriter, r *http.Request) {
		b := f.record(r)
		if b["code"] != f.code {
			fail(w, 403, "Invalid invite code")
			return
		}
		ok(w, map[string]any{"token": f.token, "member": memberRow(str(b["name"]), b["avatar"]), "teamName": "CT Fake Team"})
	})
	mux.HandleFunc("GET /ws/team", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if r.URL.Query().Get("token") != f.token {
			w.WriteHeader(401)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		f.mu.Lock()
		f.conns = append(f.conns, conn)
		f.mu.Unlock()
		hello, _ := json.Marshal(map[string]any{"type": "team_hello", "data": map[string]any{"member": memberRow("x", nil), "teamName": "CT Fake Team"}, "team": true})
		conn.Write(context.Background(), websocket.MessageText, hello)
		// Hold the connection open until the client closes it.
		for {
			if _, _, err := conn.Read(context.Background()); err != nil {
				return
			}
		}
	})
	mux.HandleFunc("GET /api/team/channels", auth(func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		ok(w, map[string]any{"channels": []any{map[string]any{"threadId": f.channel, "name": "fake general", "kind": "channel", "createdAt": now,
			"archivedAt": nil, "generating": false, "messageCount": 1, "lastMessageAt": now}}})
	}))
	mux.HandleFunc("GET /api/team/channels/{id}/messages", auth(func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if r.PathValue("id") != f.channel {
			fail(w, 404, "Not a team channel")
			return
		}
		ok(w, map[string]any{"messages": []any{map[string]any{"id": "fm1", "threadId": f.channel, "role": "user",
			"parts": []any{map[string]any{"type": "text", "text": "from the fake host"}}, "timestamp": now,
			"metadata": map[string]any{"teamAuthor": map[string]any{"memberId": "organizer", "name": "Fake Org"}}}}})
	}))
	mux.HandleFunc("POST /api/team/channels/{id}/submit", auth(func(w http.ResponseWriter, r *http.Request) {
		b := f.record(r)
		if strings.TrimSpace(str(b["text"])) == "" && b["files"] == nil {
			fail(w, 400, "Empty submission")
			return
		}
		ok(w, map[string]any{"asked": false, "steered": false, "reason": "not_addressed"})
	}))
	mux.HandleFunc("GET /api/team/search", auth(func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		ok(w, map[string]any{"results": []any{}})
	}))
	mux.HandleFunc("GET /api/team/policy", auth(func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		ok(w, map[string]any{"policy": map[string]any{"mode": "silent", "topics": []any{"fake"}, "rate": map[string]any{"perMember": nil, "perChannel": 2}, "updatedAt": now}})
	}))
	mux.HandleFunc("GET /api/team/members", auth(func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		ok(w, map[string]any{"organizer": map[string]any{"id": "organizer", "name": "Fake Org", "avatar": nil},
			"members": []any{
				map[string]any{"id": f.memberID, "name": "me", "avatar": nil, "status": "active", "online": true},
				map[string]any{"id": "m_other", "name": f.other, "avatar": nil, "status": "active", "online": false},
			}})
	}))
	mux.HandleFunc("POST /api/team/me", auth(func(w http.ResponseWriter, r *http.Request) {
		b := f.record(r)
		ok(w, map[string]any{"member": memberRow(str(b["name"]), b["avatar"]), "teamName": "CT Fake Team"})
	}))
	mux.HandleFunc("GET /api/team/files/{name}", auth(func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if r.PathValue("name") != "pic.png" {
			fail(w, 404, "Not found")
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(f.img)
	}))
	f.srv = httptest.NewServer(mux)
	t.Cleanup(func() {
		f.mu.Lock()
		for _, c := range f.conns {
			c.CloseNow()
		}
		f.mu.Unlock()
		f.srv.Close()
	})
	return f
}

func (f *fakeTeamHost) record(r *http.Request) map[string]any {
	var b map[string]any
	if r.Body != nil {
		data, _ := io.ReadAll(r.Body)
		json.Unmarshal(data, &b)
	}
	f.mu.Lock()
	f.reqs = append(f.reqs, fakeTeamReq{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Auth: r.Header.Get("Authorization"), Body: b})
	f.mu.Unlock()
	return b
}

// last returns the newest recorded request to method+path.
func (f *fakeTeamHost) last(method, path string) *fakeTeamReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.reqs) - 1; i >= 0; i-- {
		if f.reqs[i].Method == method && f.reqs[i].Path == path {
			r := f.reqs[i]
			return &r
		}
	}
	return nil
}

func (f *fakeTeamHost) push(t *testing.T, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	f.mu.Lock()
	conns := append([]*websocket.Conn(nil), f.conns...)
	f.mu.Unlock()
	if len(conns) == 0 {
		t.Fatalf("fake host: no member socket to push to")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conns[len(conns)-1].Write(ctx, websocket.MessageText, b)
}

func TestCtTeamMember(t *testing.T) {
	c := newClient(t)
	ctRequireTeamNone(t, c)
	f := newFakeTeamHost(t)
	ws := wsDial(t, "/ws/team")

	// The host's own verdict (wrong code) is passed through.
	wantErr(t, c.post("/api/team/join", map[string]any{"hostUrl": f.srv.URL, "code": "wrong"}), 403, "Invalid invite code")
	ctRequireTeamNone(t, c)

	// route: POST /api/team/join
	t.Cleanup(func() { c.post("/api/team/leave", nil) })
	name := uniq("CT Joiner")
	mark := ws.mark()
	st := c.post("/api/team/join", map[string]any{"invite": f.srv.URL + "/#" + f.code, "name": " " + name + " "}).Want(200).Obj()
	assertShape(t, "join", st, teamClientShape)
	if st["joined"] != true || st["hostUrl"] != f.srv.URL || st["memberId"] != f.memberID || st["name"] != name || st["teamName"] != "CT Fake Team" ||
		st["email"] != "" || st["avatar"] != nil {
		t.Fatalf("join status: %v", st)
	}
	if jr := f.last("POST", "/api/team/join"); jr == nil || jr.Body["name"] != name || jr.Body["avatar"] != nil || jr.Body["code"] != f.code {
		t.Fatalf("fake host join request: %+v", jr)
	}
	// The client connects to the host's /ws/team with its token, and the
	// host's events are relayed to the local /ws/team.
	ws.waitFor(mark, 15*time.Second, "relayed team_hello", isType("team_hello"))
	if wr := f.last("GET", "/ws/team"); wr == nil || !strings.Contains(wr.Query, "token=") {
		t.Fatalf("member socket request: %+v", wr)
	}
	eventually(t, 10*time.Second, "client connected", func() bool {
		return dig(c.get("/api/team/status").Want(200).Obj(), "client", "state") == "connected"
	})
	mark = ws.mark()
	f.push(t, map[string]any{"type": "team_policy", "data": map[string]any{"mode": "silent"}, "team": true, "timestamp": "t"})
	ev := ws.waitFor(mark, 10*time.Second, "relayed team_policy", isType("team_policy"))
	if dig(ev, "data", "mode") != "silent" || ev["team"] != true {
		t.Fatalf("relayed event: %v", ev)
	}

	s := c.get("/api/team/status").Want(200).Obj()
	assertShape(t, "status member", s, obj{"mode": "member", "host": teamHostShape, "client": teamClientShape,
		"me": obj{"id": f.memberID, "name": name, "email": "", "avatar": "null"}})

	bearer := "Bearer " + f.token
	// route: GET /api/team/channels
	chs := c.get("/api/team/channels").Want(200).Obj()
	if cv := channelIn(chs["channels"], f.channel); cv == nil || cv["name"] != "fake general" {
		t.Fatalf("relayed channels: %v", chs)
	}
	if r := f.last("GET", "/api/team/channels"); r == nil || r.Auth != bearer {
		t.Fatalf("channels relayed without the token: %+v", r)
	}
	// route: GET /api/team/channels/:id/messages
	ms := c.get("/api/team/channels/" + esc(f.channel) + "/messages").Want(200).Obj()["messages"].([]any)
	if len(ms) != 1 || dig(ms[0], "parts", 0, "text") != "from the fake host" {
		t.Fatalf("relayed messages: %v", ms)
	}
	wantErr(t, c.get("/api/team/channels/ct-nope/messages"), 404, "Not a team channel")

	// route: POST /api/team/channels/:id/submit
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("member image"))
	r := c.post("/api/team/channels/"+esc(f.channel)+"/submit", map[string]any{"text": "hi host", "askTeamAlma": true, "timeZone": "Europe/Paris",
		"files": []any{map[string]any{"url": png, "mediaType": "image/png"}}}).Want(200).Obj()
	assertShape(t, "relayed submit", r, teamSubmitShape)
	sr := f.last("POST", "/api/team/channels/"+f.channel+"/submit")
	if sr == nil || sr.Auth != bearer || sr.Body["text"] != "hi host" || sr.Body["askTeamAlma"] != true || sr.Body["timeZone"] != "Europe/Paris" ||
		dig(sr.Body, "files", 0, "url") != png {
		t.Fatalf("fake host submit: %+v", sr)
	}
	// Without a timeZone the machine's zone is stamped (or omitted).
	c.post("/api/team/channels/"+esc(f.channel)+"/submit", map[string]any{"text": "zone"}).Want(200)
	if sr = f.last("POST", "/api/team/channels/"+f.channel+"/submit"); sr.Body["timeZone"] != nil && str(sr.Body["timeZone"]) == "" {
		t.Fatalf("default timeZone: %+v", sr.Body)
	}
	wantErr(t, c.post("/api/team/channels/"+esc(f.channel)+"/submit", map[string]any{"text": " "}), 400, "Empty submission")

	// route: GET /api/team/search
	c.get("/api/team/search?q=" + esc("a b")).Want(200)
	if q := f.last("GET", "/api/team/search"); q == nil || q.Query != "q=a%20b" {
		t.Fatalf("relayed search query: %+v", q)
	}
	// route: GET /api/team/policy
	assertShape(t, "relayed policy", c.get("/api/team/policy").Want(200).Obj(),
		obj{"policy": obj{"mode": "silent", "topics": arr{"fake"}, "rate": obj{"perMember": "null", "perChannel": float64(2)}, "updatedAt": "string"}})
	// route: PUT /api/team/policy
	wantErr(t, c.put("/api/team/policy", map[string]any{"mode": "silent"}), 409, "Only the organizer sets the policy")
	// route: GET /api/team/members
	mv := c.get("/api/team/members").Want(200).Obj()
	if dig(mv, "organizer", "name") != "Fake Org" || len(mv["members"].([]any)) != 2 {
		t.Fatalf("relayed members: %v", mv)
	}

	// route: GET /api/team/files/:name
	fr := c.get("/api/team/files/pic.png").Want(200)
	if !bytes.Equal(fr.Body, f.img) || fr.Header.Get("Content-Type") != "image/png" || fr.Header.Get("Cache-Control") != "private, max-age=86400" {
		t.Fatalf("proxied team file: %q %v", fr.Body, fr.Header)
	}
	if r := f.last("GET", "/api/team/files/pic.png"); r == nil || r.Auth != bearer {
		t.Fatalf("file fetched without the token: %+v", r)
	}
	wantErr(t, c.get("/api/team/files/missing.png"), 404, "Host returned 404")

	// Drafts check the host's channel list.
	// route: POST /api/team/drafts
	wantErr(t, c.post("/api/team/drafts", map[string]any{"threadId": "ct-nope", "text": "x"}), 404, "Not a team channel")
	d := c.post("/api/team/drafts", map[string]any{"threadId": f.channel, "text": "draft for host", "replyToSlotId": "slot1"}).Want(200).Obj()
	assertShape(t, "member draft", d, obj{"draft": obj{"threadId": f.channel, "text": "draft for host", "replyToSlotId": "slot1", "createdAt": "string"}})
	// route: GET /api/team/drafts
	if dig(c.get("/api/team/drafts").Want(200).Obj(), "draft", "text") != "draft for host" {
		t.Fatalf("GET draft as member")
	}
	// route: DELETE /api/team/drafts
	c.del("/api/team/drafts").Want(200)

	// route: PUT /api/team/me
	// The profile goes to the host (name + Gravatar hash, never the email).
	nn := uniq("CT New Name")
	me := c.put("/api/team/me", map[string]any{"name": nn, "email": "Member@Example.invalid"}).Want(200).Obj()
	sum := sha256.Sum256([]byte("member@example.invalid"))
	hash := hex.EncodeToString(sum[:])
	assertShape(t, "PUT me as member", me, obj{"id": f.memberID, "name": nn, "email": "Member@Example.invalid", "avatar": hash})
	mr := f.last("POST", "/api/team/me")
	if mr == nil || mr.Auth != bearer || mr.Body["name"] != nn || mr.Body["avatar"] != hash || mr.Body["email"] != nil {
		t.Fatalf("fake host profile request: %+v", mr)
	}
	if dig(c.get("/api/team/status").Want(200).Obj(), "me", "name") != nn {
		t.Fatalf("status.me after PUT me")
	}
	c.put("/api/team/me", map[string]any{"email": ""}).Want(200)

	// Organizer routes refuse a member.
	wantErr(t, c.post("/api/team/host/enable", map[string]any{"port": ctFreePort(t)}), 409, "This instance is a member of another team; leave it first")
	wantErr(t, c.post("/api/team/host/invites", nil), 409, "Enable hosting first")
	if c.get("/api/team/status").Obj()["mode"] != "member" {
		t.Fatalf("mode changed by a refused host/enable")
	}

	// A member's view of the team becomes people too.
	t.Cleanup(func() { c.del("/api/people/" + esc(f.other)) })
	p := c.post("/api/people/from-team", map[string]any{"memberId": "m_other"}).Want(200).Obj()
	if p["created"] != true || dig(p, "person", "name") != f.other || dig(p, "person", "frontmatter", "team") != "CT Fake Team" {
		t.Fatalf("from-team as member: %v", p)
	}
	wantErr(t, c.post("/api/people/from-team", map[string]any{"memberId": "m_nope"}), 404, "No such member")

	// The host rejecting the token is passed through and noted.
	f.mu.Lock()
	f.reject = true
	f.mu.Unlock()
	wantErr(t, c.get("/api/team/channels"), 401, "Unauthorized")
	cs := c.get("/api/team/status").Want(200).Obj()["client"]
	if dig(cs, "state") != "error" || dig(cs, "lastError") != "Token rejected by host (revoked?)" {
		t.Fatalf("client after 401: %v", cs)
	}
	f.mu.Lock()
	f.reject = false
	f.mu.Unlock()

	// route: POST /api/team/leave
	mark = ws.mark()
	l := c.post("/api/team/leave", nil).Want(200).Obj()
	assertShape(t, "leave", l, obj{"joined": false, "hostUrl": "null", "memberId": "null", "name": "null", "email": "null", "avatar": "null",
		"teamName": "null", "state": "idle", "lastError": "any"})
	ws.waitFor(mark, 10*time.Second, "team_status after leave", func(m map[string]any) bool {
		return m["type"] == "team_status" && dig(m, "data", "joined") == false
	})
	ctRequireTeamNone(t, c)
	wantErr(t, c.get("/api/team/channels"), 409, "Not a member of any team")
	// A host that is gone: join reports it as unreachable.
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	r2 := c.post("/api/team/join", map[string]any{"hostUrl": deadURL, "code": "abc"})
	if r2.Status != 502 {
		t.Fatalf("join a closed host: %d %s", r2.Status, r2.Body)
	}
	ctRequireTeamNone(t, c)
}

// ---- small helpers ---------------------------------------------------

func channelIn(list any, threadID string) map[string]any {
	l, _ := list.([]any)
	for _, x := range l {
		if m, ok := x.(map[string]any); ok && m["threadId"] == threadID {
			return m
		}
	}
	return nil
}

func containsAny(list []any, v any) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
