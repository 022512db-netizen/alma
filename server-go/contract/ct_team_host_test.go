//go:build contract

package contract

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The team-host group is the member-facing listener a hosting Alma opens on
// settings.team.host.port (0.0.0.0). Members reach it over the LAN or the
// relay; here only 127.0.0.1 is used and the relay stays off.

func regexpMatch(re, s string) bool { return regexp.MustCompile(re).MatchString(s) }

// teamListenerWS dials the listener's /ws/team with a member token.
func teamListenerWS(t *testing.T, h *ctTeam, token string) *ctWS {
	t.Helper()
	w, err := teamDialWS(t, "ws"+strings.TrimPrefix(h.base, "http")+"/ws/team?token="+token)
	if err != nil {
		t.Fatalf("dial listener /ws/team: %v", err)
	}
	return w
}

func teamDialWS(t *testing.T, u string) (*ctWS, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, u, nil)
	if err != nil {
		if resp != nil {
			return nil, &teamDialErr{status: resp.StatusCode, err: err}
		}
		return nil, err
	}
	conn.SetReadLimit(64 << 20)
	w := &ctWS{t: t, conn: conn}
	w.cond = sync.NewCond(&w.mu)
	go func() {
		for {
			_, data, err := conn.Read(context.Background())
			w.mu.Lock()
			if err != nil {
				w.err = err
				w.cond.Broadcast()
				w.mu.Unlock()
				return
			}
			var m map[string]any
			if json.Unmarshal(data, &m) == nil {
				w.msgs = append(w.msgs, m)
				w.raws = append(w.raws, string(data))
			}
			w.cond.Broadcast()
			w.mu.Unlock()
		}
	}()
	t.Cleanup(func() { conn.Close(websocket.StatusNormalClosure, "") })
	return w, nil
}

type teamDialErr struct {
	status int
	err    error
}

func (e *teamDialErr) Error() string { return e.err.Error() }

// waitClosed waits until the server closes the socket.
func (w *ctWS) waitClosed(t *testing.T, timeout time.Duration) {
	t.Helper()
	timer := time.AfterFunc(timeout, func() { w.mu.Lock(); w.cond.Broadcast(); w.mu.Unlock() })
	defer timer.Stop()
	deadline := time.Now().Add(timeout)
	w.mu.Lock()
	defer w.mu.Unlock()
	for w.err == nil {
		if !time.Now().Before(deadline) {
			t.Fatalf("socket still open after %s", timeout)
		}
		w.cond.Wait()
	}
}

