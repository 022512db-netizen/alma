//go:build contract

package contract

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B25 (PLAN.md "B25 design"): send, retry and edit. With ALMA_GO_TURNS=1 the
// new rows of a Go-bridged turn — the user row of a send or an edit, the
// assistant row of a retry, the first write of every reply — are written by
// Go's msgtree in ONE SQLite transaction (truncate, insert, append: CLAUDE.md
// rule 9); Node keeps the indexing and the broadcasts in the same order.
//
// The golden is recorded in node mode and must be byte-identical in node, go,
// go-proxy and TURNS. The server log proves who wrote each row: "[msgtree]
// thread T: <role> row R inserted in Go" lines exist only in TURNS mode, and
// there for every new row of a Go turn.

// b25Meta projects the thread's activePath and savedTails.
func (r *b23Rec) b25Meta(tid string) {
	th := r.c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	var ap []string
	list, _ := dig(th, "metadata", "activePath").([]any)
	for _, id := range list {
		ap = append(ap, r.rowLabel(str(id)))
	}
	r.line("  activePath=[" + strings.Join(ap, " ") + "]")
	st, _ := dig(th, "metadata", "savedTails").(map[string]any)
	for _, k := range sortedKeysBy(st, r) {
		var tail []string
		vs, _ := st[k].([]any)
		for _, v := range vs {
			tail = append(tail, r.rowLabel(str(v)))
		}
		r.line("  savedTails[" + r.rowLabel(k) + "]=[" + strings.Join(tail, " ") + "]")
	}
}

// sortedKeysBy orders savedTails keys by their labels (ids are random).
func sortedKeysBy(m map[string]any, r *b23Rec) []string {
	ks := sortedKeys(m)
	labels := map[string]string{}
	for _, k := range ks {
		labels[k] = r.rowLabel(k)
	}
	for i := 1; i < len(ks); i++ {
		for j := i; j > 0 && labels[ks[j]] < labels[ks[j-1]]; j-- {
			ks[j], ks[j-1] = ks[j-1], ks[j]
		}
	}
	return ks
}

// b25Wrote checks the server log for the rows Go wrote on thread tid since
// from: in TURNS mode every id in want ("role:id[:replaceAt]") has its line
// when the thread's turns are Go turns; in every other mode Go wrote none.
func b25Wrote(t *testing.T, from int, tid string, want ...string) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	prefix := "[msgtree] thread " + tid + ": "
	if !b24Turns() {
		if strings.Contains(b24Log(t), prefix) {
			t.Errorf("thread %s: a row was written in Go (mode %s)", tid, ctServer())
		}
		return
	}
	for _, w := range want {
		p := strings.SplitN(w, ":", 3)
		needle := prefix + p[0] + " row " + p[1] + " inserted in Go"
		if len(p) == 3 {
			needle += " (replace at " + p[2] + ")"
		}
		eventually(t, 10*time.Second, needle, func() bool {
			l := b24Log(t)
			return from <= len(l) && strings.Contains(l[from:], needle+"\n")
		})
	}
}

func b25LogLen(t *testing.T) int { return len(b24Log(t)) }

// b25Poller reads the thread over HTTP as fast as it can (another client
// switching to it) and, alternately, another thread (the switch away). Every
// read must show a whole path: ok decides which paths are legal.
type b25Poller struct {
	stop   chan struct{}
	wg     sync.WaitGroup
	reads  atomic.Int64
	mu     sync.Mutex
	errors []string
}

func b25Poll(tid, other string, ok func(ap, msgs []string) bool) *b25Poller {
	p := &b25Poller{stop: make(chan struct{})}
	hc := &http.Client{Timeout: 10 * time.Second}
	read := func(id string) (ap, msgs []string, err error) {
		resp, err := hc.Get(ctBase + "/api/threads/" + esc(id))
		if err != nil {
			return nil, nil, err
		}
		defer resp.Body.Close()
		var th map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&th); err != nil {
			return nil, nil, err
		}
		list, _ := dig(th, "metadata", "activePath").([]any)
		for _, x := range list {
			ap = append(ap, str(x))
		}
		ms, _ := th["messages"].([]any)
		for _, m := range ms {
			msgs = append(msgs, str(dig(m, "id")))
		}
		return ap, msgs, nil
	}
	for i := 0; i < 3; i++ {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			for {
				select {
				case <-p.stop:
					return
				default:
				}
				if other != "" {
					_, _, _ = read(other)
				}
				ap, msgs, err := read(tid)
				if err != nil {
					continue
				}
				p.reads.Add(1)
				if !ok(ap, msgs) {
					p.mu.Lock()
					p.errors = append(p.errors, "activePath="+strings.Join(ap, ",")+" messages="+strings.Join(msgs, ","))
					p.mu.Unlock()
				}
			}
		}()
	}
	return p
}

