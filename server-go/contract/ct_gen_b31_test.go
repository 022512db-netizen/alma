//go:build contract

package contract

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B31 (PLAN.md "B31 design"). With ALMA_GO_TURNS=1:
//   - prepareTurn's registry set is a synchronous placeholder in Node; the
//     Go turn's stream starts only after Go acked the set ("[GenSet] prepare
//     thread T: gid G acked by Go"), and turn_run carries that gid ("[GenSet]
//     thread T: turn_run on acked gid G"). A read inside the window logs "set
//     pending ack" and Node's placeholder answers (never a lagging WARN); a
//     stop inside it supersedes the set ("superseded before Go's ack") and
//     the turn reaches Go already aborted, on no generation; the retry
//     shell's set is acked while its backoff runs ("[GenSet] retry …").
// In the other modes none of these lines exist and the turns behave the same.

// TestCtGenB31GenSet: a Go turn whose set Go holds streams once Go applied
// it; a stop while Go holds the set stops the turn.
func TestCtGenB31GenSet(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)

	// 1. The set is held, the turn waits for the ack and streams.
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	llm.On(tfStream("ct-b31-held"), mockllm.Reply{Text: "after the ack"})
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-b31-held ct-hold-gen-set")
	turnEvents(t, ws, mark, tid)
	tfIdle(t, c, tid)
	ids, rows := tfRows(t, c, tid)
	if len(ids) != 2 || !strings.Contains(string(mustJSON(rows[ids[1]])), "after the ack") {
		t.Fatalf("path %v: want user + assistant %q", ids, "after the ack")
	}
	b27Lines(t, from, 1, "[ct] gen set thread "+tid+" held ")
	b27Lines(t, from, 1, "[GenSet] prepare thread "+tid+": gid ", " acked by Go (frame ")
	b27Lines(t, from, 1, "[GenSet] thread "+tid+": turn_run on acked gid ")
	b27Lines(t, from, 1, "[GoTurn] thread "+tid+": turn ", " streams in Go")
	b31NoWarn(t, from, tid)

	// 2. A stop while Go holds the set: Node's placeholder answers the stop,
	// the set is superseded and the turn reaches Go aborted.
	t2 := str(ctThread(t, c, map[string]any{"model": model})["id"])
	llm.On(tfStream("ct-b31-stop"), mockllm.Reply{Text: "a slow answer the stop cuts off", ChunkSize: 2, Delay: 80 * time.Millisecond})
	from = b25LogLen(t)
	mark = generate(t, ws, t2, model, "ct-b31-stop ct-hold-gen-set")
	if b24HasLog(t) && b24Turns() {
		b27Lines(t, from, 1, "[ct] gen set thread "+t2+" held ")
	} else {
		r.waitJSON(mark, t2, "thread_generating", "generating")
	}
	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": t2})
	r.settleStopped(smark, t2)
	ids, rows = tfRows(t, c, t2)
	if len(ids) == 0 || dig(rows[ids[0]], "message", "role") != "user" {
		t.Fatalf("path %v: want the user row first", ids)
	}
	b27Lines(t, from, 1, "[GenMirror] stop thread "+t2+": set pending ack (frame ")
	b27Lines(t, from, 1, "[GenSet] prepare thread "+t2+": gid ", " superseded before Go's ack")
	b31NoWarn(t, from, t2)
	// The stopped turn still goes to Go, already aborted (as before B31: a
	// stop during prepare), on no generation.
	b27Lines(t, from, 1, "[GenSet] thread "+t2+": turn_run with no generation (stopped during prepare)")

	// 3. A retryable provider error: the retry shell's new set is acked by Go
	// while the backoff runs, and the retry answers.
	t3 := str(ctThread(t, c, map[string]any{"model": model})["id"])
	// Three 503s: the provider client's own retries (2) give up, and the
	// error reaches the turn's retry shell.
	for i := 0; i < 3; i++ {
		llm.Once(tfStream("ct-b31-retry"), mockllm.Reply{Status: 503, ErrorMessage: "ct-b31 overloaded"})
	}
	llm.On(tfStream("ct-b31-retry"), mockllm.Reply{Text: "retried answer"})
	from = b25LogLen(t)
	mark = generate(t, ws, t3, model, "ct-b31-retry")
	turnEvents(t, ws, mark, t3)
	tfIdle(t, c, t3)
	if _, rows := tfRows(t, c, t3); !strings.Contains(string(mustJSON(rows)), "retried answer") {
		t.Fatalf("thread %s: no retried answer in %s", t3, mustJSON(rows))
	}
	b27Lines(t, from, 1, "[GenSet] retry thread "+t3+": gid ", " acked by Go (frame ")
	b31NoWarn(t, from, t3)
	b28Clean(t)
}

