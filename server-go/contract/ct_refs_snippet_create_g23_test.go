//go:build contract

package contract

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestCtRefsSnippetCreateG23 pins POST /api/refs/snippets and the text/web
// branch of POST /api/refs/scratch/:id/promote byte for byte against Node
// (recorded in node mode, CT_UPDATE_GOLDEN=1). It covers:
//   - create's checks: blank text after the trim, the 20000-unit cap (an
//     emoji counts two), the CRLF rewrite that brings a text under it, and
//     the 80-unit title;
//   - the title's whitespace collapse, and an empty title becoming null;
//   - the slot a messageId picks up, for a message with a slot of its own,
//     one without, an unknown id and "";
//   - the body links a text with references indexes (canonical URI, first
//     label, duplicates dropped);
//   - promote: a text whose row carries the thread, a web page (its Source
//     line, with and without a title) whose thread comes from the body, an
//     empty row thread falling back to the body, no thread at all, nothing to
//     keep, a label past 80, and a second promote answering the first URI.
//
// Every stored row and its body links are read back. In lazy go mode the
// walk wakes no Node.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtRefsSnippetCreateG23 sh scripts/contract.sh node
func TestCtRefsSnippetCreateG23(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	wakes := func() int {
		b, _ := os.ReadFile(os.Getenv("ALMA_CT_SERVER_LOG"))
		return strings.Count(string(b), "[GoLazy] wake")
	}
	woke := wakes()
	ws := g23ThreadsWS(t)
	n := newB22Norm()
	u := uniq("g23s")
	n.add(u, "<u>")
	th := ctThread(t, c, nil)
	tid := str(th["id"])
	n.add(tid, "<tid>")
	other := ctThread(t, c, nil)
	t2 := str(other["id"])
	n.add(t2, "<t2>")

	m1, m2 := u+"-m1", u+"-m2"
	scr := func(k string) string { return "scr-" + u + "-" + k }
	t.Cleanup(func() {
		ctExec(t, db, `DELETE FROM reference_links WHERE from_uri IN (SELECT 'alma://snippet/' || id FROM reference_snippets WHERE thread_id IN (?, ?, ?))`, tid, t2, u+"-ghost")
		ctExec(t, db, `DELETE FROM reference_snippets WHERE thread_id IN (?, ?, ?)`, tid, t2, u+"-ghost")
		ctExec(t, db, `DELETE FROM chat_messages WHERE id IN (?, ?)`, m1, m2)
		ctExec(t, db, `DELETE FROM scratch_references WHERE id LIKE ?`, "scr-"+u+"-%")
	})
	msg := func(id string, slot any) {
		body, _ := json.Marshal(map[string]any{"id": id, "role": "user", "parts": []any{map[string]any{"type": "text", "text": "hi"}}})
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, depth, message, timestamp, created_at, updated_at) VALUES (?, ?, NULL, ?, 0, ?, ?, ?, ?)`,
			id, tid, slot, string(body), "2001-06-01T08:00:00.000Z", "2001-06-01T08:00:00.000Z", "2001-06-01T08:00:00.000Z")
	}
	msg(m1, u+"-slot1")
	msg(m2, nil)
	seed := func(k, kind, label string, thread any, payload map[string]any) {
		p, _ := json.Marshal(payload)
		ctExec(t, db, `INSERT INTO scratch_references (id, kind, label, payload, thread_id, workspace_id, created_at, expires_at) VALUES (?, ?, ?, ?, ?, NULL, '2001-06-01T09:00:00.000Z', '2999-01-01T00:00:00.000Z')`,
			scr(k), kind, label, string(p), thread)
	}
	seed("text", "text", "Kept label", tid, map[string]any{"text": "  a kept passage\r\nline two  "})
	seed("web", "web", "Web page", nil, map[string]any{"url": "https://example.com/a", "title": "Example 页", "text": "para"})
	seed("bare", "web", "Bare page", "", map[string]any{"url": "https://example.com/b"})
	seed("lost", "text", "No thread", nil, map[string]any{"text": "x"})
	seed("empty", "text", "Empty", tid, map[string]any{"text": " \n "})
	seed("named", "text", strings.Repeat("n", 81), tid, map[string]any{"text": "named"})

	snip := regexp.MustCompile(`snip-[0-9a-f]{12}`)
	textHash := regexp.MustCompile(`"text_hash":"[0-9a-f]{40}"`)
	ts := regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z`)
	runs := func(s string) string { // a run of 41+ of one rune as <r×n>
		var b strings.Builder
		rs := []rune(s)
		for i := 0; i < len(rs); {
			j := i
			for j < len(rs) && rs[j] == rs[i] {
				j++
			}
			if j-i > 40 {
				fmt.Fprintf(&b, "<%c×%d>", rs[i], j-i)
			} else {
				b.WriteString(string(rs[i:j]))
			}
			i = j
		}
		return b.String()
	}
	clean := func(s string) string {
		for _, id := range snip.FindAllString(s, -1) {
			n.add(id)
		}
		s = n.str(s)
		s = textHash.ReplaceAllString(s, `"text_hash":"<sha1>"`)
		s = ts.ReplaceAllStringFunc(s, func(v string) string {
			if strings.HasPrefix(v, "2001-") || strings.HasPrefix(v, "2999-") {
				return v
			}
			return "<ts>"
		})
		return runs(s)
	}
	var lines []string
	var made []string
	add := func(name string, r *ctResp) {
		body := strings.TrimSpace(string(r.Body))
		if r.Status == 200 {
			var o map[string]any
			if json.Unmarshal(r.Body, &o) == nil {
				if uri, _ := o["uri"].(string); strings.HasPrefix(uri, "alma://snippet/") && !slices.Contains(made, strings.TrimPrefix(uri, "alma://snippet/")) {
					made = append(made, strings.TrimPrefix(uri, "alma://snippet/"))
				}
			}
		}
		lines = append(lines, name+" "+itoa(r.Status)+" "+clean(body))
	}
	create := func(name string, b map[string]any) { add(name, c.post("/api/refs/snippets", b)) }

	create("missing text", map[string]any{"threadId": tid})
	create("blank", map[string]any{"threadId": tid, "text": "  \r\n\t "})
	create("long", map[string]any{"threadId": tid, "text": strings.Repeat("a", 20001)})
	create("long emoji", map[string]any{"threadId": tid, "text": strings.Repeat("😀", 10000) + "b"})
	create("crlf fits", map[string]any{"threadId": tid, "text": strings.Repeat("a", 9999) + "\r\n" + strings.Repeat("b", 10000)})
	create("title long", map[string]any{"threadId": tid, "text": "t", "title": strings.Repeat("标", 81)})
	mark := 0
	if ws != nil {
		mark = ws.mark()
	}
	create("plain", map[string]any{"threadId": tid, "text": "\r\n  hello\r\nworld  \r\n", "title": "  My \n\t title  "})
	if ws != nil {
		ws.waitFor(mark, 5*time.Second, "reference_snippet_created", func(m map[string]any) bool {
			return m["type"] == "reference_snippet_created" && dig(m, "data", "threadId") == tid && len(made) > 0 && dig(m, "data", "id") == made[len(made)-1]
		})
	}
	create("empty title", map[string]any{"threadId": tid, "text": "e", "title": "", "messageId": nil})
	create("blank title", map[string]any{"threadId": t2, "text": "b", "title": " \n "})
	create("slot msg", map[string]any{"threadId": tid, "text": "s1", "messageId": m1})
	create("slotless msg", map[string]any{"threadId": tid, "text": "s2", "messageId": m2})
	create("unknown msg", map[string]any{"threadId": tid, "text": "s3", "messageId": u + "-nope"})
	create("empty msg", map[string]any{"threadId": tid, "text": "s4", "messageId": ""})
	create("refs", map[string]any{"threadId": tid, "text": "see @[Other 中](alma://thread/" + t2 + ") and @[again](ALMA://thread/" + t2 + ") and @[here](alma://thread/" + tid + "/message/" + m1 + ")"})
	create("no thread row", map[string]any{"threadId": u + "-ghost", "text": "ghost"})

	promote := func(name, k string, b map[string]any) {
		add(name, c.post("/api/refs/scratch/"+esc(scr(k))+"/promote", b))
	}
	promote("promote text", "text", map[string]any{})
	promote("promote text again", "text", map[string]any{"threadId": t2})
	promote("promote web", "web", map[string]any{"threadId": tid})
	promote("promote bare", "bare", map[string]any{"threadId": t2})
	promote("promote lost", "lost", map[string]any{})
	promote("promote empty", "empty", map[string]any{})
	promote("promote named", "named", map[string]any{})

	for _, id := range made {
		rows, err := db.Query(`SELECT id, thread_id, message_id, slot_id, text, text_hash, title FROM reference_snippets WHERE id = ?`, id)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var a, b, f, g string
			var cc, d, h any
			if err := rows.Scan(&a, &b, &cc, &d, &f, &g, &h); err != nil {
				t.Fatal(err)
			}
			// The hash is the text's SHA-1; the text, with its ids
			// normalized, is shown whole (runs collapsed).
			hash := "sha1(text)"
			if sum := sha1.Sum([]byte(f)); hex.EncodeToString(sum[:]) != g {
				hash = g
			}
			lines = append(lines, clean(fmt.Sprintf("row %s thread=%s msg=%v slot=%v text=%q hash=%s title=%v", a, b, cc, d, f, hash, h)))
		}
		rows.Close()
		lrows, err := db.Query(`SELECT to_uri, to_kind, coalesce(label, '<null>'), coalesce(thread_id, '<null>'), coalesce(message_id, '<null>'), coalesce(slot_id, '<null>'), coalesce(role, '<null>'), source FROM reference_links WHERE from_uri = ? ORDER BY rowid`, "alma://snippet/"+id)
		if err != nil {
			t.Fatal(err)
		}
		for lrows.Next() {
			var v [8]string
			if err := lrows.Scan(&v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6], &v[7]); err != nil {
				t.Fatal(err)
			}
			lines = append(lines, clean("  link "+strings.Join(v[:], " | ")))
		}
		lrows.Close()
	}
	if os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" {
		if w := wakes(); w != woke {
			t.Errorf("lazy: %d Node wake(s) during the walk", w-woke)
		}
	}

	out := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "refs-snippet-create-g23.golden.txt")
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
