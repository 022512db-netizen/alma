//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCtProjectCardNamedG23 pins nameResumePointers on the project card
// routes byte for byte against Node (recorded in node mode,
// CT_UPDATE_GOLDEN=1): a raw label (empty, the URI, any alma:// text, a
// pasted @kind/id) takes the title of the thread, message or snippet it
// points at; a named pointer, and one whose object is gone, keep theirs.
// PUT, propose, GET (stored raw labels, in the card and its proposal) and
// an accepted proposal all name; the stored columns are read back. In lazy
// go mode the walk wakes no Node.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtProjectCardNamedG23 sh scripts/contract.sh node
func TestCtProjectCardNamedG23(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	wakes := func() int {
		b, _ := os.ReadFile(os.Getenv("ALMA_CT_SERVER_LOG"))
		return strings.Count(string(b), "[GoLazy] wake")
	}
	woke := wakes()
	n := newB22Norm()
	u := uniq("g23p")
	n.add(u, "<u>")
	id := str(ctWorkspace(t, c, ctTempDir(t))["id"])
	n.add(id, "<ws>")
	th := ctThread(t, c, nil)
	tid := str(th["id"])
	n.add(tid, "<tid>")
	n.add(str(th["title"]), "<title>")
	sid, mid := u+"-snip", u+"-m1"
	t.Cleanup(func() {
		ctExec(t, db, `DELETE FROM reference_snippets WHERE id = ?`, sid)
		ctExec(t, db, `DELETE FROM chat_messages WHERE id = ?`, mid)
	})
	ctExec(t, db, `INSERT INTO reference_snippets (id, thread_id, message_id, slot_id, text, text_hash, title, created_at) VALUES (?, ?, NULL, NULL, ?, 'h', ?, '2001-05-01T00:00:00.000Z')`,
		sid, tid, "a kept passage", "  Card snip 中  ")
	body, _ := json.Marshal(map[string]any{"id": mid, "role": "user", "parts": []any{map[string]any{"type": "text", "text": "the plan 😀 for " + strings.Repeat("x", 230)}}})
	ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, depth, message, timestamp, created_at, updated_at) VALUES (?, ?, NULL, ?, 0, ?, ?, ?, ?)`,
		mid, tid, mid, string(body), "2001-05-01T08:30:00.000Z", "2001-05-01T08:30:00.000Z", "2001-05-01T08:30:00.000Z")
	// On the thread's path, as a message the app wrote is (else reading the
	// thread runs Node's one-time path rebuild).
	ctExec(t, db, `UPDATE chat_threads SET metadata = json_set(COALESCE(metadata, '{}'), '$.activePath', json_array(?), '$._activePathRebuilt', json('true')) WHERE id = ?`, mid, tid)

	turi, suri, muri := "alma://thread/"+tid, "alma://snippet/"+sid, "alma://thread/"+tid+"/message/"+mid
	gone := "alma://thread/" + u + "-gone"
	ptr := func(uri, label string) map[string]any { return map[string]any{"uri": uri, "label": label} }
	raw := []any{
		map[string]any{"uri": turi, "label": turi, "note": " first "},
		ptr(turi, "@thread/"+tid),
		map[string]any{"uri": muri},
		ptr(suri, "alma://whatever"),
		ptr(gone, gone),
		ptr(turi, "Named"),
		ptr(suri, "  "),
	}

	var lines []string
	step := func(name string, r *ctResp) {
		lines = append(lines, name+" "+itoa(r.Status)+" "+n.str(string(r.Body)))
	}
	stored := func(name string) {
		var card *string
		if err := db.QueryRow(`SELECT project_card FROM workspaces WHERE id = ?`, id).Scan(&card); err != nil {
			t.Fatal(err)
		}
		v := "null"
		if card != nil {
			v = n.str(*card)
		}
		lines = append(lines, name+" stored "+v)
	}
	ts := func(s string) string { // the card's own timestamps
		for _, k := range []string{"updatedAt", "confirmedAt", "proposedAt"} {
			for {
				i := strings.Index(s, `"`+k+`":"20`)
				if i < 0 {
					break
				}
				j := i + len(k) + 4
				s = s[:j] + "<ts>" + s[j+24:]
			}
		}
		return s
	}
	p := "/api/workspaces/" + esc(id)
	setup := wakes()

	step("put", c.put(p+"/project-card", map[string]any{"brief": "b", "resume": raw}))
	stored("put")
	step("propose", c.post(p+"/project-card/propose", map[string]any{"reason": "r", "resume": raw[2:5]}))
	stored("propose")
	step("accept", c.post(p+"/project-card/resolve-proposal", map[string]any{"accept": true}))
	stored("accept")

	// A stored card with raw labels in both lists: GET names them, the
	// column stays as it was.
	card, _ := json.Marshal(map[string]any{"brief": "s", "focus": "", "resume": raw[:3],
		"proposal": map[string]any{"focus": "f", "resume": raw[3:], "reason": "r", "proposedAt": "2001-05-02T00:00:00.000Z"}})
	ctExec(t, db, `UPDATE workspaces SET project_card = ? WHERE id = ?`, string(card), id)
	step("get", c.get(p+"/project-card"))
	stored("get")
	step("accept stored", c.post(p+"/project-card/resolve-proposal", map[string]any{"accept": true}))
	stored("accept stored")

	if os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" {
		if w := wakes(); w != woke {
			b, _ := os.ReadFile(os.Getenv("ALMA_CT_SERVER_LOG"))
			for _, l := range strings.Split(string(b), "\n") {
				if strings.Contains(l, "[GoLazy] wake") {
					t.Log(l)
				}
			}
			t.Errorf("lazy: %d Node wake(s) during the walk (%d before the first card route)", w-woke, setup-woke)
		}
	}

	for i := range lines {
		lines[i] = ts(lines[i])
	}
	out := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "project-card-named-g23.golden.txt")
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
