//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B24 (PLAN.md "B24 design"): the registry of running generations and the
// controls Go serves. With ALMA_GO_TURNS=1 a stop or a steer for a thread
// whose generation a Go turn owns is served in Go; everything else is Node's
// as before. These scenarios hold in every mode; in TURNS mode the server log
// also proves which process served each control (the "[genctl] … served in Go"
// and "[genreg] … owner go" lines), and in the other modes that Go served none.

// b24Turns reports whether Go streams turns and serves their controls.
func b24Turns() bool { return ctServer() == "go" && os.Getenv("ALMA_GO_TURNS") != "0" }

// b24Log returns the server log ("" when the run keeps none).
func b24Log(t *testing.T) string {
	t.Helper()
	data := os.Getenv("ALMA_CT_DATA")
	if data == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(data), "server.log"))
	if err != nil {
		return ""
	}
	return string(b)
}

func b24HasLog(t *testing.T) bool { return os.Getenv("ALMA_CT_DATA") != "" && b24Log(t) != "" }

// b24GoTurn waits for the registry to hand thread tid's generation to a Go
// turn and returns the turn id (TURNS mode).
func b24GoTurn(t *testing.T, tid string) string {
	t.Helper()
	re := regexp.MustCompile(`\[genreg\] thread ` + regexp.QuoteMeta(tid) + `: owner go \(turn ([0-9a-f-]+)\)`)
	var turn string
	eventually(t, 15*time.Second, "go turn of "+tid, func() bool {
		ms := re.FindAllStringSubmatch(b24Log(t), -1)
		if len(ms) == 0 {
			return false
		}
		turn = ms[len(ms)-1][1]
		return true
	})
	return turn
}

// b24Served checks who served thread tid's control of kind (stop, steer) in
// the log after from: Go in TURNS mode when goTurn, Node otherwise.
func b24Served(t *testing.T, from int, tid, kind string, goTurn bool) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	needle := "[genctl] thread " + tid + ": " + kind + " of go turn "
	if b24Turns() && goTurn {
		eventually(t, 10*time.Second, kind+" served in Go for "+tid, func() bool {
			l := b24Log(t)
			return from <= len(l) && strings.Contains(l[from:], needle) && strings.Contains(l[from:], " served in Go")
		})
		if kind == "stop" {
			// Lifecycle endgame F2: the stop reached Node as Go's abort frame.
			if m := regexp.MustCompile(regexp.QuoteMeta(needle) + `([0-9a-f-]+) served in Go`).FindStringSubmatch(b24Log(t)[from:]); m != nil {
				lifecycleF2Check(t, from, tid, "stop", m[1])
			}
		}
		return
	}
	if l := b24Log(t); strings.Contains(l, "[genctl] thread "+tid+":") {
		t.Errorf("thread %s: a control was served in Go (mode %s, go turn %v)", tid, ctServer(), goTurn)
	}
}

// b24TurnEnded waits for the Go turn's runner to return (TURNS mode).
func b24TurnEnded(t *testing.T, turn string) {
	t.Helper()
	eventually(t, 30*time.Second, "go turn "+turn+" ended", func() bool {
		l := b24Log(t)
		return strings.Contains(l, "[turns] go turn "+turn+" finish") || strings.Contains(l, "[turns] go turn "+turn+": finish failed")
	})
	if strings.Contains(b24Log(t), "[turns] turn "+turn+": stop gate not released") {
		t.Errorf("go turn %s waited out its stop gate", turn)
	}
}

// b24Snapshot dials /ws/threads and returns the connect-time
// generating_snapshot's thread ids.
func b24Snapshot(t *testing.T) map[string]bool {
	t.Helper()
	ws := wsDial(t, "/ws/threads")
	m := ws.waitFor(0, 10*time.Second, "generating_snapshot", isType("generating_snapshot"))
	ids := map[string]bool{}
	list, _ := dig(m, "data", "ids").([]any)
	for _, id := range list {
		ids[str(id)] = true
	}
	ws.conn.CloseNow()
	return ids
}

func b24Generating(t *testing.T, c *ctClient, tid string) bool {
	t.Helper()
	return c.get("/api/threads/" + esc(tid)).Want(200).Obj()["isGenerating"] == true
}

// b24Held starts a turn whose reply holds the stream open and waits for its
// assistant row and streamed text.
func b24Held(t *testing.T, r *b23Rec, llm *mockllm.Server, model, tid, tag string) int {
	t.Helper()
	llm.On(tfStream(tag), mockllm.Reply{Text: "held reply", Hold: true})
	mark := generate(t, r.ws, tid, model, tag)
	r.waitAssistant(mark, tid)
	r.waitAppend(mark, tid, "reply")
	return mark
}

