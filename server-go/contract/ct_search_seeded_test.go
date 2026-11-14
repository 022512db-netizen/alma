//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// TestSearchSeededFTS pins GET /api/search/threads to exact values: rows
// seeded into Node's messages_fts (ranked by bm25, so the shorter content
// comes first), a stale FTS row whose message is gone (counted, but no
// hit), the ±3 context window, hits ids (`thread--id` suffix vs the
// message's own id), snippets with ellipses, and the matchCount/updatedAt
// ordering with limit.
func TestSearchSeededFTS(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	tok := mcToken("ctsh")
	a, b, cc := mcToken("ctsa"), mcToken("ctsb"), mcToken("ctsc")

	var msgs []any
	parent := ""
	for i := 0; i < 9; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		text := fmt.Sprintf("filler %d", i)
		switch i {
		case 4:
			text = strings.Repeat("lorem ", 15) + "Saw " + strings.ToUpper(tok) + " here" + strings.Repeat(" ipsum", 30)
		case 5:
			text = "short  \n " + tok
		}
		uiID := fmt.Sprintf("ui%d", i)
		if i == 5 {
			uiID = ""
		}
		m := mcMsg(uiID, parent, role, mcText(text))
		m["_dbId"] = fmt.Sprintf("%s--row%d", a, i)
		m["_createdAt"] = fmt.Sprintf("2020-01-01T00:00:0%d.000Z", i)
		if i == 4 {
			m["parts"] = []any{map[string]any{"type": "reasoning", "text": "hmm"}, mcText(text)}
		}
		msgs = append(msgs, m)
		parent = str(m["_dbId"])
	}
	mcImportThread(t, c, map[string]any{"id": a, "title": "Seeded A", "createdAt": "2020-01-01T00:00:00.000Z", "updatedAt": "2020-01-02T00:00:00.000Z", "messages": msgs})
	mcImportThread(t, c, map[string]any{"id": b, "title": "Title " + tok, "createdAt": "2020-01-01T00:00:00.000Z", "updatedAt": "2020-01-03T00:00:00.000Z",
		"messages": mcConversation(b+"m", "one", "two")})
	mcImportThread(t, c, map[string]any{"id": cc, "title": "Seeded C", "createdAt": "2020-01-01T00:00:00.000Z", "updatedAt": "2020-01-04T00:00:00.000Z",
		"messages": mcConversation(cc+"m", "only")})

	seed := func(mid, tid, content string) {
		ctExec(t, db, `INSERT INTO messages_fts(message_id, thread_id, content) VALUES (?, ?, ?)`, mid, tid, content)
	}
	seed(a+"--row4", a, tok)
	seed(a+"--row5", a, tok+" and a few more words")
	seed(a+"--gone", a, tok+" and quite a lot more words than the others here")
	seed(cc+"m00", cc, tok)
	t.Cleanup(func() { ctExec(t, db, `DELETE FROM messages_fts WHERE thread_id IN (?, ?)`, a, cc) })

	list := c.get("/api/search/threads?q=%20" + tok + "%20&hits=2").Want(200).Arr()
	var ids []string
	for _, r := range list {
		ids = append(ids, str(dig(r, "id")))
	}
	if got, want := strings.Join(ids, ","), strings.Join([]string{a, cc, b}, ","); got != want {
		t.Fatalf("order %s, want %s", got, want)
	}
	ra := list[0].(map[string]any)
	if ra["matchCount"] != float64(3) || ra["title"] != "Seeded A" || ra["updatedAt"] != "2020-01-02T00:00:00.000Z" ||
		ra["workspaceId"] != nil || ra["workspaceName"] != nil || ra["isGenerating"] != false {
		t.Fatalf("thread A %v", ra)
	}
	var mids []string
	for _, m := range ra["messages"].([]any) {
		mids = append(mids, strings.TrimPrefix(str(dig(m, "id")), a+"--"))
	}
	if got := strings.Join(mids, ","); got != "row1,row2,row3,row4,row5,row6,row7,row8" {
		t.Fatalf("context window %s", got)
	}
	flat := strings.Repeat("lorem ", 15) + "Saw " + strings.ToUpper(tok) + " here" + strings.Repeat(" ipsum", 30)
	wantHits := []any{
		map[string]any{"messageId": "ui4", "role": "user", "snippet": "…" + flat[34:94+140] + "…"},
		map[string]any{"messageId": "row5", "role": "assistant", "snippet": "short " + tok},
	}
	gotHits, _ := json.Marshal(ra["hits"])
	wantJSON, _ := json.Marshal(wantHits)
	if string(gotHits) != string(wantJSON) {
		t.Fatalf("hits\n got %s\nwant %s", gotHits, wantJSON)
	}
	rc := list[1].(map[string]any)
	if rc["matchCount"] != float64(1) || len(rc["messages"].([]any)) != 1 {
		t.Fatalf("thread C %v", rc)
	}
	if h, _ := json.Marshal(rc["hits"]); string(h) != `[{"messageId":"`+cc+`m00","role":"user","snippet":"only"}]` {
		t.Fatalf("thread C hits %s", h)
	}
	rb := list[2].(map[string]any)
	if rb["matchCount"] != float64(1) || len(rb["messages"].([]any)) != 2 {
		t.Fatalf("thread B %v", rb)
	}
	if h, _ := json.Marshal(rb["hits"]); string(h) != `[]` {
		t.Fatalf("title-only hits %s", h)
	}

	// limit keeps the sorted head; a non-numeric limit is 20.
	two := c.get("/api/search/threads?q=" + tok + "&limit=2").Want(200).Arr()
	if len(two) != 2 || dig(two[0], "id") != a || dig(two[1], "id") != cc || dig(two[0], "hits") != nil {
		t.Fatalf("limit=2 %v", two)
	}
	if n := len(c.get("/api/search/threads?q=" + tok + "&limit=x&hits=x").Want(200).Arr()); n != 3 {
		t.Fatalf("limit=x returned %d", n)
	}
	// A multi-word query: every word must match (FTS AND); the title LIKE
	// takes the whole query.
	if r := c.get("/api/search/threads?q=" + tok + "%20words&metadataOnly=1").Want(200).Arr(); len(r) != 1 || dig(r[0], "id") != a ||
		dig(r[0], "matchCount") != float64(2) || len(r[0].(map[string]any)["messages"].([]any)) != 0 {
		t.Fatalf("two-word search %v", r)
	}
}
