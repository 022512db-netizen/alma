package nodebridge

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Lifecycle endgame F6: a pushed refs effect skips the HTTP call; a push
// that could not send falls back to it; a push's other error is the answer;
// the kill switch keeps HTTP.
func TestRefsEffectPush(t *testing.T) {
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__alma_go/refs-effect" {
			posts++
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := New(func() string { return strings.TrimPrefix(srv.URL, "http://") }, "s")
	var pushErr error
	var pushed []string
	c.EffectPush = func(_ context.Context, inv *string, typ string, _ any) error {
		pushed = append(pushed, typ)
		return pushErr
	}
	ctx := context.Background()
	if err := c.ThreadSync(ctx, "a", nil); err != nil || posts != 0 || len(pushed) != 1 {
		t.Fatalf("pushed: err %v posts %d pushed %v", err, posts, pushed)
	}
	pushErr = ErrNotPushed
	if err := c.ThreadSync(ctx, "b", nil); err != nil || posts != 1 {
		t.Fatalf("fallback: err %v posts %d", err, posts)
	}
	pushErr = errors.New("fence timed out")
	if err := c.ThreadSync(ctx, "c", nil); err == nil || posts != 1 {
		t.Fatalf("push error: err %v posts %d", err, posts)
	}
	t.Setenv("ALMA_NODE_GEN_REFS_PUSH", "1")
	pushed = nil
	if err := c.ThreadSync(ctx, "d", nil); err != nil || posts != 2 || len(pushed) != 0 {
		t.Fatalf("kill switch: err %v posts %d pushed %v", err, posts, pushed)
	}
}

// Lifecycle endgame F7: a pushed threads-rt call answers without HTTP; one
// that could not be sent takes HTTP; the kill switch keeps HTTP.
func TestThreadsRTPush(t *testing.T) {
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts++
		_, _ = w.Write([]byte(`{"via":"http"}`))
	}))
	defer srv.Close()
	c := New(func() string { return strings.TrimPrefix(srv.URL, "http://") }, "s")
	var pushErr error
	c.RTPush = func(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("pushed ThreadsRT without a deadline")
		}
		if pushErr != nil {
			return nil, pushErr
		}
		o := jsonx.NewObject()
		o.Set("via", "push")
		return o, nil
	}
	via := func() string {
		o, err := c.ThreadsRT(context.Background(), jsonx.NewObject())
		if err != nil {
			t.Fatal(err)
		}
		v, _ := o.Get("via")
		return v.(string)
	}
	if v := via(); v != "push" || posts != 0 {
		t.Fatalf("pushed: %s posts %d", v, posts)
	}
	pushErr = ErrNotPushed
	if v := via(); v != "http" || posts != 1 {
		t.Fatalf("fallback: %s posts %d", v, posts)
	}
	pushErr = nil
	t.Setenv("ALMA_NODE_GEN_RT_PUSH", "1")
	if v := via(); v != "http" || posts != 2 {
		t.Fatalf("kill switch: %s posts %d", v, posts)
	}
}

// A pushed threads-rt call waits for the WebSocket handovers whenever the
// lazy Node is not idle (waking or up): Node's broadcast for it must reach
// the clients Go took while Node was idle. An idle Node is started and
// waited for through Addr (which waits for the handovers itself); with no
// Addr nothing would start it, so nothing is waited for (a wait would time
// out). Not lazy (no Idle): Handover is not set. The pushed call's 10s
// bound starts after the waits.
func TestThreadsRTPushHandover(t *testing.T) {
	var log []string
	idle, bounded := true, true
	c := &Client{
		Addr:     func() string { log = append(log, "addr"); return "127.0.0.1:1" },
		Idle:     func() bool { return idle },
		Handover: func(ctx context.Context) { log = append(log, "handover"); time.Sleep(50 * time.Millisecond) },
	}
	c.RTPush = func(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
		log = append(log, "push")
		if d, ok := ctx.Deadline(); bounded && (!ok || time.Until(d) < 9900*time.Millisecond) {
			t.Errorf("pushed call's deadline %v (ok %v): not 10s from the send", time.Until(d), ok)
		}
		return jsonx.NewObject(), nil
	}
	run := func(want string) {
		t.Helper()
		log = nil
		if _, err := c.ThreadsRT(context.Background(), jsonx.NewObject()); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(log, " "); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	run("addr push") // idle: Addr starts Node and waits
	idle = false
	run("handover push") // waking or up
	addr := c.Addr
	c.Addr = nil
	idle = true
	run("push") // idle, nothing to start Node: no wait
	c.Addr = addr
	c.Idle, idle = nil, false
	h := c.Handover
	c.Handover = nil
	run("push") // not lazy
	c.Handover = h
	c.Idle = func() bool { return false }
	bounded = false
	log = nil
	if _, err := c.ThreadsRTLong(context.Background(), jsonx.NewObject()); err != nil || strings.Join(log, " ") != "handover push" {
		t.Fatalf("ThreadsRTLong: %v %v", log, err)
	}
}
