package computeruse

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type laneRig struct {
	f       *fakeDaemon
	l       *Lanes
	mu      sync.Mutex
	ensures []bool
	dials   int
	refuse  func(n int) bool
}

func newLaneRig(t *testing.T) *laneRig {
	r := &laneRig{f: startFake(t)}
	r.l = &Lanes{
		GOOS: "darwin",
		Ensure: func(_ context.Context, stale bool) (string, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.ensures = append(r.ensures, stale)
			return r.f.path, nil
		},
		Dial: func(path string) (net.Conn, error) {
			r.mu.Lock()
			r.dials++
			n, refuse := r.dials, r.refuse
			r.mu.Unlock()
			if refuse != nil && refuse(n) {
				return nil, errors.New("connect ECONNREFUSED")
			}
			return net.DialTimeout("unix", path, time.Second)
		},
	}
	t.Cleanup(r.l.Close)
	return r
}

func (r *laneRig) conns() int {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	return r.f.conns
}

func fakeArgs(fake string) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("fake", fake)
	return o
}

func laneErr(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("not an *Error: %v", err)
	}
	return e
}

func TestLanesEachLaneItsOwnConnection(t *testing.T) {
	r := newLaneRig(t)
	ctx := context.Background()
	for _, lane := range []string{"", "input", "aside", "input", ""} {
		v, err := r.l.Call(ctx, lane, "ping", jsonx.NewObject(), time.Second)
		if err != nil {
			t.Fatal(lane, err)
		}
		if o, _ := jsonx.AsObject(v); o.Val("cmd") != "ping" {
			t.Fatalf("%s: %v", lane, v)
		}
	}
	if n := r.conns(); n != 3 {
		t.Fatalf("%d connections", n)
	}
	if len(r.ensures) != 1 || r.ensures[0] {
		t.Fatalf("ensures %v", r.ensures)
	}
}

// A slow capture on the shared connection does not hold the pointer up.
func TestLanesInputNotBehindShared(t *testing.T) {
	r := newLaneRig(t)
	ctx := context.Background()
	if _, err := r.l.Call(ctx, "input", "ping", nil, time.Second); err != nil {
		t.Fatal(err)
	}
	slow := make(chan error, 1)
	go func() {
		_, err := r.l.Call(ctx, "", "shot_display", fakeArgs("sleep"), time.Second)
		slow <- err
	}()
	time.Sleep(30 * time.Millisecond)
	start := time.Now()
	if _, err := r.l.Call(ctx, "input", "remote_input", nil, time.Second); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("input waited %v", d)
	}
	if err := <-slow; err != nil {
		t.Fatal(err)
	}
}

func TestLanesFallBackToShared(t *testing.T) {
	r := newLaneRig(t)
	r.refuse = func(n int) bool { return n >= 2 }
	if _, err := r.l.Call(context.Background(), "aside", "remote_scroll_info", nil, time.Second); err != nil {
		t.Fatal(err)
	}
	if n := r.conns(); n != 1 {
		t.Fatalf("%d connections", n)
	}
}

func TestLanesErrors(t *testing.T) {
	r := newLaneRig(t)
	ctx := context.Background()
	_, err := r.l.Call(ctx, "", "shot_window", fakeArgs(`error:,"error":{"code":"window_closed","message":"window 42 was closed","hint":"pick another"}`), time.Second)
	if e := laneErr(t, err); e.Code != "window_closed" || e.Message != "window 42 was closed" || e.Hint != "pick another" || e.Retryable() {
		t.Fatalf("%+v", e)
	}
	_, err = r.l.Call(ctx, "", "shot_display", fakeArgs("sleep"), 50*time.Millisecond)
	if e := laneErr(t, err); e.Code != "timeout" || e.Message != "computer-use shot_display timed out after 50ms" || !e.Retryable() {
		t.Fatalf("%+v", e)
	}
	// The caller's ctx: this request alone, the connection keeps serving.
	cctx, cancel := context.WithCancel(ctx)
	time.AfterFunc(30*time.Millisecond, cancel)
	_, err = r.l.Call(cctx, "session", "session_state", fakeArgs("sleep"), time.Second)
	if e := laneErr(t, err); e.Code != "aborted" || e.Message != "computer-use session_state was cancelled" {
		t.Fatalf("%+v", e)
	}
	_, err = r.l.Call(cctx, "session", "session_state", nil, time.Second)
	if e := laneErr(t, err); e.Code != "aborted" {
		t.Fatalf("%+v", e)
	}
	if _, err := r.l.Call(ctx, "session", "session_state", nil, time.Second); err != nil {
		t.Fatal(err)
	}
	// The daemon hangs up: that request hears it, the next one reopens.
	_, err = r.l.Call(ctx, "input", "remote_input", fakeArgs("close"), time.Second)
	if e := laneErr(t, err); e.Code != "helper_disconnected" || !e.Retryable() {
		t.Fatalf("%+v", e)
	}
	if _, err := r.l.Call(ctx, "input", "remote_input", nil, time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestLanesEnsure(t *testing.T) {
	r := newLaneRig(t)
	gone := filepath.Join(t.TempDir(), "gone.sock")
	r.l.Ensure = func(_ context.Context, stale bool) (string, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.ensures = append(r.ensures, stale)
		if !stale {
			return gone, nil // a daemon that went away meanwhile
		}
		return r.f.path, nil
	}
	if _, err := r.l.Call(context.Background(), "", "ping", nil, time.Second); err != nil {
		t.Fatal(err)
	}
	if len(r.ensures) != 2 || r.ensures[0] || !r.ensures[1] {
		t.Fatalf("ensures %v", r.ensures)
	}

	r.l.Ensure = func(context.Context, bool) (string, error) {
		return "", &Error{Code: "helper_missing", Message: "Alma Computer Use helper not found."}
	}
	r.l.Close()
	r.l = &Lanes{GOOS: "darwin", Ensure: r.l.Ensure}
	_, err := r.l.Call(context.Background(), "input", "remote_input", nil, time.Second)
	if e := laneErr(t, err); e.Code != "helper_missing" {
		t.Fatalf("%+v", e)
	}
	r.l.Ensure = func(context.Context, bool) (string, error) {
		return "", errors.New("Failed to spawn computer-use daemon: no")
	}
	_, err = r.l.Call(context.Background(), "", "ping", nil, time.Second)
	if e := laneErr(t, err); e.Code != "helper_unreachable" || e.Message != "Failed to spawn computer-use daemon: no" {
		t.Fatalf("%+v", e)
	}
	r.l.Ensure = func(context.Context, bool) (string, error) { return gone, nil }
	_, err = r.l.Call(context.Background(), "", "ping", nil, time.Second)
	if e := laneErr(t, err); e.Code != "helper_unreachable" {
		t.Fatalf("%+v", e)
	}
}

func TestLanesPlatformAndClose(t *testing.T) {
	r := newLaneRig(t)
	r.l.GOOS = "linux"
	_, err := r.l.Call(context.Background(), "", "ping", nil, time.Second)
	if e := laneErr(t, err); e.Code != "unsupported_platform" || e.Message != UnsupportedPlatformMessage {
		t.Fatalf("%+v", e)
	}
	r.l.GOOS = "darwin"
	if _, err := r.l.Call(context.Background(), "input", "ping", nil, time.Second); err != nil {
		t.Fatal(err)
	}
	r.l.Close()
	_, err = r.l.Call(context.Background(), "input", "ping", nil, time.Second)
	if e := laneErr(t, err); e.Code != "helper_stopped" {
		t.Fatalf("%+v", e)
	}
}
