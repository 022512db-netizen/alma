//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G23: three threads-rt ops of a lazy launch, answered in Go while Node is
// idle — a goal written (goal_updated; a new goal with no model opens no
// turn), a loop stopped (loop_updated) and a user message's time clues
// read after a reaction (B47) — and the context gauge's numbers. The replies, broadcasts and rows match in
// every mode; FRESH, Node never starts for them. Once Node is up the same
// ops are Node's again. The broadcasts are read on /ws/threads, so FRESH
// needs G7's local hub (ALMA_GO_TURN_BEGIN=1), else the dial wakes Node:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 ALMA_GO_TURN_BEGIN=1 CT_RUN='^TestCtThreadsRtIdleG23$' sh server-go/scripts/contract.sh go
func TestCtThreadsRtIdleG23(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	ws := wsDial(t, "/ws/threads")
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1" && os.Getenv("ALMA_GO_TURN_BEGIN") == "1"
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	mcToolModel(t, c, model)
	// A model that declares its window and a 64000 output cap: the gauge's
	// reserve is then gaugeOutputReserve's own 32000.
	big, bigModel := ctProvider(t, c, llm, "custom")
	c.put("/api/providers/"+esc(str(big["id"]))+"/models", map[string]any{
		"models":          []string{"mock-custom"},
		"availableModels": []any{map[string]any{"id": "mock-custom", "capabilityOverrides": map[string]any{"contextWindow": 150000, "maxOutputTokens": 64000}}},
	}).Want(200)

	frame := func(what string, mark int, typ, tid string, ok func(map[string]any) bool) {
		t.Helper()
		eventually(t, 10*time.Second, what+": "+typ, func() bool {
			for _, m := range ws.since(mark) {
				if m["type"] == typ && dig(m, "data", "threadId") == tid && ok(m) {
					return true
				}
			}
			return false
		})
	}
	gauges := map[string][]any{}
	ops := func(round string) {
		t.Helper()
		tid := str(ctThread(t, c, map[string]any{})["id"])
		base := "/api/threads/" + esc(tid)

		// The context gauge of a thread with a stored overhead and wire
		// ratio, estimated and then from a turn's usage.
		gid := "ct-g23-gauge-" + round
		ctExec(t, db, `DELETE FROM chat_messages WHERE thread_id = ?`, gid)
		ctExec(t, db, `DELETE FROM chat_threads WHERE id = ?`, gid)
		ctExec(t, db, `INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES (?, 'G23 gauge', ?, '2026-03-01T00:00:00.000Z', '2026-03-01T00:00:00.000Z')`,
			gid, `{"activePath":["`+gid+`-u","`+gid+`-a"],"_activePathRebuilt":true,"fixedOverheadTokens":500,"wireTokenRatio":1.37}`)
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, depth, message, metadata, timestamp, created_at, updated_at) VALUES (?, ?, NULL, 0, ?, '{"sentAtTimeZone":"UTC"}', '2026-03-01T10:00:00.000Z', '2026-03-01T10:00:00.000Z', '2026-03-01T10:00:00.000Z')`,
			gid+"-u", gid, `{"id":"`+gid+`-u","role":"user","parts":[{"type":"text","text":"ct gauge `+strings.Repeat("token ", 120)+`"}]}`)
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, depth, message, metadata, timestamp, created_at, updated_at) VALUES (?, ?, ?, 0, ?, NULL, '2026-03-01T10:00:01.000Z', '2026-03-01T10:00:01.000Z', '2026-03-01T10:00:01.000Z')`,
			gid+"-a", gid, gid+"-u", `{"id":"`+gid+`-a","role":"assistant","parts":[{"type":"text","text":"an answer"}]}`)
		gauge := "/api/threads/" + esc(gid) + "/context-usage?model=" + esc(model)
		bigGauge := c.get("/api/threads/" + esc(gid) + "/context-usage?model=" + esc(bigModel)).Want(200).Obj()
		if bigGauge["outputReserve"] != 32000.0 || bigGauge["contextWindow"] != 150000.0 {
			t.Fatalf("%s gauge of a 64000-output model: %v", round, bigGauge)
		}
		delete(bigGauge, "threadId")
		est := c.get(gauge).Want(200).Obj()
		ctExec(t, db, `UPDATE chat_messages SET metadata = '{"usage":{"inputTokens":4321,"outputTokens":7}}' WHERE id = ?`, gid+"-a")
		used := c.get(gauge).Want(200).Obj()
		for _, v := range []map[string]any{est, used} {
			if v["threadId"] != gid || v["contextWindow"] == nil || v["outputReserve"] == nil {
				t.Fatalf("%s gauge: %v", round, v)
			}
			delete(v, "threadId")
		}
		if est["totalTokens"].(float64) <= 500 || used["totalTokens"] != 4328.0 {
			t.Fatalf("%s gauge: estimated %v, from usage %v", round, est, used)
		}
		gauges[round] = []any{est, used, bigGauge}

		// A new goal on a thread with no model: goal_updated, no turn.
		mark := ws.mark()
		g := c.put(base+"/goal", map[string]any{"condition": "ct-g23 " + round + " goal"}).Want(200).Obj()
		if dig(g, "goal", "condition") != "ct-g23 "+round+" goal" || g["started"] != false {
			t.Fatalf("%s goal: %v", round, g)
		}
		frame(round+" goal", mark, "goal_updated", tid, func(m map[string]any) bool {
			return dig(m, "data", "goal", "condition") == "ct-g23 "+round+" goal"
		})
		mark = ws.mark()
		c.put(base+"/goal", map[string]any{"condition": "x", "paused": true}).Want(200)
		frame(round+" pause", mark, "goal_updated", tid, func(m map[string]any) bool {
			return dig(m, "data", "goal", "pausedAt") != nil
		})

		// A loop stopped (written as Node's PUT would have, without the
		// timer the PUT starts).
		ctExec(t, db, `UPDATE chat_threads SET metadata = json_set(coalesce(metadata, '{}'), '$.loop', json(?)) WHERE id = ?`,
			`{"prompt":"ct-g23 loop","intervalMs":900000,"startedAt":1,"nextRunAt":2}`, tid)
		mark = ws.mark()
		if s := c.del(base + "/loop").Want(200).Obj(); s["stopped"] != "ct-g23 loop" {
			t.Fatalf("%s stop: %v", round, s)
		}
		frame(round+" stop", mark, "loop_updated", tid, func(m map[string]any) bool {
			return dig(m, "data", "loop", "stoppedReason") == "stopped by user"
		})
		c.del(base + "/loop").Want(200)

		// A reaction on a user message: its time clues, read by the tool model.
		tag := letterTag()
		mid := "ct-g23-rt-" + strings.ToLower(tag)
		llm.On(func(r *mockllm.Request) bool {
			b := string(r.Body)
			return strings.Contains(b, tag) && strings.Contains(b, "calendar time expressions")
		}, mockllm.Reply{Text: `[{"expression":"2031-07-03","date":"2031-07-03","endDate":null,"time":null}]`})
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, depth, message, metadata, timestamp, created_at, updated_at) VALUES (?, ?, 0, ?, ?, ?, ?, ?)`,
			mid, tid, `{"id":"`+mid+`","role":"user","parts":[{"type":"text","text":"`+tag+` meet on 2031-07-03"}]}`, `{"sentAtTimeZone":"Asia/Shanghai"}`,
			"2031-01-01T00:00:00.000Z", "2031-01-01T00:00:00.000Z", "2031-01-01T00:00:00.000Z")
		c.post("/api/messages/"+esc(mid)+"/reactions", map[string]any{"emoji": "👍", "op": "add"}).Want(200)
		eventually(t, 30*time.Second, round+" time clues", func() bool {
			var parser string
			var n int
			db.QueryRow(`SELECT parser FROM time_clue_index_state WHERE message_id = ?`, mid).Scan(&parser)
			db.QueryRow(`SELECT count(*) FROM message_time_clues WHERE message_id = ? AND date = '2031-07-03'`, mid).Scan(&n)
			return parser == "model" && n == 1
		})
		if fresh && logPath != "" && round == "idle" {
			for _, needle := range []string{
				"[threads-g23] goal thread " + tid + ": goal_updated broadcast in Go",
				"[threads-g23] loop thread " + tid + ": loop_updated broadcast in Go",
				"[TimeClues] message " + mid + ": read in Go while Node is idle",
				"[threads-g23] context gauge of " + gid + " read in Go (Node idle)",
			} {
				if b, _ := os.ReadFile(logPath); !strings.Contains(string(b), needle) {
					t.Errorf("no %q in the server log", needle)
				}
			}
		}
	}
	ops("idle")
	if fresh && logPath != "" {
		g21NoNode(t, logPath, "goal, loop stop, time clues and the context gauge")
	}
	ctG22WakeNode(c)
	ops("woken")
	if a, b := string(mustJSON(gauges["idle"])), string(mustJSON(gauges["woken"])); a != b {
		t.Errorf("context gauge: idle %s, Node's %s", a, b)
	}
}
