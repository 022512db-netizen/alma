//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCtNoticeIdleG23 pins a thread notice's index and broadcast (Node's
// threads-rt notice-added, which Go runs while the lazy Node child is idle)
// against Node, recorded in node mode (CT_UPDATE_GOLDEN=1): the response,
// the message_added frame a /ws/threads client gets, and the FTS row. A
// lazy go server wakes no Node for it; there the frame is read only with
// G7's local hub (ALMA_GO_TURN_BEGIN=1), as the dial would start Node
// otherwise. Run alone on a fresh lazy server, Node never starts and the
// notices are indexed in Go:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtNoticeIdleG23 sh scripts/contract.sh node
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 ALMA_GO_TURN_BEGIN=1 CT_RUN='^TestCtNoticeIdleG23$' sh scripts/contract.sh go
func TestCtNoticeIdleG23(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	lazy := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go"
	fresh := lazy && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	wakes := func() int {
		b, _ := os.ReadFile(logf)
		return strings.Count(string(b), "[GoLazy] wake")
	}
	woke := wakes()
	ws := g23ThreadsWS(t)
	n := newB22Norm()
	tid := str(ctThread(t, c, nil)["id"])
	n.add(tid, "<tid>")
	var lines []string
	for i, text := range []string{"ct-g23 idle notice ✓ 😀 «q» <b>&amp;</b>", "  second\n\tnotice  "} {
		mark := 0
		if ws != nil {
			mark = ws.mark()
		}
		// route: POST /api/threads/:threadId/notify
		resp := c.post("/api/threads/"+esc(tid)+"/notify", map[string]any{"text": text, "noContext": i == 1}).Want(200)
		var out map[string]any
		if err := json.Unmarshal(resp.Body, &out); err != nil {
			t.Fatal(err)
		}
		id := str(out["messageId"])
		n.add(id, "<row"+itoa(i+1)+">")
		n.add(strings.TrimPrefix(id, tid+"--"), "<ui"+itoa(i+1)+">")
		lines = append(lines, "notify "+itoa(i+1)+": "+n.str(strings.TrimSpace(string(resp.Body))))
		if ws != nil {
			ev := ws.waitFor(mark, 5*time.Second, "message_added", func(m map[string]any) bool {
				return m["type"] == "message_added" && strings.Contains(jsonStr(m["data"]), id)
			})
			lines = append(lines, "  message_added "+n.str(b22TS.ReplaceAllString(jsonStr(ev["data"]), "<ts>")))
		}
		var k int
		var content string
		if err := db.QueryRow(`SELECT count(*), coalesce(max(content), '') FROM messages_fts WHERE message_id = ?`, id).Scan(&k, &content); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, "  fts "+itoa(k)+" "+strings.TrimSpace(content))
	}
	if lazy {
		if w := wakes(); w != woke {
			t.Errorf("lazy: %d Node wake(s) for the notices", w-woke)
		}
	}
	if fresh && logf != "" {
		g21NoNode(t, logf, "notices")
		if b, _ := os.ReadFile(logf); strings.Count(string(b), "indexed and broadcast in Go (Node idle)") != 2 {
			t.Errorf("fresh: the notices were not indexed in Go")
		}
	}
	out := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "notice-idle-g23.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden:\n%s", out)
		return
	}
	want, _ := os.ReadFile(golden)
	if ws == nil { // no frame read: the golden's frames are left out
		var keep []string
		for _, l := range strings.SplitAfter(string(want), "\n") {
			if !strings.HasPrefix(l, "  message_added ") {
				keep = append(keep, l)
			}
		}
		want = []byte(strings.Join(keep, ""))
	}
	if out != string(want) {
		t.Fatalf("differs from %s; got:\n%s\nwant:\n%s", golden, out, want)
	}
}

// g23ThreadsWS dials /ws/threads, except on a lazy go server without G7's
// local hub (ALMA_GO_TURN_BEGIN=1), where the dial itself starts Node and a
// test's no-wake check would hold vacuously: nil there.
func g23ThreadsWS(t *testing.T) *ctWS {
	t.Helper()
	if os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" && os.Getenv("ALMA_GO_TURN_BEGIN") != "1" {
		return nil
	}
	return wsDial(t, "/ws/threads")
}