func TestCtTeamHostListener(t *testing.T) {
	c := newClient(t)
	h, _ := ctHostTeam(t, c)
	lc := h.listener(t, "")

	// route: GET /
	r := lc.get("/").Want(200)
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "text/html") || r.Header.Get("Cache-Control") != "no-store" ||
		r.Header.Get("Access-Control-Allow-Origin") != "*" || !bytes.Contains(r.Body, []byte("<title>Join "+h.name+" on Alma</title>")) {
		t.Fatalf("GET /: %v %s", r.Header, r.Body)
	}
	// route: GET /invite
	r2 := lc.get("/invite").Want(200)
	if !bytes.Equal(r.Body, r2.Body) || r2.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /invite differs from GET /")
	}
	// The team name is escaped into the page.
	c.put("/api/team/me", map[string]any{"name": h.name + " <b>&"}).Want(200)
	if b := lc.get("/").Want(200).Body; !bytes.Contains(b, []byte("<title>Join "+h.name+" &lt;b&gt;&amp; on Alma</title>")) {
		t.Fatalf("team name not escaped: %s", b)
	}
	c.put("/api/team/me", map[string]any{"name": h.name}).Want(200)

	// route: GET /api/team/ping
	assertShape(t, "ping", lc.get("/api/team/ping").Want(200).Obj(), obj{"ok": true, "team": h.name, "version": float64(1)})
	// CORS preflight and the catch-all.
	if p := lc.do(http.MethodOptions, "/api/team/channels", nil); p.Status != 204 {
		t.Fatalf("OPTIONS: %d", p.Status)
	}
	wantErr(t, lc.get("/api/team/nope"), 404, "Not found")

	// Join on the listener (the member side of POST /api/team/join).
	wantErr(t, lc.post("/api/team/join", map[string]any{}), 400, "code required")
	wantErr(t, lc.post("/api/team/join", map[string]any{"code": "ct-no-such-code"}), 403, "Invalid invite code")
	inv := c.post("/api/team/host/invites", nil).Want(200).Obj()
	name := uniq("CT Listener Member")
	hash := strings.Repeat("ab", 32)
	j := lc.post("/api/team/join", map[string]any{"code": inv["code"], "name": "  " + name + "  ", "avatar": "not-a-hash"}).Want(200).Obj()
	assertShape(t, "join", j, obj{"token": "string", "member": teamMemberShape, "teamName": h.name})
	if dig(j, "member", "name") != name || dig(j, "member", "avatar") != nil || dig(j, "member", "status") != "active" || dig(j, "member", "role") != "member" {
		t.Fatalf("joined member: %v", j["member"])
	}
	wantErr(t, lc.post("/api/team/join", map[string]any{"code": inv["code"], "name": "again"}), 403, "Invite code already used")
	token := str(j["token"])
	mc := h.listener(t, token)
	memberID := str(dig(j, "member", "id"))

	// route: GET /api/team/me
	wantErr(t, lc.get("/api/team/me"), 401, "Unauthorized")
	wantErr(t, h.listener(t, "alma_tm_bogus").get("/api/team/me"), 401, "Unauthorized")
	me := mc.get("/api/team/me").Want(200).Obj()
	assertShape(t, "member me", me, obj{"member": teamMemberShape, "teamName": h.name})
	if dig(me, "member", "id") != memberID {
		t.Fatalf("GET me: %v", me)
	}

	// route: POST /api/team/me
	wantErr(t, lc.post("/api/team/me", map[string]any{"name": "x"}), 401, "Unauthorized")
	ws := wsDial(t, "/ws/team")
	mark := ws.mark()
	nn := uniq("CT Renamed")
	pm := mc.post("/api/team/me", map[string]any{"name": "  " + nn + "  ", "avatar": hash}).Want(200).Obj()
	assertShape(t, "POST me", pm, obj{"member": teamMemberShape, "teamName": h.name})
	if dig(pm, "member", "name") != nn || dig(pm, "member", "avatar") != hash {
		t.Fatalf("POST me: %v", pm)
	}
	ws.waitFor(mark, 10*time.Second, "team_members_changed after a profile change", func(m map[string]any) bool {
		if m["type"] != "team_members_changed" {
			return false
		}
		for _, x := range dig(m, "data", "members").([]any) {
			if dig(x, "id") == memberID && dig(x, "name") == nn {
				return true
			}
		}
		return false
	})
	// A blank name keeps the old one; a bad avatar clears it.
	pm = mc.post("/api/team/me", map[string]any{"name": "  ", "avatar": "nope"}).Want(200).Obj()
	if dig(pm, "member", "name") != nn || dig(pm, "member", "avatar") != nil {
		t.Fatalf("POST me blank name / bad avatar: %v", pm)
	}
	// Avatar omitted: unchanged; long names are cut to 64.
	pm = mc.post("/api/team/me", map[string]any{"name": strings.Repeat("n", 80)}).Want(200).Obj()
	if dig(pm, "member", "name") != strings.Repeat("n", 64) {
		t.Fatalf("POST me long name: %v", dig(pm, "member", "name"))
	}

	// Member reads over the listener.
	mc.get("/api/team/channels").Want(200)
	wantErr(t, lc.get("/api/team/channels"), 401, "Unauthorized")
	assertShape(t, "member policy", mc.get("/api/team/policy").Want(200).Obj(), obj{"policy": teamPolicyShape})
	assertShape(t, "member members", mc.get("/api/team/members").Want(200).Obj(), obj{"organizer": "object", "members": "array", "teamName": "string"})
	assertShape(t, "member search", mc.get("/api/team/search?q=x").Want(200).Obj(), obj{"results": "array"})
	wantErr(t, mc.get("/api/team/channels/ct-nope/messages"), 404, "Not a team channel")
	wantErr(t, mc.get("/api/team/files/nope.png"), 404, "Not found")

	// Members may only post inline images.
	ch := c.post("/api/team/host/channels", map[string]any{"name": uniq("ct-listener")}).Want(200).Obj()
	id := str(dig(ch, "channel", "threadId"))
	t.Cleanup(func() { c.del("/api/threads/" + esc(id)) })
	sub := "/api/team/channels/" + esc(id) + "/submit"
	wantErr(t, mc.post(sub, map[string]any{"text": "x", "files": []any{map[string]any{"url": "file:///etc/hosts", "mediaType": "image/png"}}}), 400, "Images must be sent inline")
	wantErr(t, mc.post(sub, map[string]any{"text": ""}), 400, "Empty submission")
	img := []byte("\x89PNG member " + uniq("img"))
	r3 := mc.post(sub, map[string]any{"text": "pic", "files": []any{map[string]any{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(img), "mediaType": "image/png"}}}).Want(200).Obj()
	if r3["reason"] != "not_addressed" {
		t.Fatalf("member image post: %v", r3)
	}
	msgs := mc.get("/api/team/channels/" + esc(id) + "/messages").Want(200).Obj()["messages"].([]any)
	if len(msgs) != 1 || dig(msgs[0], "metadata", "teamAuthor", "memberId") != memberID {
		t.Fatalf("member messages: %v", msgs)
	}
	var fileURL string
	for _, p := range dig(msgs[0], "parts").([]any) {
		if dig(p, "type") == "file" {
			fileURL = str(dig(p, "url"))
		}
	}
	if !strings.HasPrefix(fileURL, "/api/team/files/") {
		t.Fatalf("member image part url: %v", msgs[0])
	}
	if b := mc.get(fileURL).Want(200).Body; !bytes.Equal(b, img) {
		t.Fatalf("member file bytes differ")
	}
	wantErr(t, lc.get(fileURL), 401, "Unauthorized")

	// The member socket: hello, then the host's events.
	if _, err := teamDialWS(t, "ws"+strings.TrimPrefix(h.base, "http")+"/ws/team?token=bogus"); err == nil {
		t.Fatalf("listener /ws/team accepted a bad token")
	} else if de, ok := err.(*teamDialErr); ok && de.status != 401 {
		t.Fatalf("bad token upgrade status %d, want 401", de.status)
	}
	mws := teamListenerWS(t, h, token)
	hello := mws.waitFor(0, 10*time.Second, "team_hello", isType("team_hello"))
	assertShape(t, "team_hello", hello, obj{"type": "team_hello", "team": true, "data": obj{"member": teamMemberShape, "teamName": h.name}})
	m := mws.mark()
	c.post(sub, map[string]any{"text": "organizer says hi"}).Want(200)
	ev := mws.waitFor(m, 10*time.Second, "message_added on the member socket", func(x map[string]any) bool {
		return x["type"] == "message_added" && dig(x, "data", "threadId") == id
	})
	if dig(ev, "data", "metadata", "teamAuthor", "memberId") != "organizer" {
		t.Fatalf("member socket message: %v", ev)
	}

	// Revoked: requests and the socket stop.
	c.post("/api/team/host/members/"+esc(memberID)+"/revoke", nil).Want(200)
	wantErr(t, mc.get("/api/team/me"), 401, "Unauthorized")
	wantErr(t, mc.post("/api/team/me", map[string]any{"name": "x"}), 401, "Unauthorized")
	mws.waitClosed(t, 10*time.Second)
	// Revoking twice returns the same row.
	again := c.post("/api/team/host/members/"+esc(memberID)+"/revoke", nil).Want(200).Obj()
	if dig(again, "member", "status") != "revoked" {
		t.Fatalf("revoke again: %v", again)
	}
}
