package updatehost

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

type fakeSelf struct {
	asked []string
	gone  bool // CheckAnswer/DownloadAnswer: the caller left
}

func (f *fakeSelf) answer(op string) *jsonx.Object {
	f.asked = append(f.asked, op)
	o := jsonx.NewObject()
	o.Set("self", op)
	return o
}

func (f *fakeSelf) AppInfo() *jsonx.Object { return f.answer("status") }
func (f *fakeSelf) CheckAnswer(context.Context) (*jsonx.Object, bool) {
	return f.answer("check"), !f.gone
}
func (f *fakeSelf) DownloadAnswer(context.Context) (*jsonx.Object, bool) {
	return f.answer("download"), !f.gone
}
func (f *fakeSelf) InstallAnswer() *jsonx.Object { return f.answer("install") }

// G182: with no native host a self-updater answers the four routes before
// the idle fallback; a native host comes first and pauses it (HasHost).
func TestG182SelfUpdater(t *testing.T) {
	f := &fakeSelf{}
	var self SelfUpdater
	idleAsked := 0
	s := &Service{
		Self: func() SelfUpdater { return self },
		Idle: func() (*jsonx.Object, bool) { idleAsked++; return HeadlessAppInfo("0.4.9", "linux", "amd64"), true },
	}
	reg := router.New("")
	s.Register(reg)

	// No updater (nil answer): the idle fallback, as before.
	w, err := do(t, reg, "POST", "/api/update/check", "", local)
	want(t, w, err, 200, `{"status":"unavailable","message":"Native updater host not connected"}`)

	self = f
	for _, c := range []struct{ method, op string }{{"GET", "status"}, {"POST", "check"}, {"POST", "download"}, {"POST", "install"}} {
		w, err := do(t, reg, c.method, "/api/update/"+c.op, "", local)
		want(t, w, err, 200, `{"self":"`+c.op+`"}`)
	}
	if idleAsked != 1 {
		t.Errorf("idle asked %d times", idleAsked)
	}

	// A request that left gets nothing written.
	f.gone = true
	w, err = do(t, reg, "POST", "/api/update/download", "", local)
	if err != nil || w.Body.Len() != 0 {
		t.Errorf("gone: %v %q", err, w.Body)
	}
	f.gone = false

	// A native host answers instead, and pauses the updater.
	if s.HasHost() {
		t.Fatal("host before registering")
	}
	fh := &fakeHost{status: 200, body: `{"host":true}`}
	ns := httptest.NewServer(fh)
	defer ns.Close()
	w, err = do(t, reg, "POST", "/api/update/native-host", `{"url":"`+ns.URL+`","token":"0123456789abcdef"}`, local)
	want(t, w, err, 200, `{"success":true}`)
	if !s.HasHost() {
		t.Fatal("no host after registering")
	}
	n := len(f.asked)
	w, err = do(t, reg, "GET", "/api/update/status", "", local)
	want(t, w, err, 200, `{"host":true}`)
	if len(f.asked) != n {
		t.Error("self asked with a host")
	}
	// The host gone: the updater again.
	ns.Close()
	w, err = do(t, reg, "GET", "/api/update/status", "", local)
	want(t, w, err, 200, `{"self":"status"}`)
	if s.HasHost() {
		t.Error("dropped host still counted")
	}

	// Node owns the group: Node answers, and the updater stays paused.
	s.nodeOwned = true
	if _, err := do(t, reg, "GET", "/api/update/status", "", local); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("Node owns the group: %v", err)
	}
	if !s.HasHost() {
		t.Error("Node-owned group not counted")
	}
}
