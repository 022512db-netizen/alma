//go:build contract

package contract

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B26 (PLAN.md "B26 design"): with ALMA_GO_TURNS=1 Go claims the thread of
// every send before it forwards it (decision turn / fold / supersede); the
// claim keeps the thread busy until Node's handler ends it (claim_end), so a
// rollback or a version switch between the edit's user-row write and the
// turn's start is Node's, as on a busy thread. GET /api/threads/:id while a
// Go turn generates is served in Go.
//
// The goldens are recorded in node mode and must be byte-identical in node,
// go, go-proxy and TURNS. The server log proves who served each step: the
// "[genreg] … claimed by Go before prepare" and "claim … released" lines,
// the deferral lines and "GET while generating served in Go" exist only in
// TURNS mode.

var b26ClaimRe = regexp.MustCompile(`\[genreg\] thread ([^ ]+): claimed by Go before prepare \(claim (c\d+), decision (\w+)\)`)

// b26Claims checks, in TURNS mode, the claims Go took on thread tid since
// from and how each ended: want is "decision>outcome" in send order (outcome
// "served in Go" for a control Go served). In the other modes Go took none.
func b26Claims(t *testing.T, from int, tid string, want ...string) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	if !b24Turns() {
		if strings.Contains(b24Log(t), "[genreg] thread "+tid+": claimed by Go") {
			t.Errorf("thread %s: Go claimed a send (mode %s)", tid, ctServer())
		}
		return
	}
	var got []string
	ok := func() bool {
		l := b24Log(t)
		if from > len(l) {
			return false
		}
		l = l[from:]
		got = got[:0]
		for _, m := range b26ClaimRe.FindAllStringSubmatch(l, -1) {
			if m[1] != tid {
				continue
			}
			rel := regexp.MustCompile(`\[genreg\] thread ` + regexp.QuoteMeta(tid) + `: claim ` + m[2] + ` released \(outcome ([^)]+)\)`).FindStringSubmatch(l)
			if rel == nil {
				return false
			}
			got = append(got, m[3]+">"+rel[1])
		}
		return strings.Join(got, ",") == strings.Join(want, ",")
	}
	deadline := time.Now().Add(15 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("thread %s: claims %v, want %v", tid, got, want)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if strings.Contains(b24Log(t), "[GoTurn] thread "+tid+": Go decided") && strings.Contains(b24Log(t), "but Node did") {
		for _, l := range strings.Split(b24Log(t), "\n") {
			if strings.Contains(l, "[GoTurn] thread "+tid+": Go decided") && strings.Contains(l, "but Node did") {
				t.Errorf("Go's decision disagreed with Node: %s", l)
			}
		}
	}
}

// b26At is the index of needle in the log after from (-1 when absent).
func b26At(l string, from int, needle string) int {
	if from > len(l) {
		return -1
	}
	i := strings.Index(l[from:], needle)
	if i < 0 {
		return -1
	}
	return from + i
}

// b26Main makes a personal main thread with the model (the side reply asks
// the main conversation's model).
func b26Main(t *testing.T, c *ctClient, model string) string {
	t.Helper()
	ctPersonalSettings(t, c, map[string]any{"proactive": false})
	id := str(ctThread(t, c, map[string]any{"model": model})["id"])
	if ov := c.put("/api/personal/main", map[string]any{"threadId": id}).Want(200).Obj(); ov["threadId"] != id {
		t.Fatalf("PUT /api/personal/main: threadId = %v, want %s", ov["threadId"], id)
	}
	return id
}

