//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestCtRefsGraphG23 pins GET /api/refs/graph and GET /api/refs/related
// byte for byte against Node (recorded in node mode, CT_UPDATE_GOLDEN=1):
// a thread two messages mention, a snippet one of them mentions, manual
// links both ways, a body edge, a link to a gone message; the graph at
// depths 1 to 3 (and 0, which is 1), from a node with no links and from a
// string that is no reference. In lazy go mode the walk wakes no Node.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtRefsGraphG23 sh scripts/contract.sh node
func TestCtRefsGraphG23(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	wakes := func() int {
		b, _ := os.ReadFile(os.Getenv("ALMA_CT_SERVER_LOG"))
		return strings.Count(string(b), "[GoLazy] wake")
	}
	woke := wakes()
	n := newB22Norm()
	u := uniq("g23g")
	n.add(u, "<u>")
	other := ctThread(t, c, nil)
	t2 := str(other["id"])
	n.add(t2, "<t2>")
	n.add(str(other["title"]), "<t2 title>")
	th := ctThread(t, c, nil)
	tid := str(th["id"])
	n.add(tid, "<tid>")
	n.add(str(th["title"]), "<title>")
	lone := ctThread(t, c, nil)
	t3 := str(lone["id"])
	n.add(t3, "<t3>")
	n.add(str(lone["title"]), "<t3 title>")
	sid := u + "-snip"
	turi, suri, tiduri := "alma://thread/"+t2, "alma://snippet/"+sid, "alma://thread/"+tid

	m1, m2 := u+"-m1", u+"-m2"
	t.Cleanup(func() {
		ctExec(t, db, `DELETE FROM reference_links WHERE thread_id = ? OR from_uri LIKE ? OR from_uri = ? OR to_uri = ?`, tid, tiduri+"%", suri, suri)
		ctExec(t, db, `DELETE FROM reference_snippets WHERE id = ?`, sid)
		ctExec(t, db, `DELETE FROM chat_messages WHERE id IN (?, ?)`, m1, m2)
	})
	ctExec(t, db, `INSERT INTO reference_snippets (id, thread_id, message_id, slot_id, text, text_hash, title, created_at) VALUES (?, ?, NULL, NULL, ?, 'h', 'Graph snip', '2001-05-01T00:00:00.000Z')`,
		sid, tid, "a snippet in the graph 中文")
	msg := func(id, parent, created, role, text string) {
		body, _ := json.Marshal(map[string]any{"id": id, "role": role, "parts": []any{map[string]any{"type": "text", "text": text}}})
		var p any
		if parent != "" {
			p = parent
		}
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, depth, message, timestamp, created_at, updated_at) VALUES (?, ?, ?, ?, 0, ?, ?, ?, ?)`,
			id, tid, p, id, string(body), created, created, created)
	}
	msg(m1, "", "2001-05-01T08:30:00.000Z", "user", "see @[Other]("+turi+") and @[Snip]("+suri+")")
	msg(m2, m1, "2001-05-01T08:31:00.000Z", "assistant", "back to @[Other thread]("+turi+") 😀")
	ctExec(t, db, `UPDATE chat_threads SET metadata = json_set(coalesce(metadata, '{}'), '$.activePath', json_array(?, ?), '$._activePathRebuilt', json('true'),
		'$.chronology', json_object('firstUserMessageAt', '2001-05-01T08:30:00.000Z', 'lastUserMessageAt', '2001-05-01T08:30:00.000Z', 'coverage', 'active-path')) WHERE id = ?`, m1, m2, tid)
	c.post("/api/refs/reindex", map[string]any{"threadId": tid}).Want(200)
	link := func(from, to, kind, label, source, at string) {
		var l any
		if label != "" {
			l = label
		}
		ctExec(t, db, `INSERT INTO reference_links (from_uri, to_uri, to_kind, label, thread_id, message_id, slot_id, role, source, created_at) VALUES (?, ?, ?, ?, NULL, NULL, NULL, NULL, ?, ?)`,
			from, to, kind, l, source, at)
	}
	link(suri, turi, "thread", "about", "manual", "2001-05-02T00:00:00.000Z")
	link(tiduri, suri, "snippet", "", "manual", "2001-05-03T00:00:00.000Z")
	link(suri, tiduri, "thread", "", "body", "2001-05-04T00:00:00.000Z")
	link(suri, "not a uri", "file", "odd", "manual", "2001-05-05T00:00:00.000Z")
	ctExec(t, db, `INSERT INTO reference_links (from_uri, to_uri, to_kind, label, thread_id, message_id, slot_id, role, source, created_at) VALUES (?, ?, 'thread', 'gone', ?, 'gone-msg', 'gone-slot', NULL, 'message', '2001-05-01T07:00:00.000Z')`,
		tiduri+"/message/gone-slot", turi, tid)

	var lines []string
	ms := regexp.MustCompile(`"updatedAt":\d{12,}`)
	add := func(name string, r *ctResp) {
		body := n.str(strings.TrimSpace(string(r.Body)))
		lines = append(lines, name+" "+itoa(r.Status)+" "+ms.ReplaceAllString(body, `"updatedAt":<ms>`))
	}
	add("graph", c.get("/api/refs/graph?uri="+esc(turi)))
	add("graph depth 2", c.get("/api/refs/graph?uri="+esc(turi)+"&depth=2"))
	add("graph depth 3", c.get("/api/refs/graph?uri="+esc(turi)+"&depth=3"))
	add("graph depth 0", c.get("/api/refs/graph?uri="+esc(turi)+"&depth=0"))
	add("graph depth 9", c.get("/api/refs/graph?uri="+esc(suri)+"&depth=9"))
	add("graph upper", c.get("/api/refs/graph?uri="+esc("ALMA://thread/"+tid)))
	add("graph lone", c.get("/api/refs/graph?uri="+esc("alma://thread/"+t3)))
	add("graph no ref", c.get("/api/refs/graph?uri=nope"))
	add("graph missing", c.get("/api/refs/graph"))
	add("related snippet", c.get("/api/refs/related?uri="+esc(suri)))
	add("related t2", c.get("/api/refs/related?uri="+esc(turi)))
	add("related tid", c.get("/api/refs/related?uri="+esc("ALMA://thread/"+tid)))
	add("related lone", c.get("/api/refs/related?uri="+esc("alma://thread/"+t3)))
	add("related no ref", c.get("/api/refs/related?uri=nope"))
	add("related missing", c.get("/api/refs/related"))
	if os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" {
		if w := wakes(); w != woke {
			t.Errorf("lazy: %d Node wake(s) during the walk", w-woke)
		}
	}

	out := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "refs-graph-g23.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden:\n%s", out)
		return
	}
	want, _ := os.ReadFile(golden)
	if out != string(want) {
		t.Fatalf("differs from %s; got:\n%s\nwant:\n%s", golden, out, want)
	}
}