func b24StoppedRow(t *testing.T, c *ctClient, tid string) {
	t.Helper()
	ids, rows := tfRows(t, c, tid)
	if len(ids) == 0 {
		t.Fatalf("thread %s: no rows", tid)
	}
	last := rows[ids[len(ids)-1]]
	if dig(last, "message", "role") != "assistant" || dig(last, "metadata", "stopped") != true {
		t.Fatalf("thread %s: last row is not a stopped assistant row: %v", tid, last)
	}
}

// TestCtGenB24ServedBy: the registry agrees with the connect-time snapshot
// while a turn runs and after it stops, and the log names who served the
// stop and the steer.
func TestCtGenB24ServedBy(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}

	// Stop.
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	// route: WS /ws/threads
	b24Held(t, r, llm, model, tid, "ct-b24-served-stop")
	var turn string
	if b24Turns() {
		turn = b24GoTurn(t, tid)
	}
	if !b24Snapshot(t)[tid] {
		t.Fatal("generating_snapshot lacks the running thread")
	}
	from := len(b24Log(t))
	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
	r.settleStopped(smark, tid)
	b24Served(t, from, tid, "stop", true)
	if b24Snapshot(t)[tid] {
		t.Fatal("generating_snapshot still lists the stopped thread")
	}
	b24StoppedRow(t, c, tid)
	if turn != "" {
		b24TurnEnded(t, turn)
	}

	// Steer.
	tid = str(ctThread(t, c, map[string]any{"model": model})["id"])
	llm.On(tfStream("ct-b24-served-steer-in"), mockllm.Reply{Text: "steered"})
	llm.On(tfStream("ct-b24-served-steer-base"), mockllm.Reply{Text: "a slow answer that streams for a while", ChunkSize: 2, Delay: 60 * time.Millisecond})
	mark := generate(t, ws, tid, model, "ct-b24-served-steer-base")
	r.waitAssistant(mark, tid)
	r.waitJSON(mark, tid, "text_append", "streamed text")
	if b24Turns() {
		turn = b24GoTurn(t, tid)
	}
	from = len(b24Log(t))
	smark = tfSend(ws, "steer_generation", map[string]any{"threadId": tid, "model": model, "userMessage": tfUser("ct-b24-served-steer-in now"), "enabledMCPServerIds": []any{}})
	ws.waitFor(smark, 10*time.Second, "steering row", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "steering") == true
	})
	turnEvents(t, ws, mark, tid)
	tfIdle(t, c, tid)
	b24Served(t, from, tid, "steer", true)
	if b24Snapshot(t)[tid] {
		t.Fatal("generating_snapshot still lists the finished thread")
	}
	if turn != "" {
		b24TurnEnded(t, turn)
	}
}

// TestCtGenB24ControlsRaceCompletion: a stop or a steer sent while the turn
// is finishing. Whichever wins, the thread settles with exactly one terminal
// event, one plain isGenerating:false, and the steer's text on the path once,
// answered.
func TestCtGenB24ControlsRaceCompletion(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	llm.On(tfStream("ct-b24-race-steer"), mockllm.Reply{Text: "steer answered"})
	llm.On(tfStream("ct-b24-race"), mockllm.Reply{Text: "quick reply here"})

	for i := 0; i < 8; i++ {
		// route: WS /ws/threads
		mark := generate(t, ws, tid, model, "ct-b24-race "+itoa(i))
		// Right as the reply streams: the turn is about to finish.
		ws.waitFor(mark, 30*time.Second, "streamed text", func(m map[string]any) bool {
			return dig(m, "data", "threadId") == tid && strings.Contains(string(mustJSON(m)), `"type":"text_append"`)
		})
		if i%2 == 0 {
			tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
			turnEvents(t, ws, mark, tid)
			tfIdle(t, c, tid)
			time.Sleep(500 * time.Millisecond)
			terminal, falses := 0, 0
			for _, m := range ws.since(mark) {
				if dig(m, "data", "threadId") != tid && dig(m, "data", "id") != tid {
					continue
				}
				switch {
				case m["type"] == "generation_completed" || m["type"] == "generation_stopped" || m["type"] == "generation_error":
					terminal++
				case m["type"] == "thread_generating" && dig(m, "data", "isGenerating") == false && dig(m, "data", "reason") == nil:
					falses++
				}
			}
			if terminal != 1 || falses != 1 {
				t.Fatalf("stop race %d: terminal events %d, plain generating-false %d; types %v", i, terminal, falses, evTypes(ws.since(mark)))
			}
			continue
		}
		text := "ct-b24-race-steer " + itoa(i)
		tfSend(ws, "steer_generation", map[string]any{"threadId": tid, "model": model, "userMessage": tfUser(text), "enabledMCPServerIds": []any{}})
		// Folded into the turn or run as its own: either way the steer is
		// on the path once and an assistant row answers it.
		eventually(t, 30*time.Second, "steer "+itoa(i)+" answered", func() bool {
			if b24Generating(t, c, tid) {
				return false
			}
			ids, rows := tfRows(t, c, tid)
			at := -1
			for j, id := range ids {
				if dig(rows[id], "message", "role") == "user" && strings.Contains(string(mustJSON(rows[id])), text) {
					if at >= 0 {
						t.Fatalf("steer %d is on the path twice", i)
					}
					at = j
				}
			}
			return at >= 0 && at < len(ids)-1 && dig(rows[ids[len(ids)-1]], "message", "role") == "assistant"
		})
		time.Sleep(500 * time.Millisecond)
	}
	tfIdle(t, c, tid)
	if b24Snapshot(t)[tid] {
		t.Fatal("generating_snapshot lists the settled thread")
	}
}

