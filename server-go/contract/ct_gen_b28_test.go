//go:build contract

package contract

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B28 (PLAN.md "B28 design"): with ALMA_GO_TURNS=1 Go's registry state
// (running generations, their ids, claims, steering queues) reaches Node as
// genreg frames, and Node's stop/close/busy decisions for a thread Go is in
// read it. The log proves each read: "[GenMirror] <site> thread T: agrees
// (go … , node …)" is written by Node from Go's frame, and
// "[SteerMirror] …" compares Go's steering queue with Node's. In the other
// modes none of these lines exist.

// b28Setup is the common start: a client, a mock LLM, a model, a socket.
func b28Setup(t *testing.T) (*ctClient, *mockllm.Server, string, *ctWS, *b23Rec) {
	t.Helper()
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	return c, llm, model, ws, &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
}

// b28Read waits, in TURNS mode, for Node's mirror read at site for thread tid
// after from, agreeing with Go, whose detail contains want ("" = any); in the
// other modes it checks there is none.
//
// B31: contract.sh runs the sampler as in production (ALMA_GEN_MIRROR_TRACE):
// a read is either compared ("agrees") or answered by Go alone
// ("unchecked", its detail ending ", node not compared"), and either proves
// Go answered.
func b28Read(t *testing.T, from int, site, tid, want string) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	count := func(from int) int {
		n := 0
		for _, verdict := range []string{"agrees", "unchecked"} {
			needles := []string{"[GenMirror] " + site + " thread " + tid + ": " + verdict}
			w := want
			if i := strings.Index(w, ", node "); verdict == "unchecked" && i >= 0 {
				w = w[:i] + ", node not compared"
			}
			if w != "" {
				needles = append(needles, w)
			}
			n += b27Count(t, from, needles...)
		}
		return n
	}
	if !b24Turns() {
		if got := count(0); got > 0 {
			t.Errorf("mode %s: %d %s read line(s)", ctServer(), got, site)
		}
		return
	}
	eventually(t, 15*time.Second, "[GenMirror] "+site+" thread "+tid+" "+want, func() bool { return count(from) >= 1 })
}

// b28Clean: no mirror compare disagreed in TURNS mode; no mirror line at all
// in the other modes.
func b28Clean(t *testing.T) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	l := b24Log(t)
	if !b24Turns() {
		for _, s := range []string{"[GenMirror]", "[SteerMirror]", "[genreg] steer"} {
			if strings.Contains(l, s) {
				t.Errorf("mode %s: a %s line", ctServer(), s)
			}
		}
		return
	}
	for _, line := range strings.Split(l, "\n") {
		if strings.Contains(line, "Mirror]") && strings.Contains(line, "DISAGREES") {
			t.Errorf("TURNS: %s", line)
		}
	}
}

// TestCtGenB28Close: a user stop of a Go turn. Go serves it and Node's
// closeGenerationContext (tool-context/close) takes "is a generation
// registered" from Go's registry: running, with the generation id of Node's
// controller.
func TestCtGenB28Close(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	// route: WS /ws/threads
	b24Held(t, r, llm, model, tid, "ct-b28-close")
	var turn string
	if b24Turns() {
		turn = b24GoTurn(t, tid)
	}
	from := b25LogLen(t)
	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
	r.settleStopped(smark, tid)
	b24Served(t, from, tid, "stop", true)
	b28Read(t, from, "close", tid, "go running gid ")
	b24StoppedRow(t, c, tid)
	if turn != "" {
		b24TurnEnded(t, turn)
	}
	b28Clean(t)
}

// TestCtGenB28Stop: a stop sent while Go's claim holds a send's thread (the
// user row held, the turn not registered yet). Go forwards it (no Go turn to
// serve it on); Node's stopGeneration reads Go's registry — idle, one claim —
// and takes the reset path; the send's turn then runs to its end.
func TestCtGenB28Stop(t *testing.T) {
	c, llm, model, ws, _ := b28Setup(t)
	llm.On(tfStream("ct-b28-stop"), mockllm.Reply{Text: "stop window reply"})
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-b28-stop ct-hold-user-row")
	if b24Turns() {
		eventually(t, 15*time.Second, "held user row", func() bool {
			return b27Count(t, from, "[msgtree] thread "+tid+": test hold ") > 0
		})
	}
	tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
	b28Read(t, from, "stop", tid, "go idle, 1 claim(s), node idle")
	if b24Turns() {
		ws.waitFor(mark, 30*time.Second, "generation_completed", func(m map[string]any) bool {
			return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
		})
		b27Lines(t, from, 1, "[Stop] No active generation for thread "+tid)
	}
	tfIdle(t, c, tid)
	b28Clean(t)
}

