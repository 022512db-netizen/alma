package threads

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// awakeHarness is newCtlHarness (Node up, the client bridged) with Go's
// entry able to take a send: a providers row, the plugin gate answering
// "no plugin", UserSave writing the row, Node's stop holds synced (none),
// and build as the idle builder.
func awakeHarness(t *testing.T, build IdleBuildFunc) *ctlHarness {
	t.Helper()
	h := newCtlHarness(t)
	db := idleStopDB(t)
	if _, err := db.Exec(`CREATE TABLE providers (id TEXT PRIMARY KEY, type TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO providers VALUES ('p1', 'openai')`); err != nil {
		t.Fatal(err)
	}
	h.svc.ctl.DB = func() *sql.DB { return db }
	h.svc.ctl.PluginGate = func(context.Context, string) bool { return false }
	var mu sync.Mutex
	n := 0
	h.svc.UserSave = func(ctx context.Context, in *jsonx.Object, push func(context.Context, string, any) error, committed func(string, string, string)) *jsonx.Object {
		mu.Lock()
		n++
		id := in.Val("threadId").(string) + "--user-" + string(rune('0'+n))
		mu.Unlock()
		out := jsonx.NewObject()
		out.Set("ok", true)
		out.Set("id", id)
		out.Set("broadcast", true)
		return out
	}
	h.svc.IdleBuild = build
	h.holds(t, `{"type":"__alma_go","op":"stop_hold","action":"sync","ids":[]}`)
	return h
}