// TestCtGenB26Send records the sends Go now decides before prepare (PLAN.md
// "B26 design"): a first turn, a follow-up, two messages folded into a live
// turn (their steering rows in send order), an edit during a live turn (the
// turn superseded) and a message to the busy personal main thread (a fork).
func TestCtGenB26Send(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	newThread := func() string {
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		r.n.add(tid)
		return tid
	}

	// 1. First turn and a follow-up: each a claim decided "turn".
	llm.On(tfStream("ct-b26-first"), mockllm.Reply{Text: "first reply"})
	llm.On(tfStream("ct-b26-follow"), mockllm.Reply{Text: "follow reply"})
	{
		tid := newThread()
		from := b25LogLen(t)
		// route: WS /ws/threads
		mark := generate(t, ws, tid, model, "ct-b26-first")
		turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)
		time.Sleep(300 * time.Millisecond)
		r.line("send: first turn")
		r.project(mark, tid)
		r.rows(tid)
		r.b25Meta(tid)
		mark = generate(t, ws, tid, model, "ct-b26-follow")
		turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)
		time.Sleep(300 * time.Millisecond)
		r.line("send: follow-up")
		r.project(mark, tid)
		r.rows(tid)
		r.b25Meta(tid)
		b26Claims(t, from, tid, "turn>turn", "turn>turn")
	}

	// 2. Two messages during a live turn: both folded, their steering rows
	// in the order they were sent.
	{
		tid := newThread()
		llm.On(tfStream("ct-b26-steer"), mockllm.Reply{Text: "steered reply"})
		llm.On(tfStream("ct-b26-fold-base"), mockllm.Reply{Text: "a slow answer that streams for a while", ChunkSize: 2, Delay: 60 * time.Millisecond})
		mark := generate(t, ws, tid, model, "ct-b26-fold-base")
		r.waitAssistant(mark, tid)
		r.waitJSON(mark, tid, "text_append", "streamed text")
		from := b25LogLen(t)
		generate(t, ws, tid, model, "ct-b26-steer one")
		generate(t, ws, tid, model, "ct-b26-steer two")
		var steers []string
		for _, want := range []string{"ct-b26-steer one", "ct-b26-steer two"} {
			m := ws.waitFor(mark, 10*time.Second, "steering row "+want, func(m map[string]any) bool {
				return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "steering") == true &&
					strings.Contains(string(mustJSON(dig(m, "data", "message"))), want)
			})
			steers = append(steers, str(dig(m, "data", "id")))
		}
		turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)
		time.Sleep(500 * time.Millisecond)
		ids, _ := tfRows(t, c, tid)
		if i, j := indexOfStr(ids, steers[0]), indexOfStr(ids, steers[1]); i < 0 || j < 0 || i > j {
			t.Fatalf("steering rows %v out of send order in %v", steers, ids)
		}
		r.line("send twice during a live turn")
		r.project(mark, tid)
		r.rows(tid)
		r.b25Meta(tid)
		b26Claims(t, from, tid, "fold>served in Go", "fold>served in Go")
	}

	// 3. An edit of the live turn's message: the turn is superseded, the
	// edit's turn replaces it.
	{
		tid := newThread()
		llm.On(tfStream("ct-b26-sup-held"), mockllm.Reply{Text: "held reply", Hold: true})
		llm.On(tfStream("ct-b26-sup-edit"), mockllm.Reply{Text: "edited reply"})
		mark := generate(t, ws, tid, model, "ct-b26-sup-held")
		r.waitAssistant(mark, tid)
		r.waitAppend(mark, tid, "reply")
		u := tfAll(t, c, tid)[0]
		from := b25LogLen(t)
		emark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "replaceMessageId": u,
			"userMessage": tfUser("ct-b26-sup-edit"), "enabledMCPServerIds": []any{}})
		ws.waitFor(emark, 60*time.Second, "superseding turn completed", func(m map[string]any) bool {
			return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
		})
		tfIdle(t, c, tid)
		time.Sleep(700 * time.Millisecond)
		r.line("edit during a live turn")
		r.rows(tid)
		r.b25Meta(tid)
		b26Claims(t, from, tid, "supersede>supersede")
	}

	// 4. A message to the personal main thread while it is busy: a fork
	// (its own steering row, answered on the side), the turn untouched.
	{
		tid := b26Main(t, c, model)
		r.n.add(tid)
		llm.On(tfStream("ct-b26-main-held"), mockllm.Reply{Text: "held reply", Hold: true})
		llm.On(func(q *mockllm.Request) bool { return bytes.Contains(q.Body, []byte("ct-b26-fork")) }, mockllm.Reply{Text: "CHAT side answer"})
		mark := generate(t, ws, tid, model, "ct-b26-main-held")
		r.waitAssistant(mark, tid)
		r.waitAppend(mark, tid, "reply")
		from := b25LogLen(t)
		generate(t, ws, tid, model, "ct-b26-fork question")
		fork := ws.waitFor(mark, 10*time.Second, "fork row", func(m map[string]any) bool {
			return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "message", "role") == "user" &&
				dig(m, "data", "metadata", "personalBusy") == true
		})
		ws.waitFor(mark, 30*time.Second, "side answer", func(m map[string]any) bool {
			return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "message", "role") == "assistant" &&
				strings.Contains(string(mustJSON(dig(m, "data", "message"))), "side answer")
		})
		if !b24Generating(t, c, tid) {
			t.Fatal("the fork stopped the main thread's turn")
		}
		smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
		r.settleStopped(smark, tid)
		r.line("send to the busy personal main thread")
		r.line("  fork row " + r.rowLabel(str(dig(fork, "data", "id"))) + " steering=" + b23v(dig(fork, "data", "metadata", "steering")) +
			" personalBusy=" + b23v(dig(fork, "data", "metadata", "personalBusy")))
		r.rows(tid)
		r.b25Meta(tid)
		b26Claims(t, from, tid, "fold>fork")
	}

	goldenCompare(t, "gen-b26.golden.txt", r.lines)
}

