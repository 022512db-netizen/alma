//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtInjectIdleG23 pins inject-test-message's index and broadcast
// (Node's threads-rt inject-added, which Go runs while the lazy Node child
// is idle) against Node, recorded in node mode (CT_UPDATE_GOLDEN=1): the
// response, the message_added frame on /ws/memory byte for byte, the FTS
// row, the reference links, the gallery rows and, for a user row, its time
// clues. A lazy go server wakes no Node for the first two rows; the third,
// an assistant row with an image part, is Node's (its gallery sync), and a
// fresh lazy server wakes Node for it:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtInjectIdleG23 sh scripts/contract.sh node
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtInjectIdleG23$' sh scripts/contract.sh go
func TestCtInjectIdleG23(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	// The tool model reads the user row's time clues.
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	mcToolModel(t, c, model)
	tag := letterTag()
	llm.On(func(r *mockllm.Request) bool {
		b := string(r.Body)
		return strings.Contains(b, tag) && strings.Contains(b, "calendar time expressions")
	}, mockllm.Reply{Text: `[{"expression":"2031-07-03","date":"2031-07-03","endDate":null,"time":null}]`})
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	lazy := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go"
	fresh := lazy && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	readLog := func() string { b, _ := os.ReadFile(logf); return string(b) }
	wakes := func() int { return strings.Count(readLog(), "[GoLazy] wake") }
	woke := wakes()
	// route: WS /ws/memory
	ws := wsDial(t, "/ws/memory")
	n := newB22Norm()
	tid := str(ctThread(t, c, nil)["id"])
	n.add(tid, "<tid>")
	n.add(tag, "<tag>")
	var lines []string
	inject := func(i int, body map[string]any) {
		mark := ws.mark()
		// route: POST /api/threads/:threadId/inject-test-message
		resp := c.post("/api/threads/"+esc(tid)+"/inject-test-message", body).Want(200)
		id := str(resp.Obj()["messageId"])
		n.add(id, "<row"+itoa(i)+">")
		n.add(strings.TrimPrefix(id, tid+"--"), "<ui"+itoa(i)+">")
		lines = append(lines, "inject "+itoa(i)+": "+n.str(strings.TrimSpace(string(resp.Body))))
		ws.waitFor(mark, 5*time.Second, "message_added", func(m map[string]any) bool {
			return m["type"] == "message_added" && strings.Contains(jsonStr(m["data"]), id)
		})
		time.Sleep(300 * time.Millisecond) // a second frame for the row would show here
		for _, raw := range ws.rawSince(mark) {
			if strings.Contains(raw, id) {
				lines = append(lines, "  /ws/memory "+n.str(raw))
			}
		}
		var k int
		var content string
		if err := db.QueryRow(`SELECT count(*), coalesce(max(content), '') FROM messages_fts WHERE message_id = ?`, id).Scan(&k, &content); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, "  fts "+itoa(k)+" "+n.str(strings.TrimSpace(content)))
		var links, gallery int
		var toURI string
		if err := db.QueryRow(`SELECT count(*), coalesce(group_concat(to_uri), '') FROM reference_links WHERE message_id = ?`, id).Scan(&links, &toURI); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(`SELECT count(*) FROM gallery_images WHERE message_id = ?`, id).Scan(&gallery); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, "  links "+itoa(links)+" "+n.str(toURI)+" gallery "+itoa(gallery))
		if body["role"] == "user" {
			clues, parser := 0, ""
			for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
				db.QueryRow(`SELECT parser FROM time_clue_index_state WHERE message_id = ?`, id).Scan(&parser)
				if err := db.QueryRow(`SELECT count(*) FROM message_time_clues WHERE message_id = ? AND date = '2031-07-03'`, id).Scan(&clues); err != nil {
					t.Fatal(err)
				}
				if parser == "model" && clues > 0 {
					break
				}
			}
			lines = append(lines, "  time clues "+itoa(clues)+" "+parser)
		}
	}
	inject(1, map[string]any{"parts": []any{
		map[string]any{"type": "text", "text": "ct-g23 inject ✓ 😀 «q» <b>&amp;</b> see [the chat](alma://thread/" + tid + ")"},
	}})
	inject(2, map[string]any{"role": "user", "parts": []any{
		map[string]any{"type": "text", "text": "ct-g23 " + tag + " let's meet on 2031-07-03"},
	}})
	if lazy {
		if w := wakes(); w != woke {
			t.Errorf("lazy: %d Node wake(s) for the rows Go indexes", w-woke)
		}
	}
	if fresh && logf != "" {
		g21NoNode(t, logf, "inject-test-message")
		if k := strings.Count(readLog(), "indexed and broadcast in Go (Node idle)"); k != 2 {
			t.Errorf("fresh: %d of 2 rows indexed in Go", k)
		}
	}
	inject(3, map[string]any{"role": "assistant", "parts": []any{
		map[string]any{"type": "text", "text": "ct-g23 an image"},
		map[string]any{"type": "file", "mediaType": "image/png", "url": "https://example.invalid/ct-g23.png"},
	}})
	if fresh && logf != "" && wakes() == woke {
		t.Errorf("fresh: the image row was not handed to Node")
	}
	out := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "inject-idle-g23.golden.txt")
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
