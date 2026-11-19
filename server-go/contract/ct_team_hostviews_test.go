//go:build contract

package contract

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// TestCtTeamHostViews records the member listener's channel reads, which
// Go answers itself in go mode (ALMA_NODE_TEAM_HOST_CHANNELS,
// ALMA_NODE_TEAM_HOST_MESSAGES and ALMA_NODE_TEAM_HOST_SEARCH unset): GET
// channels (generating from Node's busy op), a channel's messages (the
// organizer named, stored images rewritten to /api/team/files/) and
// search. Recorded in node mode (CT_UPDATE_GOLDEN=1); go, go-proxy and the
// kill switches must match byte for byte. Hosting runs on a free loopback
// port with the relay off; nothing leaves the machine.
func TestCtTeamHostViews(t *testing.T) {
	c := newClient(t)
	rec := &b32Rec{}
	h, _ := ctHostTeam(t, c)
	rec.repl = append(rec.repl, h.name, "<TEAM>", ":"+itoa(h.port), ":<PORT>")
	c.put("/api/team/me", map[string]any{"email": "ct.views@example.com"}).Want(200)
	t.Cleanup(func() { c.put("/api/team/me", map[string]any{"email": ""}) })
	token, member := h.join(t, "CT Viewer")
	rec.repl = append(rec.repl, str(member["id"]), "<MEMBER>")
	mc := h.listener(t, token)
	lc := h.listener(t, "")

	word := uniq("ctviewword")
	rec.repl = append(rec.repl, word, "<WORD>", strings.ToUpper(word), "<UPPERWORD>")
	ch := c.post("/api/team/host/channels", map[string]any{"name": uniq("ct-views")}).Want(200).Obj()
	chID := str(dig(ch, "channel", "threadId"))
	rec.repl = append(rec.repl, chID, "<CH>", str(dig(ch, "channel", "name")), "<CHNAME>")
	t.Cleanup(func() { c.del("/api/threads/" + esc(chID)) })
	th := ctThread(t, c, nil)
	shID := str(th["id"])
	rec.repl = append(rec.repl, shID, "<SH>", str(th["title"]), "<SHTITLE>")
	t.Cleanup(func() { c.del("/api/threads/" + esc(shID)) })
	c.post("/api/team/host/channels/share", map[string]any{"threadId": shID}).Want(200)

	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("\x89PNG ct views "+word))
	sub := func(cl *ctClient, id string, body map[string]any) {
		t.Helper()
		res := cl.post("/api/team/channels/"+esc(id)+"/submit", body)
		rec.resp("submit", res, false)
	}
	sub(c, chID, map[string]any{"text": "organizer " + word + " first"})
	sub(mc, chID, map[string]any{"text": "member " + strings.ToUpper(word), "files": []any{map[string]any{"url": png, "mediaType": "image/png", "filename": "a b.png"}}})
	sub(c, shID, map[string]any{"text": "shared " + word, "files": []any{map[string]any{"url": png, "mediaType": "image/png"}}})
	sub(mc, shID, map[string]any{"text": "no match here"})

	// Node's first read refreshes what getThreadWithMessages keeps up to
	// date (chronology); the reads after it write nothing.
	for _, id := range []string{chID, shID} {
		c.get("/api/team/channels/" + esc(id) + "/messages").Want(200)
	}

	stamp := regexp.MustCompile(`"(createdAt|lastMessageAt|timestamp|submittedAt|updatedAt)":"[^"]*"`)
	fileName := regexp.MustCompile(`/api/team/files/[^"]+`)
	msgIDs := map[string]string{}
	idRe := regexp.MustCompile(`"id":"([^"]+)"`)
	slotRe := regexp.MustCompile(`"slotId":"[^"]*"`)
	slots := map[string]string{}
	// The organizer's sentAtTimeZone is the machine's; a member's is unknown.
	tzRe := regexp.MustCompile(`"sentAtTimeZone":"[A-Z][^"]*"`)
	norm := func(b []byte) string {
		s := stamp.ReplaceAllString(string(b), `"$1":"<T>"`)
		s = fileName.ReplaceAllString(s, "/api/team/files/<FILE>")
		s = tzRe.ReplaceAllString(s, `"sentAtTimeZone":"<TZ>"`)
		s = slotRe.ReplaceAllStringFunc(s, func(m string) string {
			if _, ok := slots[m]; !ok {
				slots[m] = `"slotId":"<SLOT` + itoa(len(slots)+1) + `>"`
			}
			return slots[m]
		})
		s = idRe.ReplaceAllStringFunc(s, func(m string) string {
			id := idRe.FindStringSubmatch(m)[1]
			if strings.HasPrefix(id, "m_") || id == "organizer" {
				return m
			}
			if _, ok := msgIDs[id]; !ok {
				msgIDs[id] = "<MSG" + itoa(len(msgIDs)+1) + ">"
			}
			return `"id":"` + msgIDs[id] + `"`
		})
		return s
	}
	show := func(label string, res *ctResp) {
		res.Header.Del("Etag")
		res.Header.Del("Content-Length")
		rec.line("%s -> %d %s", label, res.Status, norm(res.Body))
		rec.headers("  ", res.Header)
	}

	// ---- channels -----------------------------------------------------------
	// route: GET /api/team/channels
	res := mc.get("/api/team/channels")
	var cv struct{ Channels []json.RawMessage }
	_ = json.Unmarshal(res.Body, &cv)
	rec.line("channels -> %d", res.Status)
	for _, x := range cv.Channels {
		var o struct{ ThreadID string }
		_ = json.Unmarshal(x, &o)
		if o.ThreadID == chID || o.ThreadID == shID {
			rec.line("  %s", norm(x))
		}
	}
	rec.resp("channels unauth", lc.get("/api/team/channels"), true)

	// ---- messages -----------------------------------------------------------
	// route: GET /api/team/channels/:id/messages
	show("messages channel", mc.get("/api/team/channels/"+esc(chID)+"/messages"))
	show("messages shared", mc.get("/api/team/channels/"+esc(shID)+"/messages"))
	show("messages escaped id", mc.get("/api/team/channels/"+strings.ReplaceAll(esc(chID), "-", "%2D")+"/messages"))
	show("messages not a channel", mc.get("/api/team/channels/ct-no-such/messages"))
	rec.line("messages bad escape -> %d", mc.get("/api/team/channels/%E0/messages").Status)
	rec.resp("messages unauth", lc.get("/api/team/channels/"+esc(chID)+"/messages"), false)

	// ---- search -------------------------------------------------------------
	// route: GET /api/team/search
	for _, q := range []string{"q=" + word, "q=+" + strings.ToUpper(word) + "+", "q=%20" + word + "%20first", "q=organizer+" + word, "x=1&q=" + word + "&y",
		"q=" + word + "&q=" + word, "q=", "", "q=%E0" + word, "Q=" + word} {
		show("search "+q, mc.get("/api/team/search?"+q))
	}
	rec.resp("search unauth", lc.get("/api/team/search?q="+word), false)

	goldenCompare(t, "team-hostviews.golden.txt", rec.lines)
}
