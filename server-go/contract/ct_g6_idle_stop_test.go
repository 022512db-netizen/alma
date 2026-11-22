//go:build contract

package contract

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G6a (PLAN.md "G6: turn entry"): a stop_generation for a thread with no
// generation is served by Go's /ws/threads (internal/threads/idlestop.go):
// Node's reset path — is_generating = 0 where it was set, then
// thread_generating {id, isGenerating: false, reason: 'reset'} — without
// a trip to Node's handler. Three such stops: a thread left stuck
// generating (no generation holds it), the same thread again (now idle:
// no write) and a thread whose turn has just finished. Two sockets see the
// frames byte for byte (timestamps and ids normalized) as in node mode
// (golden idle-stop-g6.golden.txt), in every mode and with the kill switch
// ALMA_NODE_GEN_TURN_ENTRY=1; the server log proves who served them.

func g6EntryInGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_GEN_TURN_ENTRY") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

var g6Stamp = regexp.MustCompile(`"timestamp":"[^"]*"`)

func TestCtG6IdleStop(t *testing.T) {
	db := ctDB(t)
	c, llm, model, ws, _ := b28Setup(t)
	ws2 := wsDial(t, "/ws/threads")
	stuck := str(ctThread(t, c, map[string]any{"model": model})["id"])
	done := str(ctThread(t, c, map[string]any{"model": model})["id"])
	text := uniq("ct-g6-idle")
	llm.On(tfStream(text), mockllm.Reply{Text: "ct-g6 answered"})
	m := generate(t, ws, done, model, text)
	ws.waitFor(m, 30*time.Second, "generation_completed", func(m map[string]any) bool {
		return m["type"] == "generation_completed" && dig(m, "data", "threadId") == done
	})
	tfIdle(t, c, done)
	ctExec(t, db, `UPDATE chat_threads SET is_generating = 1, updated_at = '2020-01-01T00:00:00.000Z' WHERE id = ?`, stuck)
	from := b25LogLen(t)

	var lines []string
	stamp := func(tid string) string {
		var at string
		var gen bool
		if err := db.QueryRow(`SELECT updated_at, is_generating FROM chat_threads WHERE id = ?`, tid).Scan(&at, &gen); err != nil {
			t.Fatal(err)
		}
		if at == "2020-01-01T00:00:00.000Z" {
			at = "untouched"
		} else {
			at = "written"
		}
		return "is_generating " + map[bool]string{true: "1", false: "0"}[gen] + ", updated_at " + at
	}
	names := strings.NewReplacer(stuck, "<stuck>", done, "<done>")
	// route: WS /ws/threads
	stop := func(label, tid string) {
		m1, m2 := ws.mark(), ws2.mark()
		tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
		for i, w := range []*ctWS{ws, ws2} {
			mk := []int{m1, m2}[i]
			w.waitFor(mk, 15*time.Second, "reset", func(m map[string]any) bool {
				return m["type"] == "thread_generating" && dig(m, "data", "id") == tid && dig(m, "data", "reason") == "reset"
			})
		}
		// Anything else the stop sends lands in this window.
		time.Sleep(400 * time.Millisecond)
		for i, w := range []*ctWS{ws, ws2} {
			for _, raw := range w.rawSince([]int{m1, m2}[i]) {
				if !strings.Contains(raw, tid) {
					continue
				}
				lines = append(lines, label+" ws"+string(rune('1'+i))+" "+names.Replace(g6Stamp.ReplaceAllString(raw, `"timestamp":"<ts>"`)))
			}
		}
		lines = append(lines, label+" "+stamp(tid))
	}
	if stamp(stuck) != "is_generating 1, updated_at untouched" {
		t.Fatalf("stuck thread: %s", stamp(stuck))
	}
	stop("stuck", stuck)
	ctExec(t, db, `UPDATE chat_threads SET updated_at = '2020-01-01T00:00:00.000Z' WHERE id = ?`, stuck)
	stop("again", stuck)
	ctExec(t, db, `UPDATE chat_threads SET updated_at = '2020-01-01T00:00:00.000Z' WHERE id = ?`, done)
	stop("done", done)
	goldenCompare(t, "idle-stop-g6.golden.txt", lines)

	if !b24HasLog(t) {
		return
	}
	for _, tid := range []string{stuck, done} {
		n := map[string]int{stuck: 2, done: 1}[tid]
		if g6EntryInGo() {
			b27Lines(t, from, n, "[genctl] thread "+tid+": stop with no generation served in Go (reset")
			if got := b27Count(t, from, "[Stop] No active generation for thread "+tid); got != 0 {
				t.Errorf("thread %s: Node ran %d idle stop(s) with turn entry in Go", tid, got)
			}
		} else {
			if got := b27Count(t, 0, "stop with no generation served in Go"); got != 0 {
				t.Errorf("mode %s: Go served %d idle stop(s)", ctServer(), got)
			}
			eventually(t, 15*time.Second, "Node's idle stops", func() bool {
				return b27Count(t, from, "[Stop] No active generation for thread "+tid) >= n
			})
		}
	}
}