// TestCtGenB28CronStop: a cron's stop (expectedCronGeneration) for a thread a
// user's Go turn holds. Go forwards it (cron stops are Node's); Node's owner
// check reads the generation from Go's registry, finds it is not the cron's
// and leaves the turn running; the user's own stop then ends it.
func TestCtGenB28CronStop(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	// route: WS /ws/threads
	b24Held(t, r, llm, model, tid, "ct-b28-cron-stop")
	var turn string
	if b24Turns() {
		turn = b24GoTurn(t, tid)
	}
	from := b25LogLen(t)
	tfSend(ws, "stop_generation", map[string]any{"threadId": tid, "expectedCronGeneration": map[string]any{"cronRunId": "run-x", "cronAttemptId": "attempt-x"}})
	b28Read(t, from, "cron stop", tid, "go running gid ")
	time.Sleep(500 * time.Millisecond)
	if !b24Generating(t, c, tid) {
		t.Fatal("a cron stop for another generation stopped the user's turn")
	}
	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
	r.settleStopped(smark, tid)
	b24StoppedRow(t, c, tid)
	if turn != "" {
		b24TurnEnded(t, turn)
	}
	b28Clean(t)
}

// TestCtGenB28LiveCheck: a message sent while a Go turn streams folds into
// it (Go serves the steer); Node's isGenerationActuallyLive, which gates the
// fold, reads the generation from Go's registry. The steer is answered in
// the same turn and the queues of Go and Node agree at the take.
func TestCtGenB28LiveCheck(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	llm.On(tfStream("ct-b28-live-in"), mockllm.Reply{Text: "steered"})
	llm.On(tfStream("ct-b28-live-base"), mockllm.Reply{Text: "a slow answer that streams for a while", ChunkSize: 2, Delay: 60 * time.Millisecond})
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-b28-live-base")
	r.waitAssistant(mark, tid)
	r.waitJSON(mark, tid, "text_append", "streamed text")
	var turn string
	if b24Turns() {
		turn = b24GoTurn(t, tid)
	}
	from := b25LogLen(t)
	smark := tfSend(ws, "steer_generation", map[string]any{"threadId": tid, "model": model, "userMessage": tfUser("ct-b28-live-in now"), "enabledMCPServerIds": []any{}})
	ws.waitFor(smark, 10*time.Second, "steering row", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "steering") == true
	})
	turnEvents(t, ws, mark, tid)
	tfIdle(t, c, tid)
	b24Served(t, from, tid, "steer", true)
	if g4bSteeringInGo() {
		// G4b: Go serves the add itself (its runner says the turn is live),
		// and the fold runs in Go; Node's live check, take and mirror
		// compare do not run.
		b27Lines(t, from, 1, "[genctl] thread "+tid+": steer of go turn ", "served in Go (row and queue)")
		b27Lines(t, from, 1, "[Steering] folded 1 steering message(s) into Go turn on thread "+tid, "(fold run by Go)")
	} else {
		b28Read(t, from, "live check", tid, "go running gid ")
		b27Lines(t, from, 1, "[SteerMirror] take thread "+tid+": agrees")
	}
	if turn != "" {
		b24TurnEnded(t, turn)
	}
	b28Clean(t)
}

// b28GenRe matches settleTurnEnd's safety-net read: the turn's generation
// id, then Go's.
var b28GenRe = regexp.MustCompile(`\[GenMirror\] safety net gen (\d+) thread ([^ ]+): (?:agrees|unchecked) \(go (?:running gid (\d+)|idle)`)