func (p *b25Poller) done(t *testing.T, what string) {
	t.Helper()
	close(p.stop)
	p.wg.Wait()
	if p.reads.Load() == 0 {
		t.Fatalf("%s: the poller read nothing", what)
	}
	if len(p.errors) > 0 {
		t.Fatalf("%s: %d of %d reads saw a midpoint, first: %s", what, len(p.errors), p.reads.Load(), p.errors[0])
	}
	t.Logf("%s: %d whole reads", what, p.reads.Load())
}

// b25Once keeps the first of each superseded-turn line from index from on:
// the superseded turn's late stopped write lands before or after the new
// turn's thread_generating true depending on timing, so the repeats of
// "message_updated X stopped" and "thread_generating true" are not recorded.
func (r *b23Rec) b25Once(from int) {
	seen := map[string]bool{}
	out := r.lines[:from]
	for _, l := range r.lines[from:] {
		if strings.HasSuffix(l, " stopped") || l == "  ws thread_generating true" {
			if seen[l] {
				continue
			}
			seen[l] = true
		}
		out = append(out, l)
	}
	r.lines = out
}

// b25Prefix reports whether a is a prefix of b.
func b25Prefix(a, b []string) bool { return len(a) <= len(b) && tfEq(a, b[:len(a)]) }

