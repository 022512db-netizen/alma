//go:build contract

package contract

import (
	"database/sql"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B30 (PLAN.md "B30 design"). With ALMA_GO_TURNS=1:
//   - a steer's message body goes to Go's registry with its id ("[genreg]
//     steer thread T: 1 queued, bodies in Go"), under a 1 MiB cap per queue;
//     the turn's steering take hands Node Go's bodies, which Node folds
//     against its own queue ("[SteerMirror] take thread T: N bodies from
//     Go, M from Node"; a mismatch is a DISAGREES and Node's are used);
//   - an idle notice row is written by Go (msgtree, one transaction with the
//     path append and an is_generating re-check), Node indexes and
//     broadcasts it ("[gen-b30] … Go wrote row", "[GoNotice] …"); a send
//     claimed while the write is open waits for it ("[genctl] send … waited").
// In the other modes none of these lines exist and the answers, rows and
// frames are the same (golden gen-b30, recorded in node mode).

// TestCtGenB30SteerBodies: a steer into a running turn is taken with the
// body Go's registry holds.
func TestCtGenB30SteerBodies(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	llm.On(tfStream("ct-b30-steer-in"), mockllm.Reply{Text: "steered"})
	llm.On(tfStream("ct-b30-steer-base"), mockllm.Reply{Text: "a slow answer that streams for a while", ChunkSize: 2, Delay: 60 * time.Millisecond})
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-b30-steer-base")
	r.waitAssistant(mark, tid)
	r.waitJSON(mark, tid, "text_append", "streamed text")
	from := b25LogLen(t)
	smark := tfSend(ws, "steer_generation", map[string]any{"threadId": tid, "model": model, "userMessage": tfUser("ct-b30-steer-in now"), "enabledMCPServerIds": []any{}})
	ws.waitFor(smark, 10*time.Second, "steering row", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "steering") == true
	})
	turnEvents(t, ws, mark, tid)
	tfIdle(t, c, tid)
	b27Lines(t, from, 1, "[genreg] steer thread "+tid+": 1 queued, bodies in Go")
	if g4bSteeringInGo() {
		// G4b: Go folds with the bodies it holds; Node's take does not run.
		b27Lines(t, from, 1, "[Steering] folded 1 steering message(s) into Go turn on thread "+tid, "(fold run by Go)")
	} else {
		b27Lines(t, from, 1, "[SteerMirror] take thread "+tid+": 1 bodies from Go, 0 from Node")
		b27Lines(t, from, 1, "[SteerMirror] take thread "+tid+": agrees")
	}
	b30SteerText(t, c, tid, "ct-b30-steer-in now")
	b28Clean(t)
}

// TestCtGenB30SteerOverCap: a steer whose body is above the cap reaches Go
// as an id only; the take uses Node's body (G4b: Go wrote the steer and
// keeps its own body).
func TestCtGenB30SteerOverCap(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	llm.On(tfStream("ct-b30-big-in"), mockllm.Reply{Text: "steered"})
	llm.On(tfStream("ct-b30-big-base"), mockllm.Reply{Text: "a slow answer that streams for a while", ChunkSize: 2, Delay: 60 * time.Millisecond})
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-b30-big-base")
	r.waitAssistant(mark, tid)
	r.waitJSON(mark, tid, "text_append", "streamed text")
	from := b25LogLen(t)
	big := strings.Repeat("x", 1<<20) + " ct-b30-big-in"
	smark := tfSend(ws, "steer_generation", map[string]any{"threadId": tid, "model": model, "userMessage": tfUser(big), "enabledMCPServerIds": []any{}})
	ws.waitFor(smark, 20*time.Second, "steering row", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "steering") == true
	})
	turnEvents(t, ws, mark, tid)
	tfIdle(t, c, tid)
	b27Lines(t, from, 1, "[genreg] steer thread "+tid+": 1 queued")
	if b24HasLog(t) {
		if k := b27Count(t, from, "[genreg] steer thread "+tid+": 1 queued, bodies in Go"); k > 0 {
			t.Errorf("thread %s: Go kept a body above the cap", tid)
		}
	}
	if g4bSteeringInGo() {
		// G4b: Go wrote the steer, so its body never crossed the mirror's
		// frame; Go keeps its own and folds it.
		b27Lines(t, from, 1, "[genreg] steer thread "+tid+": body of ", "adopted from Go's add")
		b27Lines(t, from, 1, "[Steering] folded 1 steering message(s) into Go turn on thread "+tid, "(fold run by Go)")
	} else {
		b27Lines(t, from, 1, "[SteerMirror] take thread "+tid+": 0 bodies from Go, 1 from Node")
	}
	b30SteerText(t, c, tid, big)
	b28Clean(t)
}