// TestCtGenB28TakenOver: a retry of a running Go turn supersedes it (Go
// executes the supersede); when the superseded turn settles, Node's
// threadTakenOverByAnotherGeneration reads the generation from Go's registry
// — another id than the superseded turn's, so it starts no follow-up and
// leaves the new turn's state alone (the safety net's read, which every turn
// end makes). The new turn's own end finds no generation.
func TestCtGenB28TakenOver(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	llm.Once(tfStream("ct-b28-taken"), mockllm.Reply{Text: "held reply", Hold: true})
	llm.On(tfStream("ct-b28-taken"), mockllm.Reply{Text: "retry reply"})
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-b28-taken")
	a := r.waitAssistant(mark, tid)
	r.waitAppend(mark, tid, "reply")
	var turn string
	if b24Turns() {
		turn = b24GoTurn(t, tid)
	}
	from := b25LogLen(t)
	emark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "enabledMCPServerIds": []any{}, "retryOfMessageId": a})
	ws.waitFor(emark, 60*time.Second, "superseding turn completed", func(m map[string]any) bool {
		return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
	})
	b27NoBareFalse(t, ws, emark, tid)
	tfIdle(t, c, tid)
	if turn != "" {
		b24TurnEnded(t, turn)
	}
	if b24HasLog(t) && b24Turns() {
		var got []string
		eventually(t, 15*time.Second, "two safety-net reads", func() bool {
			got = got[:0]
			l := b24Log(t)
			for _, m := range b28GenRe.FindAllStringSubmatch(l[from:], -1) {
				if m[2] == tid {
					got = append(got, m[1]+">"+m[3])
				}
			}
			return len(got) >= 2
		})
		// The superseded turn (first) sees another generation; the new
		// turn sees its own or none.
		old := strings.SplitN(got[0], ">", 2)
		if old[1] == "" || old[1] == old[0] {
			t.Fatalf("superseded turn's read %q: Go did not name another generation (reads %v)", got[0], got)
		}
		nw := strings.SplitN(got[len(got)-1], ">", 2)
		if nw[1] != "" && nw[1] != nw[0] {
			t.Fatalf("new turn's read %q: taken over? (reads %v)", got[len(got)-1], got)
		}
	}
	if n := b27Count(t, from, "follow-up turn for thread "+tid); n != 0 {
		t.Fatalf("%d follow-up turn(s) after a supersede", n)
	}
	b28Clean(t)
}

// TestCtGenB28SafetyNet: a Go turn's end. Node's settleTurnEnd waits for Go
// to ack the turn's registry delete, then its safety net reads Go's registry:
// no generation holds the thread, so a thread still marked generating would
// be reset here (it is not: finalize reset it), and the turn-end steering
// check compares Go's queue with Node's.
func TestCtGenB28SafetyNet(t *testing.T) {
	c, llm, model, ws, _ := b28Setup(t)
	llm.On(tfStream("ct-b28-safety"), mockllm.Reply{Text: "safety reply"})
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-b28-safety")
	ws.waitFor(mark, 30*time.Second, "generation_completed", func(m map[string]any) bool {
		return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
	})
	tfIdle(t, c, tid)
	if b24HasLog(t) && b24Turns() {
		eventually(t, 15*time.Second, "safety net read, go idle", func() bool {
			return b27Count(t, from, "[GenMirror] safety net gen ", " thread "+tid+": agrees (go idle")+
				b27Count(t, from, "[GenMirror] safety net gen ", " thread "+tid+": unchecked (go idle") > 0
		})
	}
	b27Lines(t, from, 1, "[SteerMirror] turn end thread "+tid+": agrees (go [], node [])")
	if n := b27Count(t, from, "[Safety] Thread "+tid); n != 0 {
		t.Fatalf("the safety net reset thread %s", tid)
	}
	// Lifecycle slice D5: Go settled the turn's end; Node's reads agreed.
	if lifecycleD5InGo() {
		b27Lines(t, from, 1, "[turn-finish] thread "+tid+": turn end settled by Go")
		if n := b27Count(t, from, "[turn-finish] thread "+tid+": Node's turn-end reads differ"); n != 0 {
			t.Fatalf("thread %s: Node's turn-end reads differ from Go's", tid)
		}
	}
	b28Clean(t)
}