// TestCtGenB25SendRetryEdit records send, retry and edit (PLAN.md "B25 design").
func TestCtGenB25SendRetryEdit(t *testing.T) {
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
	turn := func(tid, tag string) (int, string, string) {
		mark := generate(t, ws, tid, model, tag)
		evs := turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)
		time.Sleep(300 * time.Millisecond)
		u, a := tfAdded(evs, "user"), tfAdded(evs, "assistant")
		if len(u) != 1 || len(a) != 1 {
			t.Fatalf("turn %q: users %v assistants %v; types %v", tag, u, a, evTypes(evs))
		}
		return mark, u[0], a[0]
	}

	// 1. Send: first turn, then a follow-up.
	llm.On(tfStream("ct-b25-first"), mockllm.Reply{Text: "first reply"})
	llm.On(tfStream("ct-b25-follow"), mockllm.Reply{Text: "follow reply"})
	sendTid := newThread()
	{
		from := b25LogLen(t)
		// route: WS /ws/threads
		mark, u, a := turn(sendTid, "ct-b25-first")
		r.line("send: first turn")
		r.project(mark, sendTid)
		r.rows(sendTid)
		r.b25Meta(sendTid)
		b25Wrote(t, from, sendTid, "user:"+u, "assistant:"+a)
	}
	{
		from := b25LogLen(t)
		mark, u, a := turn(sendTid, "ct-b25-follow")
		r.line("send: follow-up")
		r.project(mark, sendTid)
		r.rows(sendTid)
		r.b25Meta(sendTid)
		b25Wrote(t, from, sendTid, "user:"+u, "assistant:"+a)
	}

	// 2. Send during a live turn: the new user message is queued and folded
	// into the running turn as a steering row.
	{
		tid := newThread()
		llm.On(tfStream("ct-b25-live-next"), mockllm.Reply{Text: "next reply"})
		llm.On(tfStream("ct-b25-live-base"), mockllm.Reply{Text: "a slow answer that streams for a while", ChunkSize: 2, Delay: 60 * time.Millisecond})
		mark := generate(t, ws, tid, model, "ct-b25-live-base")
		r.waitAssistant(mark, tid)
		r.waitJSON(mark, tid, "text_append", "streamed text")
		nmark := generate(t, ws, tid, model, "ct-b25-live-next now")
		ws.waitFor(nmark, 10*time.Second, "steering row", func(m map[string]any) bool {
			return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "steering") == true
		})
		turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)
		time.Sleep(500 * time.Millisecond)
		r.line("send during a live turn")
		r.project(mark, tid)
		r.rows(tid)
		r.b25Meta(tid)
	}

	// 3. Send on the personal agent's main thread.
	{
		tid := ctPersonalMain(t, c)
		r.n.add(tid)
		llm.On(tfStream("ct-b25-personal"), mockllm.Reply{Text: "personal reply"})
		mark := generate(t, ws, tid, model, "ct-b25-personal")
		turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)
		time.Sleep(300 * time.Millisecond)
		r.line("send on the personal main thread")
		r.project(mark, tid)
		r.rows(tid)
		r.b25Meta(tid)
	}

	// 4. Retry an answer on an idle thread, while another client keeps
	// switching to the thread: every read shows [u a1] or [u a2], never [u].
	{
		tid := newThread()
		llm.Once(tfStream("ct-b25-retry"), mockllm.Reply{Text: "retry one"})
		llm.On(tfStream("ct-b25-retry"), mockllm.Reply{Text: "retry two", ChunkSize: 3, Delay: 20 * time.Millisecond})
		_, u, a1 := turn(tid, "ct-b25-retry")
		from := b25LogLen(t)
		poll := b25Poll(tid, sendTid, func(ap, msgs []string) bool {
			return len(ap) == 2 && ap[0] == u && tfEq(ap, msgs)
		})
		mark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "retryOfMessageId": a1, "enabledMCPServerIds": []any{}})
		evs := turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)
		poll.done(t, "retry")
		time.Sleep(300 * time.Millisecond)
		a2 := tfAdded(evs, "assistant")
		if len(a2) != 1 {
			t.Fatalf("retry: assistants %v", a2)
		}
		r.line("retry")
		r.project(mark, tid)
		r.rows(tid)
		r.b25Meta(tid)
		b25Wrote(t, from, tid, "assistant:"+a2[0]+":"+a1)
	}

	// 5. Edit the first user message of a two-turn thread while another
	// client polls: a read shows the old path, [nu] or [nu na] — never the
	// truncated, empty path.
	{
		tid := newThread()
		llm.On(tfStream("ct-b25-edit-one"), mockllm.Reply{Text: "one"})
		llm.On(tfStream("ct-b25-edit-two"), mockllm.Reply{Text: "two"})
		llm.On(tfStream("ct-b25-edit-new"), mockllm.Reply{Text: "edited reply"})
		_, u1, a1 := turn(tid, "ct-b25-edit-one")
		_, u2, a2 := turn(tid, "ct-b25-edit-two")
		old := []string{u1, a1, u2, a2}
		from := b25LogLen(t)
		poll := b25Poll(tid, sendTid, func(ap, msgs []string) bool {
			if !tfEq(ap, msgs) || len(ap) == 0 {
				return false
			}
			if ap[0] == u1 {
				return tfEq(ap, old)
			}
			return len(ap) <= 2
		})
		mark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "replaceMessageId": u1,
			"userMessage": tfUser("ct-b25-edit-new"), "enabledMCPServerIds": []any{}})
		evs := turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)
		poll.done(t, "edit")
		time.Sleep(300 * time.Millisecond)
		nu, na := tfAdded(evs, "user"), tfAdded(evs, "assistant")
		if len(nu) != 1 || len(na) != 1 {
			t.Fatalf("edit: users %v assistants %v", nu, na)
		}
		r.line("edit")
		r.project(mark, tid)
		r.rows(tid)
		r.b25Meta(tid)
		b25Wrote(t, from, tid, "user:"+nu[0]+":"+u1, "assistant:"+na[0])
	}

	// 6. Retry during a live turn (regenerate mid-turn): the running turn is
	// superseded and its live row replaced.
	{
		tid := newThread()
		llm.Once(tfStream("ct-b25-midretry"), mockllm.Reply{Text: "held reply", Hold: true})
		llm.On(tfStream("ct-b25-midretry"), mockllm.Reply{Text: "fresh reply"})
		mark := generate(t, ws, tid, model, "ct-b25-midretry")
		r.waitAssistant(mark, tid)
		r.waitAppend(mark, tid, "reply")
		rmark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "regenerate": true, "enabledMCPServerIds": []any{}})
		ws.waitFor(rmark, 60*time.Second, "superseding turn completed", func(m map[string]any) bool {
			return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
		})
		tfIdle(t, c, tid)
		time.Sleep(700 * time.Millisecond)
		r.line("retry during a live turn")
		from := len(r.lines)
		r.project(mark, tid)
		r.b25Once(from)
		r.rows(tid)
		r.b25Meta(tid)
	}

	// 7. A retry whose first attempt streams nothing. When that attempt had
	// written a provisional replacement row (Go turns write the first row
	// before any content), it is rolled back: message_deleted, then a
	// thread_updated whose path is the original one, and the row never comes
	// back. Node's own stream writes no row for an empty attempt, so the
	// rollback events are checked, not recorded; the outcome is recorded.
	{
		tid := newThread()
		llm.Once(tfStream("ct-b25-empty"), mockllm.Reply{Text: "kept reply"})
		_, u, a1 := turn(tid, "ct-b25-empty")
		llm.Once(tfStream("ct-b25-empty"), mockllm.Reply{})
		llm.On(tfStream("ct-b25-empty"), mockllm.Reply{Text: "second try"})
		mark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "retryOfMessageId": a1, "enabledMCPServerIds": []any{}})
		evs := turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)
		time.Sleep(300 * time.Millisecond)
		if del := indexOf(evs, 0, isType("message_deleted")); del >= 0 {
			gone := str(dig(evs[del], "data", "id"))
			upd := indexOf(evs, del, func(m map[string]any) bool { return m["type"] == "thread_updated" })
			if upd < 0 {
				t.Fatalf("empty retry: no thread_updated after message_deleted; types %v", evTypes(evs))
			}
			ap, _ := dig(evs[upd], "data", "metadata", "activePath").([]any)
			if !tfEq(t2Strs(ap), []string{u, a1}) {
				t.Fatalf("empty retry: thread_updated activePath %v, want the original [%s %s]", ap, u, a1)
			}
			if indexOf(evs, upd, func(m map[string]any) bool { return m["type"] == "message_added" && dig(m, "data", "id") == gone }) >= 0 {
				t.Fatalf("empty retry: the rolled-back row %s came back", gone)
			}
			t.Logf("empty retry: %s rolled back (message_deleted, then thread_updated with the original path)", gone)
		} else {
			t.Logf("empty retry: the empty attempt wrote no row")
		}
		var kept []map[string]any
		for _, m := range evs {
			if m["type"] != "message_deleted" {
				kept = append(kept, m)
			}
		}
		final := tfAdded(kept, "assistant")
		r.line("retry with an empty first attempt")
		r.line("  final assistant rows added=" + itoa(len(final)))
		r.rows(tid)
		r.b25Meta(tid)
	}

	goldenCompare(t, "gen-b25.golden.txt", r.lines)
}