// b31NoWarn: no generation-control warning for thread tid since from.
func b31NoWarn(t *testing.T, from int, tid string) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	for _, needle := range []string{"[GenSet] WARN ", "[genreg] WARN thread " + tid, "[GenMirror] stop thread " + tid + ": lagging", "[GenMirror] live check thread " + tid + ": lagging"} {
		if k := b27Count(t, from, needle); k > 0 {
			t.Errorf("thread %s: %d %q line(s)", tid, k, needle)
		}
	}
}

// TestCtGenB31BatchDelete: one batch delete over a held thread, an idle
// thread with rows in every per-thread table, a title match (its pattern's
// LIKE wildcards escaped), a thread whose is_generating is stale, a missing
// id, a duplicate and a non-string id. Goldened (node mode): the answer, the
// rows left in each table and the thread_deleted frames. In TURNS mode the
// log proves Go deleted the idle rows and Node ran the cleanup, and that the
// stale thread went to Node.
func TestCtGenB31BatchDelete(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	db := ctDB(t)
	held := str(ctThread(t, c, map[string]any{"model": model})["id"])
	idle := str(ctThread(t, c, map[string]any{"model": model})["id"])
	titled := str(ctThread(t, c, map[string]any{"model": model, "title": "ct-b31 50%_off\\ sale"})["id"])
	near := str(ctThread(t, c, map[string]any{"model": model, "title": "ct-b31 50XYoff\\ sale"})["id"])
	stale := str(ctThread(t, c, map[string]any{"model": model})["id"])
	labels := map[string]string{held: "held", idle: "idle", titled: "titled", near: "near", stale: "stale", "ct-b31-missing": "missing"}
	order := []string{held, idle, titled, near, stale}
	label := func(v any) string {
		var out []string
		list, _ := v.([]any)
		for _, x := range list {
			if l, ok := labels[str(x)]; ok {
				out = append(out, l)
			} else {
				out = append(out, "other")
			}
		}
		return b23v(out)
	}

	// The idle thread: a finished turn (rows, FTS), and a row in each table
	// deleteThread and deleteThreadDiffStatsCache clear.
	llm.On(tfStream("ct-b31-bd-idle"), mockllm.Reply{Text: "idle reply"})
	// route: WS /ws/threads
	mark := generate(t, ws, idle, model, "ct-b31-bd-idle")
	turnEvents(t, ws, mark, idle)
	tfIdle(t, c, idle)
	now := time.Now().UTC().Format(time.RFC3339)
	ctExec(t, db, `INSERT INTO reference_links (from_uri, to_uri, to_kind, thread_id, created_at) VALUES ('alma://ct-b31', 'alma://x', 'thread', ?, ?)`, idle, now)
	ctExec(t, db, `INSERT INTO reference_snippets (id, thread_id, text, text_hash, created_at) VALUES (?, ?, 'snip', 'h', ?)`, "ct-b31-snip-"+idle, idle, now)
	ctExec(t, db, `INSERT INTO turn_contexts (message_id, thread_id, memory, dynamic, created_at) VALUES (?, ?, '', '', ?)`, "ct-b31-tc-"+idle, idle, now)
	ctExec(t, db, `INSERT INTO thread_diff_stats_cache (id, thread_updated_at, created_at, updated_at) VALUES (?, ?, ?, ?)`, idle, now, now, now)
	// The stale thread: is_generating set, no generation anywhere.
	ctExec(t, db, `UPDATE chat_threads SET is_generating = 1 WHERE id = ?`, stale)
	// The held thread: a turn that keeps streaming.
	b24Held(t, r, llm, model, held, "ct-b31-bd-held")

	tables := []string{"chat_threads:id", "chat_messages:thread_id", "messages_fts:thread_id", "reference_links:thread_id", "reference_snippets:thread_id", "turn_contexts:thread_id", "thread_diff_stats_cache:id"}
	rowsLeft := func(what string) {
		for _, id := range order {
			var parts []string
			for _, tc := range tables {
				name, col, _ := strings.Cut(tc, ":")
				if id == held && name == "messages_fts" {
					// Mid-stream: Node indexes the partial assistant row as it
					// saves it, a Go-owned turn only at its end (pre-B31; PLAN.md
					// "B31 result"). Not what this test is about.
					continue
				}
				var n int
				if err := db.QueryRow(`SELECT COUNT(*) FROM `+name+` WHERE `+col+` = ?`, id).Scan(&n); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				parts = append(parts, name+"="+b23v(n))
			}
			r.line(what + " " + labels[id] + ": " + strings.Join(parts, " "))
		}
	}
	rowsLeft("before")

	from := b25LogLen(t)
	dmark := ws.mark()
	// route: POST /api/threads/batch-delete
	bd := c.post("/api/threads/batch-delete", map[string]any{
		"threadIds":    []any{held, idle, 42, "ct-b31-missing", stale, idle},
		"titlePattern": "  50%_off\\ ",
	}).Want(200).Obj()
	r.line("batch delete: deletedCount=" + b23v(bd["deletedCount"]) + " deleted=" + label(bd["deleted"]) + " skipped=" + label(bd["skipped"]))
	var frames []string
	eventually(t, 10*time.Second, "thread_deleted frames", func() bool {
		frames = frames[:0]
		for _, m := range ws.since(dmark) {
			if m["type"] == "thread_deleted" {
				if l, ok := labels[str(dig(m, "data", "id"))]; ok {
					frames = append(frames, l)
				}
			}
		}
		return len(frames) >= 3
	})
	r.line("thread_deleted frames: " + b23v(frames))
	rowsLeft("after")
	b29Status(r, "batch delete blank pattern", c.post("/api/threads/batch-delete", map[string]any{"titlePattern": "   "}).Want(400))
	nb := c.post("/api/threads/batch-delete", map[string]any{"threadIds": []any{"ct-b31-missing"}, "skipGenerating": 0}).Want(200).Obj()
	r.line("batch delete skipGenerating 0: deletedCount=" + b23v(nb["deletedCount"]) + " deleted=" + label(nb["deleted"]) + " skipped=" + label(nb["skipped"]))

	b27Lines(t, from, 1, "[gen-b31] batch delete thread "+held+": busy in Go (skipped)")
	b27Lines(t, from, 1, "[gen-b31] batch delete thread "+idle+": Go deleted")
	b27Lines(t, from, 1, "[GoDeleted] thread "+idle+": Node's cleanup ran")
	b27Lines(t, from, 1, "[gen-b31] batch delete thread "+titled+": Go deleted")
	b27Lines(t, from, 1, "[gen-b31] batch delete thread ct-b31-missing: not found (skipped)")
	b27Lines(t, from, 1, "[gen-b31] batch delete thread "+stale+": generating, Node deletes")
	b27Lines(t, from, 1, "[GoBusy] batch delete thread "+stale+": idle in Go")
	if b24HasLog(t) {
		for _, needle := range []string{"[GoDeleted] WARN", "[GoBusy] batch delete thread " + idle, "[GoBusy] batch delete thread " + titled} {
			if k := b27Count(t, from, needle); k > 0 {
				t.Errorf("%d %q line(s)", k, needle)
			}
		}
	}

	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": held})
	r.settleStopped(smark, held)
	b28Clean(t)
	goldenCompare(t, "gen-b31.golden.txt", r.lines)
}

