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

// TestCtRefsFreshThreadG23 pins GET /api/refs/resolve and GET
// /api/refs/context on threads nobody has opened, byte for byte against
// Node (recorded in node mode, CT_UPDATE_GOLDEN=1): a thread just created
// (metadata {}, as a channel or cron thread is when someone links it) and a
// thread whose stored chronology is older than its messages. Node's
// getThreadWithMessages writes the activePath migration and the chronology
// refresh before it answers; the stored metadata after the walk is pinned
// too, and neither write may touch updated_at. In lazy go mode the walk
// wakes no Node (G23).
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtRefsFreshThreadG23 sh scripts/contract.sh node
func TestCtRefsFreshThreadG23(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	wakes := func() int {
		b, _ := os.ReadFile(os.Getenv("ALMA_CT_SERVER_LOG"))
		return strings.Count(string(b), "[GoLazy] wake")
	}
	woke := wakes()
	n := newB22Norm()
	u := uniq("g23f")
	n.add(u, "<u>")

	fresh := ctThread(t, c, nil)
	fid := str(fresh["id"])
	n.add(fid, "<fresh>")
	n.add(str(fresh["title"]), "<fresh title>")
	fresh2 := ctThread(t, c, nil)
	f2id := str(fresh2["id"])
	n.add(f2id, "<fresh2>")
	n.add(str(fresh2["title"]), "<fresh2 title>")
	stale := ctThread(t, c, nil)
	sid := str(stale["id"])
	n.add(sid, "<stale>")
	n.add(str(stale["title"]), "<stale title>")

	m1, m2 := u+"-m1", u+"-m2"
	t.Cleanup(func() { ctExec(t, db, `DELETE FROM chat_messages WHERE id IN (?, ?)`, m1, m2) })
	msg := func(id, parent, created, role, text string) {
		body, _ := json.Marshal(map[string]any{"id": id, "role": role, "parts": []any{map[string]any{"type": "text", "text": text}}})
		var p any
		if parent != "" {
			p = parent
		}
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, depth, message, timestamp, created_at, updated_at) VALUES (?, ?, ?, ?, 0, ?, ?, ?, ?)`,
			id, sid, p, id, string(body), created, created, created)
	}
	msg(m1, "", "2001-05-01T08:30:00.000Z", "user", "a question from a channel 中文 😀")
	msg(m2, m1, "2001-05-01T08:31:00.000Z", "assistant", "the reply, written after the last read")
	// Rebuilt once, but the chronology stored is from before these messages.
	ctExec(t, db, `UPDATE chat_threads SET metadata = json_set(coalesce(metadata, '{}'), '$.activePath', json_array(?, ?), '$._activePathRebuilt', json('true'),
		'$.chronology', json_object('coverage', 'active-path')) WHERE id = ?`, m1, m2, sid)

	updated := func(id string) string {
		var s string
		if err := db.QueryRow(`SELECT updated_at FROM chat_threads WHERE id = ?`, id).Scan(&s); err != nil {
			t.Fatalf("updated_at %s: %v", id, err)
		}
		return s
	}
	before := map[string]string{fid: updated(fid), f2id: updated(f2id), sid: updated(sid)}

	var lines []string
	ms := regexp.MustCompile(`"updatedAt":\d{12,}`)
	add := func(name string, r *ctResp) {
		body := n.str(strings.TrimSpace(string(r.Body)))
		lines = append(lines, name+" "+itoa(r.Status)+" "+ms.ReplaceAllString(body, `"updatedAt":<ms>`))
	}
	add("resolve fresh", c.get("/api/refs/resolve?uri="+esc("alma://thread/"+fid)))
	add("resolve fresh again", c.get("/api/refs/resolve?uri="+esc("alma://thread/"+fid)))
	add("context fresh2", c.get("/api/refs/context?threadId="+esc(f2id)))
	add("resolve stale", c.post("/api/refs/resolve", map[string]any{"uri": "alma://thread/" + sid}))
	add("resolve many", c.post("/api/refs/resolve", map[string]any{"uris": []any{"alma://thread/" + f2id, "alma://thread/" + sid}}))
	add("context stale", c.get("/api/refs/context?threadId="+esc(sid)))
	if os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" {
		if w := wakes(); w != woke {
			t.Errorf("lazy: %d Node wake(s) during the walk", w-woke)
		}
	}
	for _, id := range []string{fid, f2id, sid} {
		var meta string
		if err := db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = ?`, id).Scan(&meta); err != nil {
			t.Fatalf("metadata %s: %v", id, err)
		}
		lines = append(lines, "metadata "+n.str(id)+" "+n.str(meta))
		if after := updated(id); after != before[id] {
			t.Errorf("%s: updated_at moved %s -> %s (the repairs skip it)", n.str(id), before[id], after)
		}
	}

	out := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "refs-fresh-g23.golden.txt")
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
