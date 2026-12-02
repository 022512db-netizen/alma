package threads

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// readUntil reads c's frames until one starts with want (other broadcasts
// may come first).
func readUntil(t *testing.T, c *websocket.Conn, want string) {
	t.Helper()
	for i := 0; i < 20; i++ {
		if got := read(t, c); strings.HasPrefix(got, want) {
			return
		}
	}
	t.Fatalf("no frame %s…", want)
}

func waitIdle(t *testing.T, r *localHubRig, thread string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for r.svc.ctl.Gen.Busy(thread) || r.svc.preparing(thread) {
		if time.Now().After(deadline) {
			t.Fatal("the claim was never released")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func isGenerating(t *testing.T, r *localHubRig, thread string) int {
	t.Helper()
	var g int
	if err := r.svc.ctl.DB().QueryRow(`SELECT is_generating FROM chat_threads WHERE id = ?`, thread).Scan(&g); err != nil {
		t.Fatal(err)
	}
	return g
}

// TestIdlePrepStopFromAnotherClient (G7 (d), idleprep.go): a stop another
// client sends while the idle driver prepares a send — past the build's
// isGenerating write — is Go's, as Node's stop of a generation in
// prepareTurn: the thread is not generating, thread_generating and
// generation_stopped go out, the build's context ends, what it built is
// dropped, the claim is released and no turn runs. Node is never woken.
func TestIdlePrepStopFromAnotherClient(t *testing.T) {
	marked := make(chan context.Context, 1)
	dropped := make(chan struct{})
	ran := make(chan struct{}, 1)
	var r *localHubRig
	r = idleRig(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
		if !in.Guard(func() {
			r.svc.ctl.DB().Exec(`UPDATE chat_threads SET is_generating = 1 WHERE id = ?`, in.ThreadID)
		}) {
			t.Error("the guard refused before any stop")
		}
		marked <- ctx
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
			t.Error("the build's context was not cancelled by the stop")
		}
		return "turn-x", func() { ran <- struct{}{} }, func() { close(dropped) }, ""
	})
	a, b := r.dial(), r.dial()
	read(t, a)
	read(t, b)
	ctx := context.Background()
	if err := a.Write(ctx, websocket.MessageText, idleSendFrame("th2")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-marked:
	case <-time.After(5 * time.Second):
		t.Fatal("the builder was never called")
	}
	if !r.svc.preparing("th2") || isGenerating(t, r, "th2") != 1 {
		t.Fatal("the preparation is not recorded")
	}
	if err := b.Write(ctx, websocket.MessageText, []byte(`{"type":"stop_generation","data":{"threadId":"th2"}}`)); err != nil {
		t.Fatal(err)
	}
	readUntil(t, b, `{"type":"thread_generating","data":{"id":"th2","isGenerating":false},"timestamp":"`)
	readUntil(t, b, `{"type":"generation_stopped","data":{"threadId":"th2"},"timestamp":"`)
	select {
	case <-dropped:
	case <-time.After(5 * time.Second):
		t.Fatal("what the build made was not dropped")
	}
	waitIdle(t, r, "th2")
	select {
	case <-ran:
		t.Fatal("the stopped turn ran")
	default:
	}
	if isGenerating(t, r, "th2") != 0 {
		t.Fatal("the thread is still generating")
	}
	if d := r.demanded.Load(); d != nil {
		t.Fatalf("Node asked for: %v", d)
	}
	if strings.Contains(strings.Join(r.log.snapshot(), "\n"), "node:message") {
		t.Fatalf("a frame reached Node: %v", r.log.snapshot())
	}
}

// TestIdlePrepStopHeld: the sender's own stop, while its send is prepared
// and nothing is queued before it, is served at once — not after the
// build. Stopped before the build's first write, the build writes nothing
// and returns; a second stop is the reset path. The client's frames are
// its read goroutine's again afterwards.
func TestIdlePrepStopHeld(t *testing.T) {
	calls := make(chan IdleSend, 2)
	release := make(chan struct{})
	refused := make(chan bool, 1)
	r := idleRig(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
		calls <- in
		if in.ThreadID != "th2" {
			return "", nil, nil, "second send"
		}
		<-release
		wrote := false
		refused <- !in.Guard(func() { wrote = true }) && !wrote
		return "", nil, nil, "stopped during prepare"
	})
	c := r.dial()
	read(t, c)
	ctx := context.Background()
	if err := c.Write(ctx, websocket.MessageText, idleSendFrame("th2")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-calls:
	case <-time.After(5 * time.Second):
		t.Fatal("the builder was never called")
	}
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"stop_generation","data":{"threadId":"th2"}}`)); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, `{"type":"thread_generating","data":{"id":"th2","isGenerating":false},"timestamp":"`)
	readUntil(t, c, `{"type":"generation_stopped","data":{"threadId":"th2"},"timestamp":"`)
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"stop_generation","data":{"threadId":"th2"}}`)); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, `{"type":"thread_generating","data":{"id":"th2","isGenerating":false,"reason":"reset"}`)
	close(release)
	select {
	case ok := <-refused:
		if !ok {
			t.Fatal("the guard let the build's write run after the stop")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the build never reached its guard")
	}
	waitIdle(t, r, "th2")
	if err := c.Write(ctx, websocket.MessageText, idleSendFrame("th1x")); err != nil {
		t.Fatal(err)
	}
	select {
	case in := <-calls:
		if in.ThreadID != "th1x" {
			t.Fatalf("second build %+v", in)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the frames stayed held after the stopped prepare")
	}
}

// TestIdlePrepStopKillSwitch: ALMA_NODE_PREP_STOP=1 leaves a stop during the
// prepare as before.
func TestIdlePrepStopKillSwitch(t *testing.T) {
	r := newLocalHubRig(t)
	_, end := r.svc.beginPrep("th2", "c1", func() {})
	defer end()
	if !r.svc.preparing("th2") {
		t.Fatal("not preparing")
	}
	t.Setenv("ALMA_NODE_PREP_STOP", "1")
	if r.svc.preparing("th2") || r.svc.stopPrep("th2") {
		t.Fatal("the kill switch is ignored")
	}
	if isGenerating(t, r, "th2") != 0 {
		t.Fatal("a write")
	}
}