// b31Times replaces Date.now() values (setAt, pausedAt) with "T".
var b31Times = regexp.MustCompile(`"(setAt|pausedAt)":[0-9]+`)

func b31Norm(s string) string { return b31Times.ReplaceAllString(strings.TrimSpace(s), `"$1":"T"`) }

// TestCtGenB31Goal: PUT goal on idle threads — create, pause, resume
// (paused null), edit, a long condition cut to 4000 units, one whose cut
// would split a surrogate pair, a goal already achieved, a goal that is not
// an object, a non-string condition, a missing thread — and a new goal that
// starts the opening turn. Goldened (node mode): the answers, the stored
// metadata and the goal_updated frames, with setAt/pausedAt normalized. In
// TURNS mode the log proves Go wrote each reproducible one and Node only
// broadcast and started the turn; the rest went to Node (B29).
func TestCtGenB31Goal(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	db := ctDB(t)
	tid := str(ctThread(t, c, map[string]any{})["id"])
	from := b25LogLen(t)
	put := func(what, id string, body map[string]any) {
		mark := ws.mark()
		// route: PUT /api/threads/:id/goal
		resp := c.put("/api/threads/"+esc(id)+"/goal", body)
		r.line(what + ": " + b23v(resp.Status) + " " + b31Norm(string(resp.Body)))
		if resp.Status != 200 {
			return
		}
		var frame map[string]any
		eventually(t, 10*time.Second, what+": goal_updated", func() bool {
			for _, m := range ws.since(mark) {
				if m["type"] == "goal_updated" && dig(m, "data", "threadId") == id {
					frame = m
					return true
				}
			}
			return false
		})
		r.line(what + " frame: " + b31Norm(b23v(dig(frame, "data", "goal"))))
		if what == "create with model" {
			return // the opening turn writes activePath ids: not stable
		}
		var meta string
		if err := db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = ?`, id).Scan(&meta); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		r.line(what + " metadata: " + b31Norm(meta))
	}
	put("create", tid, map[string]any{"condition": "  ct-b31 goal one  "})
	put("pause", tid, map[string]any{"condition": "ignored", "paused": true})
	put("resume", tid, map[string]any{"condition": "ignored", "paused": nil})
	put("edit", tid, map[string]any{"condition": "ct-b31 goal edited", "edit": true})
	put("edit long", tid, map[string]any{"condition": strings.Repeat("ab", 2100), "edit": true})
	put("restart", tid, map[string]any{"condition": "ct-b31 goal two", "edit": false})
	put("not a string", tid, map[string]any{"condition": 42})
	ctExec(t, db, `UPDATE chat_threads SET metadata = json_set(metadata, '$.goal.achievedAt', 1) WHERE id = ?`, tid)
	put("pause achieved", tid, map[string]any{"condition": "ct-b31 after achieved", "paused": true})
	ctExec(t, db, `UPDATE chat_threads SET metadata = json_set(metadata, '$.goal', 'x') WHERE id = ?`, tid)
	put("goal not an object", tid, map[string]any{"condition": "ct-b31 over a string goal"})
	put("blank", tid, map[string]any{"condition": "  "})
	put("missing thread", "ct-b31-no-thread", map[string]any{"condition": "c"})
	// Its own thread: Node stores the lone high surrogate, and every later
	// write on that metadata is Node's.
	st := str(ctThread(t, c, map[string]any{})["id"])
	put("split pair", st, map[string]any{"condition": strings.Repeat("a", 3999) + "😀 tail"})

	// A new goal on a thread with a model starts the opening turn.
	mt := str(ctThread(t, c, map[string]any{"model": model})["id"])
	llm.On(tfStream("ct-b31 goal start"), mockllm.Reply{Text: "goal reply", Hold: true})
	mark := ws.mark()
	put("create with model", mt, map[string]any{"condition": "ct-b31 goal start"})
	r.waitAssistant(mark, mt)
	r.waitAppend(mark, mt, "reply")
	c.del("/api/threads/" + esc(mt) + "/goal").Want(200)
	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": mt})
	r.settleStopped(smark, mt)
	tfIdle(t, c, mt)

	// tid: create, restart and pause-achieved (an achieved goal is not
	// active: a new one) are creates; pause, resume; edit, edit long.
	b27Lines(t, from, 3, "[gen-b31] goal thread "+tid+": Go wrote goal (create)")
	b27Lines(t, from, 2, "[gen-b31] goal thread "+tid+": Go wrote goal (pause)")
	b27Lines(t, from, 2, "[gen-b31] goal thread "+tid+": Go wrote goal (edit)")
	b27Lines(t, from, 1, "[gen-b31] goal thread "+mt+": Go wrote goal (create)")
	b27Lines(t, from, 1, "[GoGoal] thread "+mt+": goal_updated broadcast, opening turn started")
	b27Lines(t, from, 1, "[GoBusy] goal start thread "+mt+": idle in Go")
	// not a string, goal not an object, blank, the missing thread and the
	// split pair are B29's Node op.
	b27Lines(t, from, 3, "[gen-b29] goal thread "+tid+": idle in Go")
	b27Lines(t, from, 1, "[gen-b29] goal thread ct-b31-no-thread: idle in Go")
	b27Lines(t, from, 1, "[gen-b29] goal thread "+st+": idle in Go")
	if b24HasLog(t) && b24Turns() {
		if k := b27Count(t, from, "[gen-b31] goal thread "+tid+": Go wrote goal"); k != 7 {
			t.Errorf("%d goals written by Go on %s, want 7", k, tid)
		}
		if k := b27Count(t, from, "[gen-b29] goal thread "+tid+": idle in Go"); k != 3 {
			t.Errorf("%d goals Node wrote on %s, want 3", k, tid)
		}
		if k := b27Count(t, from, "[gen-b31] goal thread "+st); k != 0 {
			t.Errorf("Go wrote the split-pair goal")
		}
	}
	b28Clean(t)
	goldenCompare(t, "gen-b31-goal.golden.txt", r.lines)
}