// b30SteerText: the steering row on the path carries the steer's text.
func b30SteerText(t *testing.T, c *ctClient, tid, text string) {
	t.Helper()
	ids, rows := tfRows(t, c, tid)
	for _, id := range ids {
		if dig(rows[id], "metadata", "steering") == true {
			if got := str(dig(rows[id], "message", "parts", 0, "text")); got != text {
				t.Fatalf("steering row text: %d bytes, want %d", len(got), len(text))
			}
			return
		}
	}
	t.Fatalf("thread %s: no steering row on the path", tid)
}

var b30RowID = regexp.MustCompile(`^(.+)--([0-9a-z]{8,})$`)

// b30Notice posts a notice and records the answer, the row as stored and
// the message_added frame.
func b30Notice(t *testing.T, r *b23Rec, db *sql.DB, what, tid, text string) string {
	t.Helper()
	mark := r.ws.mark()
	resp := r.c.post("/api/threads/"+esc(tid)+"/notify", map[string]any{"text": text}).Want(200)
	var out map[string]any
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		t.Fatal(err)
	}
	id := str(out["messageId"])
	m := b30RowID.FindStringSubmatch(id)
	if m == nil || m[1] != tid {
		t.Fatalf("notice row id %q: not %s--<generateId>", id, tid)
	}
	r.rowLabel(id)
	r.line(what + ": " + r.n.str(strings.TrimSpace(string(resp.Body))))
	var (
		thread, message, ts, created, updated string
		meta, parent, slot, ptc               sql.NullString
		depth                                 int64
	)
	err := db.QueryRow(`SELECT thread_id, message, timestamp, metadata, created_at, updated_at, parent_id, slot_id, depth, parent_tool_call_id FROM chat_messages WHERE id = ?`, id).
		Scan(&thread, &message, &ts, &meta, &created, &updated, &parent, &slot, &depth, &ptc)
	if err != nil {
		t.Fatalf("notice row %s: %v", id, err)
	}
	r.line("  row thread=" + r.n.str(thread) + " message=" + strconv.Quote(r.n.str(message)) + " metadata=" + b30Null(meta) +
		" parent=" + b30NullLabel(r, parent) + " slot=" + b30NullLabel(r, slot) + " depth=" + strconv.FormatInt(depth, 10) +
		" parentToolCallId=" + b30Null(ptc) + " times=" + r.n.str(ts+" "+created+" "+updated))
	var tmeta string
	if err := db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = ?`, tid).Scan(&tmeta); err != nil {
		t.Fatal(err)
	}
	var tm map[string]any
	_ = json.Unmarshal([]byte(tmeta), &tm)
	path, _ := tm["activePath"].([]any)
	var labels []string
	for _, p := range path {
		labels = append(labels, r.rowLabel(str(p)))
	}
	r.line("  activePath=[" + strings.Join(labels, " ") + "]")
	added := r.ws.waitFor(mark, 10*time.Second, "notice message_added", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "id") == id
	})
	r.line("  ws message_added " + r.n.str(string(mustJSON(added["data"]))))
	return id
}

// b30IndexedIdle waits, in TURNS mode, for Node's half of notice row id
// (threads-rt notice-added: index, then message_added) and reports whether Go
// ran it itself because the lazy Node child was idle (G23, noticeAdded) —
// then no threads-rt call was made. Otherwise Node's [GoNotice] line must be
// there; in the other modes neither line may be.
func b30IndexedIdle(t *testing.T, from int, tid, id string) bool {
	t.Helper()
	idle := "[gen-b30] thread " + tid + ": row " + id + " indexed and broadcast in Go (Node idle)"
	node := "[GoNotice] thread " + tid + ": row " + id + " indexed and broadcast"
	if !b24HasLog(t) || !b24Turns() {
		b27Lines(t, from, 1, node)
		b27Lines(t, from, 1, idle)
		return false
	}
	eventually(t, 15*time.Second, node+" (or Go's, Node idle)", func() bool {
		return b27Count(t, from, node)+b27Count(t, from, idle) >= 1
	})
	return b27Count(t, from, idle) > 0
}

func b30Null(v sql.NullString) string {
	if !v.Valid {
		return "null"
	}
	return strconv.Quote(v.String)
}

func b30NullLabel(r *b23Rec, v sql.NullString) string {
	if !v.Valid {
		return "null"
	}
	return r.rowLabel(v.String)
}

// TestCtGenB30Notice: the notice row on an empty thread and after a turn,
// with a text whose trim and JSON text matter (U+3000 and U+2028/2029 are
// JS whitespace; JSON.stringify leaves U+2028, <, > and & raw). Goldened
// (node mode); in TURNS mode the log proves Go wrote each row.
func TestCtGenB30Notice(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	db := ctDB(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	r.n.add(tid)
	from := b25LogLen(t)
	// route: POST /api/threads/:threadId/notify
	first := b30Notice(t, r, db, "notice on an empty thread", tid, "ct-b30 first notice")
	b27Lines(t, from, 1, "[gen-b30] notify thread "+tid+": Go wrote row "+first)
	if !b30IndexedIdle(t, from, tid, first) {
		// Lifecycle endgame F7: the notice-added call came on the bridge socket.
		lifecycleF7Check(t, from, "notice-added")
	}

	llm.On(tfStream("ct-b30-notice-turn"), mockllm.Reply{Text: "turn reply"})
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-b30-notice-turn")
	turnEvents(t, ws, mark, tid)
	tfIdle(t, c, tid)

	from = b25LogLen(t)
	text := "　  ct-b30 «notice» <b>&amp;</b> a b \"q\" \\ ✓ 😀 \t\n "
	second := b30Notice(t, r, db, "notice after a turn", tid, text)
	b27Lines(t, from, 1, "[gen-b30] notify thread "+tid+": Go wrote row "+second)
	b30IndexedIdle(t, from, tid, second)
	if b24HasLog(t) {
		if k := b27Count(t, from, "[GoBusy] notify thread "+tid); b24Turns() && k > 0 {
			t.Errorf("thread %s: Node wrote a notice in TURNS mode", tid)
		}
	}
	r.rows(tid)
	b28Clean(t)
	goldenCompare(t, "gen-b30.golden.txt", r.lines)
}

// TestCtGenB30WriteGate: a send claimed while Go's notice write is open
// (held by ALMA_CT_ROW_HOLD_MS in TURNS mode) waits for it: Node prepares
// the turn on a path that already ends with the notice, so the user row's
// parent is the notice row.
func TestCtGenB30WriteGate(t *testing.T) {
	c, llm, model, ws, _ := b28Setup(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	llm.On(tfStream("ct-b30-gate"), mockllm.Reply{Text: "gate reply"})
	from := b25LogLen(t)
	type answer struct {
		status int
		id     string
	}
	done := make(chan answer, 1)
	go func() {
		// route: POST /api/threads/:threadId/notify
		resp := c.post("/api/threads/"+esc(tid)+"/notify", map[string]any{"text": "ct-hold-notice gate"})
		var out map[string]any
		_ = json.Unmarshal(resp.Body, &out)
		done <- answer{resp.Status, str(out["messageId"])}
	}()
	var notice answer
	if b24HasLog(t) && b24Turns() {
		b27Lines(t, from, 1, "[gen-b30] notify thread "+tid+": test hold")
	} else {
		notice = <-done // no hold: the notice is written before the send
	}
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-b30-gate")
	turnEvents(t, ws, mark, tid)
	tfIdle(t, c, tid)
	if notice.id == "" {
		notice = <-done
	}
	if notice.status != 200 || notice.id == "" {
		t.Fatalf("notice: status %d id %q", notice.status, notice.id)
	}
	ids, rows := tfRows(t, c, tid)
	if len(ids) != 3 || ids[0] != notice.id {
		t.Fatalf("path %v: want notice, user, assistant", ids)
	}
	if role := dig(rows[ids[1]], "message", "role"); role != "user" {
		t.Fatalf("path %v: row 2 is %v", ids, role)
	}
	if p := str(dig(rows[ids[1]], "parentId")); p != notice.id {
		t.Fatalf("user row parent %q, want the notice %q", p, notice.id)
	}
	b27Lines(t, from, 1, "[genctl] send ", " on thread "+tid+": waited ", " for a Go write")
	b27Lines(t, from, 1, "[gen-b30] notify thread "+tid+": Go wrote row "+notice.id)
	if b24HasLog(t) {
		if k := b27Count(t, from, "[genreg] WARN thread "+tid); k > 0 {
			t.Errorf("thread %s: %d genreg WARN line(s)", tid, k)
		}
	}
	b28Clean(t)
}