func indexOfStr(xs []string, x string) int {
	for i, v := range xs {
		if v == x {
			return i
		}
	}
	return -1
}

// TestCtGenB26EditWindow: an edit's replacement user row is written, and
// while its turn has not started yet (TURNS: Go holds the row_inserted
// answer, ALMA_CT_ROW_HOLD_MS) a files-only rollback and a version switch
// arrive. Both are Node's, exactly as on a busy thread; the edit's turn then
// runs normally and the thread ends on the edit's path in every mode.
func TestCtGenB26EditWindow(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wsp := ctWorkspace(t, c, dir)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	llm.On(tfStream("ct-b26-win"), mockllm.Reply{Text: "window reply"})
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": str(wsp["id"])})["id"])
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	r.n.add(tid)
	u1, a1, _ := tfTurn(t, ws, tid, model, "ct-b26-win one")
	u2, _, _ := tfTurn(t, ws, tid, model, "ct-b26-win two")
	tfIdle(t, c, tid)
	before := map[string]bool{}
	for _, id := range tfAll(t, c, tid) {
		before[id] = true
	}

	from := b25LogLen(t)
	mark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "replaceMessageId": u2,
		"userMessage": tfUser("ct-b26-win edit ct-hold-user-row"), "enabledMCPServerIds": []any{}})
	var nu string
	eventually(t, 15*time.Second, "the edit's user row", func() bool {
		for _, id := range tfAll(t, c, tid) {
			if !before[id] {
				nu = id
				return true
			}
		}
		return false
	})
	// route: POST /api/messages/:messageId/rollback
	rb := c.post("/api/messages/"+esc(u1)+"/rollback", map[string]any{"mode": "files-only"})
	// route: POST /api/messages/:messageId/switch-version
	sw := c.post("/api/messages/"+esc(a1)+"/switch-version", map[string]any{"direction": "next"})
	evs := turnEvents(t, ws, mark, tid)
	tfIdle(t, c, tid)
	time.Sleep(300 * time.Millisecond)
	if as := tfAdded(evs, "assistant"); len(as) != 1 {
		t.Fatalf("edit: assistants %v; types %v", as, evTypes(evs))
	}
	r.line("edit window")
	r.line("  rollback files-only " + itoa(rb.Status))
	r.line("  switch-version " + itoa(sw.Status))
	r.rows(tid)
	b26WindowMeta(r, tid, a1, nu)
	if ap := t2ActivePath(t, c, tid); len(ap) != 4 || ap[2] != nu {
		t.Fatalf("activePath %v, want the edit's row %s third", ap, nu)
	}

	if b24HasLog(t) {
		l := b24Log(t)
		rbLine := "[threads-http] thread " + tid + ": rollback deferred to Node (generation running)"
		swLine := "[threads-http] thread " + tid + ": switch-version deferred to Node (generation running)"
		if b24Turns() {
			hold := b26At(l, from, "[msgtree] thread "+tid+": test hold ")
			m := b26ClaimRe.FindStringSubmatch(l[from:])
			if hold < 0 || m == nil || m[1] != tid {
				t.Fatalf("TURNS: no held user row / claim for %s", tid)
			}
			rel := b26At(l, from, "[genreg] thread "+tid+": claim "+m[2]+" released")
			at, st := b26At(l, from, rbLine), b26At(l, from, swLine)
			if at < 0 || st < 0 || rel < 0 || !(hold < at && at < rel && hold < st && st < rel) {
				t.Fatalf("TURNS: rollback/switch not deferred inside the edit window (hold %d, rollback %d, switch %d, release %d)", hold, at, st, rel)
			}
			t.Logf("edit window: rollback and switch-version deferred to Node while claim %s held the thread", m[2])
		} else if strings.Contains(l, rbLine) || strings.Contains(l, swLine) {
			t.Errorf("mode %s: a deferral line for %s", ctServer(), tid)
		}
	}
	b26Claims(t, from, tid, "turn>turn")
	goldenCompare(t, "gen-b26-window.golden.txt", r.lines)
}