// TestCtGenB24NodeAndGoTurns: a Node-owned turn and a Go-owned turn run at the
// same time on two threads. Each control reaches its own turn's owner, and
// stopping one leaves the other running.
func TestCtGenB24NodeAndGoTurns(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, goModel := ctProvider(t, c, llm, "custom")
	// A `__proto__` header name: normalizeHeaders drops it and the
	// useMaxCompletionTokens spread would send it, which Go does not
	// reproduce, so the turn stays in Node (b5:custom-headers-shape) and
	// still streams. (Non-string values run in Go since 86ccdca7f.)
	nodeModel := b5Provider(t, c, llm, "custom", map[string]any{"apiFormat": "openai-chat", "customHeaders": `{"__proto__":"ct"}`}, nil)
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	tg := str(ctThread(t, c, map[string]any{"model": goModel})["id"])
	tn := str(ctThread(t, c, map[string]any{"model": nodeModel})["id"])

	// route: WS /ws/threads
	b24Held(t, r, llm, goModel, tg, "ct-b24-pair-go")
	b24Held(t, r, llm, nodeModel, tn, "ct-b24-pair-node")
	var turn string
	if b24Turns() {
		turn = b24GoTurn(t, tg)
		if l := b24Log(t); !strings.Contains(l, "[GoTurn] thread "+tn+": turn stays in Node (b5:custom-headers-shape") || strings.Contains(l, "[genreg] thread "+tn+": owner go") {
			t.Fatal("the custom-headers turn did not stay in Node")
		}
	}
	snap := b24Snapshot(t)
	if !snap[tg] || !snap[tn] {
		t.Fatalf("generating_snapshot %v lacks a running thread", snap)
	}

	// Stop Node's turn: Go's keeps streaming.
	from := len(b24Log(t))
	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tn})
	r.settleStopped(smark, tn)
	b24Served(t, from, tn, "stop", false)
	b24StoppedRow(t, c, tn)
	if !b24Generating(t, c, tg) {
		t.Fatal("stopping the Node turn stopped the Go turn")
	}
	for _, m := range ws.since(smark) {
		if m["type"] == "generation_stopped" && dig(m, "data", "threadId") == tg {
			t.Fatal("generation_stopped for the Go turn's thread")
		}
	}
	if snap := b24Snapshot(t); !snap[tg] || snap[tn] {
		t.Fatalf("generating_snapshot after the Node stop: %v", snap)
	}

	// Then Go's.
	from = len(b24Log(t))
	smark = tfSend(ws, "stop_generation", map[string]any{"threadId": tg})
	r.settleStopped(smark, tg)
	b24Served(t, from, tg, "stop", true)
	b24StoppedRow(t, c, tg)
	if snap := b24Snapshot(t); snap[tg] || snap[tn] {
		t.Fatalf("generating_snapshot after both stops: %v", snap)
	}
	if turn != "" {
		b24TurnEnded(t, turn)
	}
}

