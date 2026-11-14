//go:build contract

package contract

import (
	"regexp"
	"testing"
	"time"
)

// b45MS masks the clock fields a goal or loop carries.
var b45MS = regexp.MustCompile(`"(startedAt|stoppedAt|setAt|updatedAt|timestamp)":("[^"]*"|[0-9]+)`)

// TestCtThreadsB45 clears a goal and sets, replaces and stops a loop (B45:
// Go writes the metadata; Node keeps the loop scheduler), with the
// metadata and the broadcasts read back after each step. Node, Go and
// go-proxy share one golden.
func TestCtThreadsB45(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	n := newB22Norm()
	var lines []string
	mask := func(s string) string { return b45MS.ReplaceAllString(n.str(s), `"$1":<t>`) }
	step := func(name string, r *ctResp) *ctResp {
		lines = append(lines, name+" "+itoa(r.Status)+" "+mask(string(r.Body)))
		return r
	}
	tid := str(ctThread(t, c, nil)["id"])
	n.add(tid, "<t>")
	base := "/api/threads/" + esc(tid)
	t.Cleanup(func() { c.del(base + "/loop") })
	events := func(name string, mark int, typ string, want int) {
		var got []map[string]any
		eventually(t, 10*time.Second, name+" "+typ, func() bool {
			got = got[:0]
			for _, m := range ws.since(mark) {
				if m["type"] == typ && dig(m, "data", "threadId") == tid {
					got = append(got, m)
				}
			}
			return len(got) >= want
		})
		for _, m := range got {
			lines = append(lines, name+" ws "+mask(string(mustJSON(m["data"]))))
		}
	}
	meta := func(name string) {
		th := c.get(base).Want(200).Obj()
		m, _ := th["metadata"].(map[string]any)
		for _, k := range []string{"goal", "loop", "ctKeep"} {
			lines = append(lines, name+" metadata."+k+" "+mask(string(mustJSON(m[k]))))
		}
	}
	c.put(base, map[string]any{"metadata": map[string]any{"ctKeep": true}}).Want(200)

	// route: DELETE /api/threads/:id/goal
	mark := ws.mark()
	step("clear none", c.del(base+"/goal"))
	events("clear none", mark, "goal_updated", 1)
	c.put(base+"/goal", map[string]any{"condition": "ct-b45 goal", "paused": true}).Want(200)
	meta("goal set")
	mark = ws.mark()
	step("clear", c.del(base+"/goal"))
	events("clear", mark, "goal_updated", 1)
	meta("goal cleared")
	step("goal after", c.get(base+"/goal"))
	step("clear missing", c.del("/api/threads/ct-b45-no-such-thread/goal"))

	// route: PUT /api/threads/:id/loop
	step("loop blank", c.put(base+"/loop", map[string]any{"prompt": " \t "}))
	step("loop null", c.put(base+"/loop", map[string]any{"prompt": nil}))
	step("loop missing", c.put("/api/threads/ct-b45-no-such-thread/loop", map[string]any{"prompt": "x"}))
	mark = ws.mark()
	step("loop lead", c.put(base+"/loop", map[string]any{"prompt": "  15m ct-b45 check  "}))
	events("loop lead", mark, "loop_updated", 1)
	meta("loop set")
	step("loop trail", c.put(base+"/loop", map[string]any{"prompt": "ct-b45 poll EVERY 3 Hours"}))
	step("loop given", c.put(base+"/loop", map[string]any{"prompt": "ct-b45 poll every 3 hours", "intervalMs": "150000"}))
	step("loop number", c.put(base+"/loop", map[string]any{"prompt": 7}))
	step("loop bare", c.put(base+"/loop", map[string]any{"prompt": "2d"}))
	step("loop huge", c.put(base+"/loop", map[string]any{"prompt": "ct-b45 x", "intervalMs": 1e15}))
	step("loop words", c.put(base+"/loop", map[string]any{"prompt": "5mins ct-b45 every second"}))
	step("loop get", c.get(base+"/loop"))

	// route: DELETE /api/threads/:id/loop
	mark = ws.mark()
	step("stop", c.del(base+"/loop"))
	events("stop", mark, "loop_updated", 1)
	meta("loop stopped")
	step("stop again", c.del(base+"/loop"))
	step("stop missing", c.del("/api/threads/ct-b45-no-such-thread/loop"))
	step("loop after", c.get(base+"/loop"))

	if ctServer() == "go" && b24HasLog(t) { // go-proxy sends every route to Node
		for _, needle := range []string{"[threads-b45] goal thread " + tid + ": cleared in Go", "[threads-b45] loop thread " + tid + ": stopped in Go", "[GoLoop] thread " + tid + ": loop_updated broadcast, timer off"} {
			eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, 0, needle) >= 1 })
		}
	}
	goldenCompare(t, "threads_b45.golden", lines)
}