// b26WindowMeta is b25Meta for the edit window: the switch-version on a1
// saves a1's tail as it is at that moment (Node has no busy check there), so
// in TURNS (the switch lands inside the held window) the tail is the edit's
// user row alone and otherwise the edit's whole turn. Only its first row,
// the edit's row in every mode, goes in the golden.
func b26WindowMeta(r *b23Rec, tid, a1, nu string) {
	th := r.c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	var ap []string
	list, _ := dig(th, "metadata", "activePath").([]any)
	for _, id := range list {
		ap = append(ap, r.rowLabel(str(id)))
	}
	r.line("  activePath=[" + strings.Join(ap, " ") + "]")
	st, _ := dig(th, "metadata", "savedTails").(map[string]any)
	for _, k := range sortedKeysBy(st, r) {
		vs, _ := st[k].([]any)
		if k == a1 {
			if len(vs) == 0 || str(vs[0]) != nu {
				r.t.Fatalf("savedTails[a1] = %v, want the edit's row %s first", vs, nu)
			}
			r.line("  savedTails[" + r.rowLabel(k) + "] starts with " + r.rowLabel(nu))
			continue
		}
		var tail []string
		for _, v := range vs {
			tail = append(tail, r.rowLabel(str(v)))
		}
		r.line("  savedTails[" + r.rowLabel(k) + "]=[" + strings.Join(tail, " ") + "]")
	}
}

// TestCtGenB26GetWhileGenerating: GET /api/threads/:id while a turn holds
// its stream open. TURNS: Go serves it (the turn is a Go turn), and the
// contract run's shadow read finds Node's answer identical.
func TestCtGenB26GetWhileGenerating(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	llm.On(tfStream("ct-b26-get one"), mockllm.Reply{Text: "one reply"})
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	r.n.add(tid)
	tfTurn(t, ws, tid, model, "ct-b26-get one")
	tfIdle(t, c, tid)
	from := b25LogLen(t)
	b24Held(t, r, llm, model, tid, "ct-b26-get held")
	// The row's text reaches the database in throttled writes.
	eventually(t, 15*time.Second, "held reply stored", func() bool {
		ids, rows := tfRows(t, c, tid)
		return len(ids) == 4 && assistantText(rows[ids[3]]) == "held reply"
	})
	// route: GET /api/threads/:id
	th := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	r.line("GET while generating")
	r.line("  isGenerating=" + b23v(th["isGenerating"]) + " messages=" + itoa(len(th["messages"].([]any))))
	r.rows(tid)
	r.b25Meta(tid)
	if b24HasLog(t) {
		served := "[threads-http] thread " + tid + ": GET while generating served in Go"
		if b24Turns() {
			eventually(t, 15*time.Second, "GET served in Go and identical to Node", func() bool {
				l := b24Log(t)
				return b26At(l, from, served) >= 0 && b26At(l, from, "[threads-http] thread "+tid+": GET while generating identical to Node") >= 0
			})
			if b26At(b24Log(t), from, "[threads-http] thread "+tid+": GET while generating differs") >= 0 {
				t.Errorf("a GET while generating differed from Node's")
			}
		} else if strings.Contains(b24Log(t), served) {
			t.Errorf("mode %s: GET while generating served in Go", ctServer())
		}
	}
	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
	r.settleStopped(smark, tid)
	r.line("after the stop")
	r.rows(tid)
	goldenCompare(t, "gen-b26-get.golden.txt", r.lines)
}
