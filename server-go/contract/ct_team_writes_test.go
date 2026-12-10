//go:build contract

package contract

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestCtTeamB38 records the team write routes' validation edges and
// answer shapes in node mode (CT_UPDATE_GOLDEN=1); go, go-proxy and TURNS
// must match byte for byte. Hosting runs on a free loopback port with the
// relay off; nothing leaves the machine.
//
// It sets the team policy, which no API can return to its never-set state
// (`updatedAt: null`), and TestCtTeamHostRelay's golden records that state.
// Go runs tests in file-name order, so this file's name must sort after
// ct_team_host_relay_test.go.
func TestCtTeamB38(t *testing.T) {
	c := newClient(t)
	rec := &b32Rec{}
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	// Fields that change per run (timestamps, ids) are replaced.
	stamp := regexp.MustCompile(`"(updatedAt|joinedAt|invitedAt|lastSeenAt|expiresAt|createdAt|archivedAt)":"[^"]*"`)
	norm := func(res *ctResp) *ctResp {
		res.Body = stamp.ReplaceAll(res.Body, []byte(`"$1":"<T>"`))
		return res
	}
	keys := func(label string, res *ctResp) {
		// Key order is what JSON.stringify wrote: read it from the bytes.
		var order []string
		dec := json.NewDecoder(strings.NewReader(string(res.Body)))
		if _, err := dec.Token(); err == nil {
			for dec.More() {
				k, _ := dec.Token()
				order = append(order, k.(string))
				var skip json.RawMessage
				_ = dec.Decode(&skip)
			}
		}
		rec.line("%s -> %d keys=%s", label, res.Status, strings.Join(order, ","))
	}

	// ---- outside a team -----------------------------------------------------
	ctRequireTeamNone(t, c)
	// route: PUT /api/team/policy
	rec.resp("policy none bad mode", c.put("/api/team/policy", raw(`{"mode":"bogus"}`)), true)
	// route: POST /api/team/drafts
	for _, b := range []string{`{}`, `{"threadId":""}`, `{"threadId":5}`, `{"threadId":"nope","text":"x"}`} {
		rec.resp("drafts "+b, c.post("/api/team/drafts", raw(b)), false)
	}
	rec.resp("drafts no body", c.post("/api/team/drafts", nil), false)
	rec.resp("drafts text/plain", c.post("/api/team/drafts", strings.NewReader(`{"threadId":"t"}`)), false)
	// route: DELETE /api/team/drafts
	rec.resp("drafts delete", c.del("/api/team/drafts"), true)
	// route: POST /api/team/join
	for _, b := range []string{`{}`, `{"invite":"not a link"}`, `{"invite":5,"hostUrl":"x"}`, `{"hostUrl":"http://127.0.0.1:1","code":"  "}`,
		`{"hostUrl":"no link here"}`, `{"code":"c"}`, `{"name":5}`} {
		rec.resp("join "+b, c.post("/api/team/join", raw(b)), false)
	}
	// route: POST /api/team/leave
	// lastError is the member client's last failure, left by whichever team
	// test ran before (or null); the length and etag follow it.
	leave := c.post("/api/team/leave", nil)
	leave.Body = regexp.MustCompile(`"lastError":("[^"]*"|null)`).ReplaceAll(leave.Body, []byte(`"lastError":<E>`))
	leave.Header.Del("Content-Length")
	leave.Header.Del("Etag")
	rec.resp("leave", leave, true)
	// route: POST /api/team/host/invites
	rec.resp("invites none", c.post("/api/team/host/invites", raw(`{"name":"x"}`)), false)
	// route: PUT /api/team/host/relay
	for _, b := range []string{`{}`, `{"enabled":"true"}`, `{"enabled":null}`} {
		rec.resp("relay "+b, c.put("/api/team/host/relay", raw(b)), false)
	}
	// route: PUT /api/team/host/channels/:id/archived
	rec.resp("archived none", c.put("/api/team/host/channels/x/archived", raw(`{"archived":"no"}`)), false)
	// route: POST /api/team/host/members/:id/revoke
	rec.resp("revoke none", c.post("/api/team/host/members/nope/revoke", nil), false)
	// route: DELETE /api/team/host/invites/:id
	rec.resp("invite revoke none", c.del("/api/team/host/invites/nope"), false)
	// route: POST /api/team/host/channels
	for _, b := range []string{`{}`, `{"name":"  "}`, `{"name":5}`} {
		rec.resp("channels "+b, c.post("/api/team/host/channels", raw(b)), false)
	}
	rec.resp("channels text/plain", c.post("/api/team/host/channels", strings.NewReader(`{"name":"n"}`)), false)
	// route: POST /api/team/host/channels/share
	for _, b := range []string{`{}`, `{"threadId":"  "}`, `{"threadId":[]}`} {
		rec.resp("share "+b, c.post("/api/team/host/channels/share", raw(b)), false)
	}
	// route: POST /api/team/channels/:id/submit
	rec.resp("submit none", c.post("/api/team/channels/x/submit", raw(`{"text":"hi"}`)), false)

	// ---- hosting -----------------------------------------------------------
	h, _ := ctHostTeam(t, c)
	rec.repl = append(rec.repl, h.name, "<TEAM>", ":"+itoa(h.port), ":<PORT>")
	// route: POST /api/team/host/enable
	keys("enable again", c.post("/api/team/host/enable", raw(`{"port":`+itoa(h.port)+`,"relay":"no","email":5}`)))
	// route: POST /api/team/host/disable
	// route: PUT /api/team/me
	keys("me hosting", c.put("/api/team/me", raw(`{"name":"  `+h.name+`  ","email":""}`)))
	rec.resp("me hosting", c.put("/api/team/me", raw(`{"name":"   "}`)), false)

	for _, b := range []string{`{"mode":"bogus"}`, `{"mode":null}`, `{"topics":"a"}`, `{"topics":{}}`, `{"rate":null}`, `{"rate":0}`,
		`{"mode":"topics","topics":["a",1,"b"],"rate":{"perMember":2,"perChannel":null}}`, `{"rate":[]}`, `{}`} {
		rec.resp("policy "+b, norm(c.put("/api/team/policy", raw(b))), false)
	}
	rec.resp("policy text/plain", norm(c.put("/api/team/policy", strings.NewReader(`{"mode":"x"}`))), false)

	rec.resp("join hosting", c.post("/api/team/join", raw(`{"invite":"nope"}`)), false)
	for _, b := range []string{`{"enabled":1}`, `{"enabled":false}`} {
		res := c.put("/api/team/host/relay", raw(b))
		if res.Status == 200 {
			keys("relay "+b, res)
		} else {
			rec.resp("relay "+b, res, false)
		}
	}

	inv := c.post("/api/team/host/invites", raw(`{"name":"  Bob  "}`))
	keys("invite", inv)
	var invo map[string]any
	_ = json.Unmarshal(inv.Body, &invo)
	rec.line("invite name=%v viaRelay=%v reason=%v relayError=%v link-has-code=%v", invo["name"], invo["viaRelay"], invo["reason"], invo["relayError"],
		strings.Contains(str(invo["link"]), "#"+str(invo["code"])))
	keys("invite no name", c.post("/api/team/host/invites", nil))

	rec.resp("archived hosting", c.put("/api/team/host/channels/x/archived", raw(`{"archived":"no"}`)), false)
	rec.resp("archived unknown", c.put("/api/team/host/channels/nope/archived", raw(`{"archived":true}`)), false)
	rec.resp("revoke unknown", c.post("/api/team/host/members/nope/revoke", nil), false)
	rec.resp("share unknown", c.post("/api/team/host/channels/share", raw(`{"threadId":"  nope  "}`)), false)
	rec.resp("drafts unknown channel", c.post("/api/team/drafts", raw(`{"threadId":"nope"}`)), false)

	ch := c.post("/api/team/host/channels", raw(`{"name":"  ct b38  ","workspaceId":5}`))
	keys("channel", ch)
	var cho map[string]any
	_ = json.Unmarshal(ch.Body, &cho)
	id := str(dig(cho, "channel", "threadId"))
	rec.repl = append(rec.repl, id, "<CH>")
	rec.line("channel name=%q kind=%v", dig(cho, "channel", "name"), dig(cho, "channel", "kind"))
	rec.resp("archive", norm(c.put("/api/team/host/channels/"+esc(id)+"/archived", raw(`{"archived":true}`))), false)
	rec.resp("unarchive", norm(c.put("/api/team/host/channels/"+esc(id)+"/archived", raw(`{"archived":false}`))), false)
	rec.resp("draft", norm(c.post("/api/team/drafts", raw(`{"threadId":"`+id+`","text":"hello","replyToSlotId":null,"extra":1}`))), false)
	rec.resp("draft clear", c.del("/api/team/drafts"), false)
	// route: DELETE /api/team/host/channels/:id
	rec.resp("unshare unknown", c.del("/api/team/host/channels/nope"), true)

	// ---- the member listener --------------------------------------------------
	lc := h.listener(t, "")
	// The listener's own POST /api/team/join (team-host):
	for _, b := range []string{`{}`, `{"code":""}`, `{"code":5}`, `{"code":"no-such-code"}`} {
		rec.resp("listener join "+b, lc.post("/api/team/join", raw(b)), true)
	}
	rec.resp("listener join no body", lc.post("/api/team/join", nil), false)
	rec.resp("listener join text/plain", lc.post("/api/team/join", strings.NewReader(`{"code":"x"}`)), false)
	invite := c.post("/api/team/host/invites", raw(`{"name":"ct member"}`)).Want(200).Obj()
	res := lc.post("/api/team/join", raw(`{"code":"`+str(invite["code"])+`","name":"  ct member  ","avatar":"not-a-hash"}`))
	keys("listener join", res)
	var jo map[string]any
	_ = json.Unmarshal(res.Body, &jo)
	token := str(jo["token"])
	rec.repl = append(rec.repl, str(dig(jo, "member", "id")), "<MID>")
	rec.line("listener join member=%s teamName=%v", memberLine(jo["member"]), jo["teamName"])

	// route: POST /api/team/me
	rec.resp("listener me unauth", lc.post("/api/team/me", raw(`{"name":"x"}`)), true)
	rec.resp("listener me bad json unauth", lc.post("/api/team/me", raw(`[1]`)), false)
	mc := h.listener(t, token)
	for _, b := range []string{`{"name":"  ct renamed  "}`, `{"name":"   ","avatar":"` + strings.Repeat("a", 64) + `"}`, `{"avatar":null}`, `{}`} {
		res := mc.post("/api/team/me", raw(b))
		var mo map[string]any
		_ = json.Unmarshal(res.Body, &mo)
		rec.line("listener me %s -> %d member=%s teamName=%v", b, res.Status, memberLine(mo["member"]), mo["teamName"])
	}
	rec.resp("listener me no body", norm(mc.post("/api/team/me", nil)), false)

	goldenCompare(t, "team-b38.golden.txt", rec.lines)
}

// memberLine is a member's stable fields.
func memberLine(m any) string {
	o, _ := m.(map[string]any)
	var ks []string
	for k := range o {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return strings.Join(ks, ",") + " name=" + str(o["name"]) + " avatar=" + str(o["avatar"]) + " role=" + str(o["role"]) + " status=" + str(o["status"])
}
