//go:build contract

package contract

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestCtTeamHostSubmit records the member listener's POST
// /api/team/channels/:id/submit. In go mode (ALMA_NODE_TEAM_HOST_SUBMIT
// unset) Go reads the body, authenticates and answers every refusal; Node
// keeps the verdict, the row, its broadcast and Team Alma's turn (the
// team-host-rt op submit). No submission addresses Team Alma, so no turn
// starts and nothing leaves the machine.
func TestCtTeamHostSubmit(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	rec := &b32Rec{}
	h, _ := ctHostTeam(t, c)
	rec.repl = append(rec.repl, h.name, "<TEAM>", ":"+itoa(h.port), ":<PORT>")
	token, member := h.join(t, "CT Submitter")
	mid := str(member["id"])
	rec.repl = append(rec.repl, mid, "<MEMBER>")
	mc := h.listener(t, token)
	lc := h.listener(t, "")

	ch := c.post("/api/team/host/channels", map[string]any{"name": uniq("ct-submit")}).Want(200).Obj()
	chID := str(dig(ch, "channel", "threadId"))
	rec.repl = append(rec.repl, chID, "<CH>")
	t.Cleanup(func() { c.del("/api/threads/" + esc(chID)) })
	old := c.post("/api/team/host/channels", map[string]any{"name": uniq("ct-submit-old")}).Want(200).Obj()
	oldID := str(dig(old, "channel", "threadId"))
	rec.repl = append(rec.repl, oldID, "<OLD>")
	t.Cleanup(func() { c.del("/api/threads/" + esc(oldID)) })
	c.put("/api/team/host/channels/"+esc(oldID)+"/archived", map[string]any{"archived": true}).Want(200)

	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("\x89PNG ct submit"))
	big := "data:image/png;base64," + strings.Repeat("A", 8*1024*1024*4/3+4)
	sub := "/api/team/channels/" + esc(chID) + "/submit"
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	for _, k := range []struct {
		label string
		path  string
		body  any
	}{
		// route: POST /api/team/channels/:id/submit
		{"gallery url", sub, map[string]any{"text": "x", "files": []any{map[string]any{"url": "http://localhost:1/api/gallery/cache/a.png", "mediaType": "image/png"}}}},
		{"no channel", "/api/team/channels/ct-no-such/submit", map[string]any{"text": "x"}},
		{"archived", "/api/team/channels/" + esc(oldID) + "/submit", map[string]any{"text": "x"}},
		{"files object", sub, map[string]any{"text": "x", "files": map[string]any{}}},
		{"seven files", sub, map[string]any{"files": []any{1, 2, 3, 4, 5, 6, 7}}},
		{"null file", sub, map[string]any{"files": []any{nil}}},
		{"string file", sub, map[string]any{"files": []any{"data:"}}},
		{"no media type", sub, map[string]any{"files": []any{map[string]any{"url": png}}}},
		{"text media type", sub, map[string]any{"files": []any{map[string]any{"url": png, "mediaType": "text/plain"}}}},
		{"not base64", sub, map[string]any{"files": []any{map[string]any{"url": "data:image/png,abc", "mediaType": "IMAGE/PNG"}}}},
		{"too large", sub, map[string]any{"files": []any{map[string]any{"url": big, "mediaType": "image/png"}}}},
		{"blank", sub, map[string]any{"text": "  　 "}},
		{"null text", sub, raw(`{"text":null,"files":null}`)},
		{"no body", sub, nil},
		{"too long", sub, map[string]any{"text": strings.Repeat("😀", 10_001)}},
		{"quote without target", sub, map[string]any{"text": "x", "quote": " q ", "replyToSlotId": ""}},
		{"quote too long", sub, map[string]any{"text": "x", "quote": strings.Repeat("q", 2001), "replyToSlotId": "s"}},
		{"bad file before empty", sub, map[string]any{"text": "", "files": []any{map[string]any{"url": "data:x", "mediaType": "image/png"}}}},
		{"number text", sub, raw(`{"text":5}`)},
	} {
		rec.resp(k.label, mc.post(k.path, k.body), false)
	}
	rec.resp("unauth", lc.post(sub, map[string]any{"text": "x"}), false)
	rec.resp("archived unauth", lc.post("/api/team/channels/"+esc(oldID)+"/submit", map[string]any{"text": "x"}), false)
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM chat_messages WHERE thread_id IN (?, ?)`, chID, oldID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	rec.line("rows after refusals: %d", n)

	// Accepted: the row, its audit, the frame members get, the answer.
	ws := teamListenerWS(t, h, token)
	mark := ws.mark()
	rec.resp("accepted", mc.post(sub, map[string]any{"text": "  hello team  ", "quote": "", "replyToSlotId": nil, "askTeamAlma": false, "timeZone": "Europe/Berlin",
		"files": []any{map[string]any{"url": png, "mediaType": "IMAGE/png", "filename": strings.Repeat("f", 130)}}}), false)
	rec.resp("accepted %2D id", mc.post("/api/team/channels/"+strings.ReplaceAll(esc(chID), "-", "%2D")+"/submit", map[string]any{"text": "second", "quote": "the passage", "replyToSlotId": "slot-x"}), false)
	stamp := regexp.MustCompile(`"(timestamp|submittedAt)":"[^"]*"`)
	file := regexp.MustCompile(`/api/team/files/[^"]+`)
	norm := func(v any) string {
		b, _ := json.Marshal(v)
		s := stamp.ReplaceAllString(string(b), `"$1":"<T>"`)
		s = file.ReplaceAllString(s, "/api/team/files/<FILE>")
		return regexp.MustCompile(`"(id|slotId)":"[^"]*"`).ReplaceAllString(s, `"$1":"<ID>"`)
	}
	for _, want := range []string{"hello team", "second"} {
		f := ws.waitFor(mark, 10*time.Second, "message_added "+want, func(m map[string]any) bool {
			return m["type"] == "message_added" && strings.Contains(norm(m["data"]), want)
		})
		rec.line("frame %s %s", f["type"], norm(f["data"]))
	}
	rows, err := db.Query(`SELECT action, detail FROM team_audit WHERE actor = ? AND action LIKE 'channel.%' ORDER BY id`, mid)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var action, detail string
		_ = rows.Scan(&action, &detail)
		rec.line("audit %s %s", action, detail)
	}
	rows.Close()
	var last string
	if err := db.QueryRow(`SELECT last_seen_at FROM team_members WHERE id = ?`, mid).Scan(&last); err != nil || last == "" {
		t.Fatalf("last_seen_at: %q %v", last, err)
	}
	goldenCompare(t, "team-hostsubmit.golden.txt", rec.lines)
}
