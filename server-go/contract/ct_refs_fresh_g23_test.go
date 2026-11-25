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

// TestCtRefsFreshThreadG23 pins GET /api/refs/resolve, GET
// /api/refs/context and GET /api/refs/recipes on threads nobody has opened,
// byte for byte against Node (recorded in node mode, CT_UPDATE_GOLDEN=1):
// threads just created (metadata {}, as a channel or cron thread is when
// someone links it) and threads whose stored chronology is older than
// their messages. Node's getThreadWithMessages writes the activePath
// migration and the chronology refresh before it answers; the stored
// metadata after the walk is pinned too, and neither write may touch
// updated_at. In lazy go mode the walk wakes no Node (G23).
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
	fresh3 := ctThread(t, c, nil)
	f3id := str(fresh3["id"])
	n.add(f3id, "<fresh3>")
	n.add(str(fresh3["title"]), "<fresh3 title>")
	var mids []string
	t.Cleanup(func() {
		for _, id := range mids {
			ctExec(t, db, `DELETE FROM chat_messages WHERE id = ?`, id)
		}
	})
	// staleThread: rebuilt once, but the chronology stored is from before
	// its messages (a turn wrote after the last read).
	staleThread := func(label string) string {
		th := ctThread(t, c, nil)
		id := str(th["id"])
		n.add(id, "<"+label+">")
		n.add(str(th["title"]), "<"+label+" title>")
		m1, m2 := u+"-"+label+"-m1", u+"-"+label+"-m2"
		mids = append(mids, m1, m2)
		msg := func(mid, parent, created, role, text string) {
			body, _ := json.Marshal(map[string]any{"id": mid, "role": role, "parts": []any{map[string]any{"type": "text", "text": text}}})
			var p any
			if parent != "" {
				p = parent
			}
			ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, depth, message, timestamp, created_at, updated_at) VALUES (?, ?, ?, ?, 0, ?, ?, ?, ?)`,
				mid, id, p, mid, string(body), created, created, created)
		}
		msg(m1, "", "2001-05-01T08:30:00.000Z", "user", "a question from a channel 中文 😀")
		msg(m2, m1, "2001-05-01T08:31:00.000Z", "assistant", "the reply, written after the last read")
		ctExec(t, db, `UPDATE chat_threads SET metadata = json_set(coalesce(metadata, '{}'), '$.activePath', json_array(?, ?), '$._activePathRebuilt', json('true'),
			'$.chronology', json_object('coverage', 'active-path')) WHERE id = ?`, m1, m2, id)
		return id
	}
	sid := staleThread("stale")
	s2id := staleThread("stale2")

	updated := func(id string) string {
		var s string
		if err := db.QueryRow(`SELECT updated_at FROM chat_threads WHERE id = ?`, id).Scan(&s); err != nil {
			t.Fatalf("updated_at %s: %v", id, err)
		}
		return s
	}
	ids := []string{fid, f2id, f3id, sid, s2id}
	before := map[string]string{}
	for _, id := range ids {
		before[id] = updated(id)
	}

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
	add("recipes fresh3", c.get("/api/refs/recipes?threadId="+esc(f3id)))
	add("recipes stale2", c.get("/api/refs/recipes?threadId="+esc(s2id)))
	if os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" {
		if w := wakes(); w != woke {
			t.Errorf("lazy: %d Node wake(s) during the walk", w-woke)
		}
	}
	for _, id := range ids {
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