// TestCtGenB24DeleteDuringGoTurn: the thread is deleted (Node's route) while
// its turn streams. The turn ends, Node survives it, the registry forgets the
// thread, and the client's later frames are not held up.
func TestCtGenB24DeleteDuringGoTurn(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	other := str(ctThread(t, c, map[string]any{"model": model})["id"])
	starts := strings.Count(b24Log(t), "Node server started")

	// route: WS /ws/threads
	b24Held(t, r, llm, model, tid, "ct-b24-delete")
	var turn string
	if b24Turns() {
		turn = b24GoTurn(t, tid)
	}
	from := len(b24Log(t))
	dmark := ws.mark()
	// route: DELETE /api/threads/:id
	c.del("/api/threads/" + esc(tid)).Want(204)
	ws.waitFor(dmark, 10*time.Second, "thread_deleted", threadEvent("thread_deleted", tid))
	c.get("/api/threads/" + esc(tid)).Want(404)
	// A stop for the deleted thread, then a turn on another: both go through.
	tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
	llm.On(tfStream("ct-b24-after-delete"), mockllm.Reply{Text: "still here"})
	tfTurn(t, ws, other, model, "ct-b24-after-delete")
	if turn != "" {
		b24TurnEnded(t, turn)
	}
	eventually(t, 10*time.Second, "registry forgets the deleted thread", func() bool { return !b24Snapshot(t)[tid] })
	time.Sleep(700 * time.Millisecond) // the stopped turn's late writes
	c.get("/api/threads/" + esc(tid)).Want(404)
	if l := b24Log(t); len(l) >= from {
		after := l[from:]
		// A lazy Node (G19) may start for the first time during the test:
		// that is a start, not a restart.
		if n := strings.Count(l, "Node server started"); n != starts && !(starts == 0 && n == 1) {
			t.Fatal("Node restarted after the delete")
		}
		// The stopped turn's last row write fails on the missing thread and is
		// logged ("failed to persist … snapshot: FOREIGN KEY"), as for a Node
		// turn; nothing may escape it.
		for _, bad := range []string{"uncaughtException", "unhandledRejection"} {
			if strings.Contains(after, bad) {
				t.Fatalf("server log after the delete has %q", bad)
			}
		}
		if strings.Contains(after, "[genctl] thread "+tid+": stop of go turn") {
			t.Fatal("Go served a stop for the deleted thread")
		}
	}
}

var b24NodePid = regexp.MustCompile(`Node server started \(pid (\d+),`)

// TestCtGenB24NodeDiesDuringGoTurn: the Node child dies while a turn streams
// (the bridge drops). The Go turn stops, Node comes back, and no thread stays
// generating: neither in the database nor in the connect-time snapshot.
func TestCtGenB24NodeDiesDuringGoTurn(t *testing.T) {
	if ctServer() == "node" || !b24HasLog(t) {
		t.Skip("needs the Go server, which runs Node as its child")
	}
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	// The held reply once; a resumed turn after the restart gets a plain one.
	llm.SetDefault(mockllm.Reply{Text: "resumed reply"})
	llm.Once(tfStream("ct-b24-node-dies"), mockllm.Reply{Text: "held reply", Hold: true})
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-b24-node-dies")
	r.waitAssistant(mark, tid)
	r.waitAppend(mark, tid, "reply")
	var turn string
	if b24Turns() {
		turn = b24GoTurn(t, tid)
	}

	pids := b24NodePid.FindAllStringSubmatch(b24Log(t), -1)
	if len(pids) == 0 {
		t.Fatal("no Node pid in the server log")
	}
	before := len(pids)
	pid, _ := strconv.Atoi(pids[len(pids)-1][1])
	proc, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Kill(); err != nil {
		t.Fatalf("kill Node (pid %d): %v", pid, err)
	}
	eventually(t, 60*time.Second, "Node restarted", func() bool {
		return len(b24NodePid.FindAllStringSubmatch(b24Log(t), -1)) > before
	})
	eventually(t, 60*time.Second, "Node serving again", func() bool {
		rs := c.get("/api/threads/" + esc(tid))
		return rs.Status == 200 && rs.Obj()["isGenerating"] == false
	})
	if turn != "" {
		if !strings.Contains(b24Log(t), "[genctl] bridge down: go turn "+turn+" stopped") {
			t.Error("the bridge drop did not stop the Go turn")
		}
		b24TurnEnded(t, turn)
	}
	// Node's startup recovery may resume the turn; whatever it runs ends.
	eventually(t, 60*time.Second, "no thread stuck generating", func() bool {
		return !b24Generating(t, c, tid) && !b24Snapshot(t)[tid]
	})

	// The server runs turns again, Go-owned ones in TURNS mode.
	ws2 := wsDial(t, "/ws/threads")
	t2 := str(ctThread(t, c, map[string]any{"model": model})["id"])
	llm.On(tfStream("ct-b24-after-restart"), mockllm.Reply{Text: "back again"})
	tfTurn(t, ws2, t2, model, "ct-b24-after-restart")
	if b24Turns() {
		b24GoTurn(t, t2)
	}
	tfIdle(t, c, tid)
}