func (h *ctlHarness) waitGoTurn(t *testing.T, threadID, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if id, ok := h.gen.GoTurn(threadID); ok && id == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("thread %s: the generation is not Go turn %s", threadID, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (h *ctlHarness) noNodeMessage(t *testing.T) {
	t.Helper()
	if err := h.svc.Fence(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, ev := range h.log.snapshot() {
		if strings.HasPrefix(ev, "node:message") {
			t.Fatalf("a client frame reached Node: %v", h.log.snapshot())
		}
	}
}

// TestG236AwakeTurn: with Node up, a bridged client's plain send is entered
// in Go and run as a Node-less turn on the generation Go reserved; Node's
// handler never sees it. A frame the client sends while it is prepared
// waits and goes to Node after, in order.
func TestG236AwakeTurn(t *testing.T) {
	type built struct {
		in  IdleSend
		ran chan struct{}
	}
	calls := make(chan built, 4)
	release := make(chan struct{})
	h := awakeHarness(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
		b := built{in: in, ran: make(chan struct{})}
		calls <- b
		<-release
		return "turn-" + in.ThreadID, func() { close(b.ran) }, nil, ""
	})
	h.write(t, string(idleSendFrame("th5")))
	var b built
	select {
	case b = <-calls:
	case <-time.After(5 * time.Second):
		t.Fatal("the builder was never called")
	}
	if b.in.ThreadID != "th5" || b.in.RowID != "th5--user-1" || b.in.ClaimID == "" {
		t.Fatalf("build input %+v", b.in)
	}
	if !h.svc.Busy("th5") {
		t.Fatal("the thread is not busy while its send is prepared")
	}
	// A frame on another thread waits behind the build.
	h.write(t, `{"type":"generate_response","data":{"threadId":"th6","noTools":true,"model":"p1:m1","userMessage":{"role":"user","parts":[]}}}`)
	h.noNodeMessage(t)
	close(release)
	select {
	case <-b.ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn never started")
	}
	h.waitGoTurn(t, "th5", "turn-th5")
	if !h.gen.Local("th5") {
		t.Fatal("the generation is not marked Node-less (Node's syncs would wipe it)")
	}
	if h.gen.Claimed("th5") {
		t.Fatal("the claim was not released at the turn's start")
	}
	// The queued send (noTools: the builder's fallback) reaches Node after.
	env := h.nextMessage(t)
	if !strings.Contains(env.Payload, `"th6"`) || env.ClaimID == "" {
		t.Fatalf("queued frame: %+v", env)
	}
	n := 0
	for _, ev := range h.log.snapshot() {
		if strings.HasPrefix(ev, "node:message") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("Node got %d client frames, want only the queued one: %v", n, h.log.snapshot())
	}
}

// TestG236AwakeFallback: a send the builder gives back reaches Node once,
// with the claim, the generation, the plugin gate's answer and the user row
// Go wrote, as forward would have sent it.
func TestG236AwakeFallback(t *testing.T) {
	dropped := make(chan struct{})
	h := awakeHarness(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
		return "", nil, func() { close(dropped) }, "test fallback"
	})
	h.write(t, string(idleSendFrame("th5")))
	env := h.nextMessage(t)
	select {
	case <-dropped:
	case <-time.After(5 * time.Second):
		t.Fatal("drop was not called")
	}
	if env.ClaimID == "" || env.Gid == 0 || env.Plugins == nil || *env.Plugins || env.Entered == nil || env.Entered.ID != "th5--user-1" {
		t.Fatalf("envelope %+v (entered %+v)", env, env.Entered)
	}
	if _, ok := h.gen.GoTurn("th5"); ok {
		t.Fatal("a Go turn was registered")
	}
}

// TestG236AwakeNotTaken: the sends the driver leaves to Node's prepare
// while Node is up, forwarded as before G236 without a build.
func TestG236AwakeNotTaken(t *testing.T) {
	for _, c := range []struct {
		name  string
		env   string
		gate  bool
		frame string
	}{
		{"kill switch", "1", false, string(idleSendFrame("th5"))},
		{"plugins", "", true, string(idleSendFrame("th5"))},
		{"source", "", false, `{"type":"generate_response","data":{"threadId":"th5","model":"p1:m1","source":"telegram","userMessage":{"role":"user","parts":[]}}}`},
		{"retry", "", false, `{"type":"generate_response","data":{"threadId":"th5","model":"p1:m1","retryOfMessageId":"m1"}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("ALMA_NODE_AWAKE_TURN", c.env)
			if c.name == "retry" {
				t.Setenv("ALMA_NODE_AWAKE_BRANCH", "1") // G326 takes a retry
			}
			if c.name == "source" {
				t.Setenv("ALMA_NODE_AWAKE_CHANNEL", "1") // G329 takes a channel's send
			}
			builds := make(chan struct{}, 1)
			h := awakeHarness(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
				builds <- struct{}{}
				return "", nil, nil, "unexpected"
			})
			gate := c.gate
			h.svc.ctl.PluginGate = func(context.Context, string) bool { return gate }
			h.write(t, c.frame)
			env := h.nextMessage(t)
			if env.ClaimID == "" {
				t.Fatalf("envelope %+v", env)
			}
			select {
			case <-builds:
				t.Fatal("the builder was called")
			default:
			}
		})
	}
}

// TestG236AwakeStopDuringPrepare: the client's stop of the send being
// prepared is served at once (not queued behind the build): no turn starts,
// the stop never reaches Node.
func TestG236AwakeStopDuringPrepare(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	dropped := make(chan struct{})
	h := awakeHarness(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
		close(started)
		<-release
		return "turn-" + in.ThreadID, func() { t.Error("the turn ran") }, func() { close(dropped) }, ""
	})
	h.write(t, string(idleSendFrame("th5")))
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the builder was never called")
	}
	h.write(t, `{"type":"stop_generation","data":{"threadId":"th5"}}`)
	h.log.waitFor(t, "node:broadcast generation_stopped")
	close(release)
	select {
	case <-dropped:
	case <-time.After(5 * time.Second):
		t.Fatal("what was built was not dropped")
	}
	h.waitBusy(t, "th5", false)
	h.noNodeMessage(t)
}

// TestG236AwakeStarted: a send Go started itself (a goal's, a loop's) runs
// Node-less with Node up too when it carries a user message; a steering
// follow-up still goes to Node.
func TestG236AwakeStarted(t *testing.T) {
	ran := make(chan string, 2)
	h := awakeHarness(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
		return "turn-" + in.ThreadID, func() { ran <- in.ThreadID }, nil, ""
	})
	claim, sent, busy := h.svc.StartTurn("th5", idleSendFrame("th5"))
	if !sent || busy || claim == "" {
		t.Fatalf("StartTurn = %q sent=%v busy=%v", claim, sent, busy)
	}
	select {
	case id := <-ran:
		if id != "th5" {
			t.Fatalf("ran %s", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the turn never started")
	}
	h.waitGoTurn(t, "th5", "turn-th5")
	h.noNodeMessage(t)

	follow := `{"type":"generate_response","data":{"threadId":"th7","model":"p1:m1","userMessage":null,"source":"steering-followup","goSettle":true}}`
	claim, sent, _ = h.svc.StartTurn("th7", []byte(follow))
	if !sent {
		t.Fatal("the follow-up was not sent")
	}
	env := h.nextMessage(t)
	if env.ClaimID != claim || env.Payload != follow {
		t.Fatalf("forwarded %+v", env)
	}
	select {
	case id := <-ran:
		t.Fatalf("the follow-up of %s was built in Go", id)
	default:
	}
}