// TestCtGenB28Busy: callers that must not race a turn (an `alma thread
// notify`, a batch delete that skips generating threads) during Go's claim
// window — the send's user row held, its turn not registered yet. Node's
// activeGenerations has nothing for the thread; Node's busy check reads Go's
// registry (idle, one claim) and refuses: the notice is a 409, the delete
// skips the thread. Since B29 Go serves both routes and decides from its
// own registry (ct_gen_b29_test.go). The send's turn then runs to its end. In the other modes
// the window has no claim to read, and either answer is Node's own.
func TestCtGenB28Busy(t *testing.T) {
	c, llm, model, ws, _ := b28Setup(t)
	llm.On(tfStream("ct-b28-busy"), mockllm.Reply{Text: "busy window reply"})
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-b28-busy ct-hold-user-row")
	if b24Turns() {
		eventually(t, 15*time.Second, "held user row", func() bool {
			return b27Count(t, from, "[msgtree] thread "+tid+": test hold ") > 0
		})
	}
	// route: POST /api/threads/:threadId/notify
	n := c.post("/api/threads/"+tid+"/notify", map[string]any{"text": "ct-b28 notice"}).Want(200, 409)
	// route: POST /api/threads/batch-delete
	d := c.post("/api/threads/batch-delete", map[string]any{"threadIds": []string{tid}}).Want(200).Obj()
	if b24Turns() {
		n.Want(409)
		if sk, _ := d["skipped"].([]any); len(sk) != 1 || sk[0] != tid {
			t.Fatalf("TURNS: batch delete inside the claim window: %v", d)
		}
		// B29: Go serves both and its registry's claim makes the thread busy.
		// B31: Go runs the batch delete itself and skips the claimed thread.
		b27Lines(t, from, 1, "[gen-b29] notify thread "+tid+": busy in Go (409)")
		b27Lines(t, from, 1, "[gen-b31] batch delete thread "+tid+": busy in Go (skipped)")
		ws.waitFor(mark, 30*time.Second, "generation_completed", func(m map[string]any) bool {
			return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
		})
		tfIdle(t, c, tid)
	}
	b28Clean(t)
}

// TestCtGenB28LateSteer: a steer that lands after a Go turn's last steering
// check, while its finish is held (ct-hold-finish). Go serves the steer onto
// the live turn's queue; the turn cannot fold it any more, so its end hands
// Go's queue to Node's settleTurnEnd, whose turn-end compare agrees with
// Node's queue, and exactly one steering follow-up answers the steer. In the
// other modes the steer lands wherever Node's timing puts it; it is on the
// path once and answered either way.
func TestCtGenB28LateSteer(t *testing.T) {
	c, llm, model, ws, _ := b28Setup(t)
	llm.On(tfStream("ct-b28-late-base"), mockllm.Reply{Text: "late base reply"})
	llm.On(tfStream("ct-b28-late-in"), mockllm.Reply{Text: "late steer reply"})
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	from := b25LogLen(t)
	// route: WS /ws/threads
	generate(t, ws, tid, model, "ct-b28-late-base ct-hold-finish")
	if b24Turns() {
		eventually(t, 15*time.Second, "held finish", func() bool {
			return b27Count(t, from, ": finish held ") > 0
		})
	}
	const text = "ct-b28-late-in now"
	tfSend(ws, "steer_generation", map[string]any{"threadId": tid, "model": model, "userMessage": tfUser(text), "enabledMCPServerIds": []any{}})
	eventually(t, 30*time.Second, "late steer answered", func() bool {
		if b24Generating(t, c, tid) {
			return false
		}
		ids, rows := tfRows(t, c, tid)
		at := -1
		for j, id := range ids {
			if dig(rows[id], "message", "role") == "user" && strings.Contains(string(mustJSON(rows[id])), text) {
				if at >= 0 {
					t.Fatalf("the late steer is on the path twice")
				}
				at = j
			}
		}
		return at >= 0 && at < len(ids)-1 && dig(rows[ids[len(ids)-1]], "message", "role") == "assistant"
	})
	tfIdle(t, c, tid)
	if b24Turns() {
		b24Served(t, from, tid, "steer", true)
		// The held turn's end carries the steer in both queues (any other
		// turn end on the thread has none).
		end := "[SteerMirror] turn end thread " + tid + ": agrees (go ["
		b27Lines(t, from, 1, end)
		if all, empty := b27Count(t, from, end), b27Count(t, from, end+"], node [])"); all-empty != 1 {
			t.Fatalf("turn-end compares with the late steer: %d of %d", all-empty, all)
		}
		b27Lines(t, from, 1, "[Steering] 1 steering message(s) left at turn end; starting follow-up turn for thread "+tid)
		if n := b27Count(t, from, "[Steering] ", "follow-up turn for thread "+tid); n != 1 {
			t.Fatalf("%d steering follow-ups, want 1", n)
		}
	}
	b28Clean(t)
}