// TestCtGenB25RetryRacesSwitch repeats retries back to back while three
// readers keep switching between the thread and another one: no read ever
// sees the truncated path (CLAUDE.md rule 9), in any mode.
func TestCtGenB25RetryRacesSwitch(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	other := str(ctThread(t, c, map[string]any{"model": model})["id"])
	llm.On(tfStream("ct-b25-race"), mockllm.Reply{Text: "race reply"})
	u, a, _ := tfTurn(t, ws, tid, model, "ct-b25-race")
	tfIdle(t, c, tid)
	var curA atomic.Value
	curA.Store(a)
	poll := b25Poll(tid, other, func(ap, msgs []string) bool {
		return len(ap) == 2 && ap[0] == u && tfEq(ap, msgs)
	})
	from := b25LogLen(t)
	for i := 0; i < 6; i++ {
		prev := curA.Load().(string)
		mark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "retryOfMessageId": prev, "enabledMCPServerIds": []any{}})
		evs := turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)
		as := tfAdded(evs, "assistant")
		if len(as) != 1 {
			t.Fatalf("retry %d: assistants %v", i, as)
		}
		b25Wrote(t, from, tid, "assistant:"+as[0]+":"+prev)
		curA.Store(as[0])
	}
	poll.done(t, "retries")
	if ap := t2ActivePath(t, c, tid); !tfEq(ap, []string{u, curA.Load().(string)}) {
		t.Fatalf("activePath %v", ap)
	}
	if all := tfAll(t, c, tid); len(all) != 8 {
		t.Fatalf("rows %v, want the user row and 7 versions", all)
	}
}
