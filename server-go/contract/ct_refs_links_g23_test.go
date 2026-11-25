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

// TestCtRefsLinksG23 pins POST /api/refs/link, GET /api/refs/backlinks and
// GET /api/refs/context byte for byte against Node's answers (recorded in
// node mode, CT_UPDATE_GOLDEN=1), on seeded messages: excerpts around a
// mention (clipped both sides, CJK, emoji), a dead slot, a self link, a
// thread whose block resolves thread and snippet cards. In lazy go mode the
// walk wakes no Node (G23).
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtRefsLinksG23 sh scripts/contract.sh node
func TestCtRefsLinksG23(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	wakes := func() int {
		b, _ := os.ReadFile(os.Getenv("ALMA_CT_SERVER_LOG"))
		return strings.Count(string(b), "[GoLazy] wake")
	}
	woke := wakes()
	n := newB22Norm()
	u := uniq("g23l")
	n.add(u, "<u>")
	w := ctWorkspace(t, c, ctTempDir(t))
	wid := str(w["id"])
	n.add(wid, "<wid>")
	n.add(str(w["name"]), "<wname>")
	n.add(str(w["path"]), "<wpath>")
	other := ctThread(t, c, nil)
	t2 := str(other["id"])
	n.add(t2, "<t2>")
	n.add(str(other["title"]), "<t2 title>")
	// Opened once, as a thread is before anyone links it: the read migrates
	// its empty activePath, which a refs read would otherwise leave to Node.
	c.get("/api/threads/" + t2).Want(200)
	th := ctThread(t, c, map[string]any{"workspaceId": wid})
	tid := str(th["id"])
	n.add(tid, "<tid>")
	n.add(str(th["title"]), "<title>")
	sid := u + "-snip"
	turi, suri, puri := "alma://thread/"+t2, "alma://snippet/"+sid, "alma://project/"+wid

	m1, m2 := u+"-m1", u+"-m2"
	t.Cleanup(func() {
		ctExec(t, db, `DELETE FROM reference_links WHERE thread_id = ? OR from_uri LIKE ?`, tid, "alma://thread/"+tid+"%")
		ctExec(t, db, `DELETE FROM reference_snippets WHERE id = ?`, sid)
		ctExec(t, db, `DELETE FROM chat_messages WHERE id IN (?, ?)`, m1, m2)
	})
	ctExec(t, db, `INSERT INTO reference_snippets (id, thread_id, message_id, slot_id, text, text_hash, title, created_at) VALUES (?, ?, NULL, NULL, ?, 'h', 'Snip title', '2001-05-01T00:00:00.000Z')`,
		sid, tid, "a  snippet\nbody with 😀 and 中文")
	msg := func(id, parent, created, role, text string) {
		body, _ := json.Marshal(map[string]any{"id": id, "role": role, "parts": []any{map[string]any{"type": "text", "text": text}}})
		var p any
		if parent != "" {
			p = parent
		}
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, depth, message, timestamp, created_at, updated_at) VALUES (?, ?, ?, ?, 0, ?, ?, ?, ?)`,
			id, tid, p, id, string(body), created, created, created)
	}
	long := strings.Repeat("前文 words ", 20)
	msg(m1, "", "2001-05-01T08:30:00.000Z", "user", "see @[Other]("+turi+") and @[Snip]("+suri+")\n\n  for  ct-backlink ")
	msg(m2, m1, "2001-05-01T08:31:00.000Z", "assistant", long+"😀 @[Other thread]("+turi+") "+long+" tail")
	ctExec(t, db, `UPDATE chat_threads SET metadata = json_set(coalesce(metadata, '{}'), '$.activePath', json_array(?, ?), '$._activePathRebuilt', json('true'),
		'$.chronology', json_object('firstUserMessageAt', '2001-05-01T08:30:00.000Z', 'lastUserMessageAt', '2001-05-01T08:30:00.000Z', 'coverage', 'active-path')) WHERE id = ?`, m1, m2, tid)
	c.post("/api/refs/reindex", map[string]any{"threadId": tid}).Want(200)
	// A row whose message is gone.
	ctExec(t, db, `INSERT INTO reference_links (from_uri, to_uri, to_kind, label, thread_id, message_id, slot_id, role, source, created_at) VALUES (?, ?, 'thread', 'gone', ?, 'gone-msg', 'gone-slot', NULL, 'message', '2001-05-01T07:00:00.000Z')`,
		"alma://thread/"+tid+"/message/gone-slot", turi, tid)

	var lines []string
	ms := regexp.MustCompile(`"updatedAt":\d{12,}`)
	add := func(name string, r *ctResp) {
		body := n.str(strings.TrimSpace(string(r.Body)))
		lines = append(lines, name+" "+itoa(r.Status)+" "+ms.ReplaceAllString(body, `"updatedAt":<ms>`))
	}
	add("link", c.post("/api/refs/link", map[string]any{"fromUri": "ALMA://thread/" + tid, "toUri": puri, "label": "L"}))
	add("link self", c.post("/api/refs/link", map[string]any{"fromUri": puri, "toUri": puri}))
	add("link no label", c.post("/api/refs/link", map[string]any{"fromUri": suri, "toUri": turi}))
	add("link bad", c.post("/api/refs/link", map[string]any{"fromUri": suri, "toUri": "nope"}))
	add("link missing", c.post("/api/refs/link", map[string]any{"toUri": turi}))
	var label, role, source string
	if err := db.QueryRow(`SELECT coalesce(label, '<null>'), role, source FROM reference_links WHERE from_uri = ? AND to_uri = ?`, "alma://thread/"+tid, puri).Scan(&label, &role, &source); err != nil {
		t.Fatalf("manual link row: %v", err)
	}
	lines = append(lines, "row "+label+" "+role+" "+source)
	add("backlinks", c.get("/api/refs/backlinks?uri="+esc(turi)))
	add("backlinks limit", c.get("/api/refs/backlinks?uri="+esc(strings.ToUpper(turi[:4])+turi[4:])+"&limit=1"))
	add("backlinks project", c.get("/api/refs/backlinks?uri="+esc(puri)))
	add("backlinks snippet", c.get("/api/refs/backlinks?uri="+esc(suri)))
	add("backlinks none", c.get("/api/refs/backlinks?uri=alma%3A%2F%2Fthread%2Fct-none"))
	add("backlinks missing", c.get("/api/refs/backlinks"))
	m1uri := "alma://thread/" + tid + "/message/" + m1
	add("resolve thread", c.get("/api/refs/resolve?uri="+esc(turi)))
	add("resolve own thread", c.post("/api/refs/resolve", map[string]any{"uri": "alma://thread/" + tid}))
	add("resolve message", c.get("/api/refs/resolve?uri="+esc(m1uri)))
	add("resolve message gone", c.get("/api/refs/resolve?uri="+esc("alma://thread/"+tid+"/message/gone-slot")))
	add("resolve snippet", c.get("/api/refs/resolve?uri="+esc(suri)))
	add("resolve snippet full", c.get("/api/refs/resolve?uri="+esc(suri)+"&full=1"))
	add("resolve snippet missing", c.post("/api/refs/resolve", map[string]any{"uri": "alma://snippet/ct-none", "full": true}))
	add("resolve many", c.post("/api/refs/resolve", map[string]any{"uris": []any{suri, "nope", turi, suri, m1uri}}))
	add("resolve many empty", c.post("/api/refs/resolve", map[string]any{"uris": []any{}}))
	add("resolve bad", c.get("/api/refs/resolve?uri=nope"))
	add("context", c.get("/api/refs/context?threadId="+esc(tid)))
	add("context other", c.get("/api/refs/context?threadId="+esc(t2)))
	add("context none", c.get("/api/refs/context?threadId=ct-no-such-thread"))
	add("context missing", c.get("/api/refs/context"))
	if os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" {
		if w := wakes(); w != woke {
			t.Errorf("lazy: %d Node wake(s) during the walk", w-woke)
		}
	}

	out := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "refs-links-g23.golden.txt")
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