// TestCtGenB28Edit (golden gen-b28): an edit (replaceMessageId) of the first
// message of a thread whose second turn is live. The live turn is superseded
// (TURNS: by Go, before the send reaches Node); when it settles, Node's
// taken-over check reads Go's registry — the edit's generation, not its own —
// so it starts nothing and leaves the edit's turn alone; no bare
// thread_generating:false falls between the two turns (rule 7); the path is
// one chain ending in the edit's answer. Then a notice once the thread is
// idle: Node's busy check (TURNS: Go's registry, idle, no claim) lets it in.
// The golden is recorded in node mode and is byte-identical in node, go,
// go-proxy and TURNS.
func TestCtGenB28Edit(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	r.n.add(tid)
	llm.On(tfStream("ct-b28-edit-first"), mockllm.Reply{Text: "first reply"})
	llm.On(tfStream("ct-b28-edit-held"), mockllm.Reply{Text: "held reply", Hold: true})
	llm.On(tfStream("ct-b28-edit-new"), mockllm.Reply{Text: "edited reply"})
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-b28-edit-first")
	turnEvents(t, ws, mark, tid)
	tfIdle(t, c, tid)
	u1 := tfAll(t, c, tid)[0]
	mark = generate(t, ws, tid, model, "ct-b28-edit-held")
	r.waitAssistant(mark, tid)
	r.waitAppend(mark, tid, "reply")
	goTurn := ""
	if b24HasLog(t) && b24Turns() {
		goTurn = b24GoTurn(t, tid)
	}
	from := b25LogLen(t)
	emark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "replaceMessageId": u1,
		"userMessage": tfUser("ct-b28-edit-new"), "enabledMCPServerIds": []any{}})
	ws.waitFor(emark, 60*time.Second, "superseding turn completed", func(m map[string]any) bool {
		return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
	})
	b27NoBareFalse(t, ws, emark, tid)
	tfIdle(t, c, tid)
	time.Sleep(700 * time.Millisecond)
	b27Chain(t, c, tid)
	r.line("edit of the first message during a live second turn")
	b27ProjectNoStopped(r, emark, tid)
	r.rows(tid)
	r.b25Meta(tid)
	b26Claims(t, from, tid, "supersede>supersede")
	b27Lines(t, from, 1, "[genctl] thread "+tid+": supersede of go turn "+goTurn, "executed by Go")
	lifecycleF2Check(t, from, tid, "supersede", goTurn)
	if b24HasLog(t) && b24Turns() {
		b24TurnEnded(t, goTurn)
		// The superseded turn's safety net: Go's registry holds the
		// edit's generation (another id) or, once that ended, nothing.
		var gens []string
		eventually(t, 15*time.Second, "both turns' safety-net reads", func() bool {
			gens = gens[:0]
			for _, m := range b28GenRe.FindAllStringSubmatch(b24Log(t)[from:], -1) {
				if m[2] == tid {
					gens = append(gens, m[1]+">"+m[3])
				}
			}
			return len(gens) >= 2
		})
		for _, g := range gens {
			mine, goGid, _ := strings.Cut(g, ">")
			if mine == goGid {
				t.Fatalf("a turn end read its own generation in Go's registry: %v", gens)
			}
		}
		if n := b27Count(t, from, "follow-up turn for thread "+tid); n != 0 {
			t.Fatalf("%d follow-ups after the edit", n)
		}
	}

	from = b25LogLen(t)
	// route: POST /api/threads/:threadId/notify
	n := c.post("/api/threads/"+tid+"/notify", map[string]any{"text": "ct-b28 idle notice"}).Want(200).Obj()
	r.line("notice once idle: ok=" + b23v(n["ok"]))
	if b24HasLog(t) && b24Turns() {
		// Go is out of the thread now; a read is made only while it is in.
		if k := b27Count(t, from, "[GenMirror] busy notify thread "+tid); k > 0 {
			b28Read(t, from, "busy notify", tid, "go idle, node idle")
		}
	}
	r.rows(tid)
	b28Clean(t)
	goldenCompare(t, "gen-b28.golden.txt", r.lines)
}
