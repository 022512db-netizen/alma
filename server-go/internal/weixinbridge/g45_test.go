package weixinbridge

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// g45Rig is an owned service over settings held in memory, Node recorded.
type g45Rig struct {
	s     *Service
	mu    sync.Mutex
	st    string
	calls int
}

func newG45Rig(t *testing.T, owned bool, settings string) *g45Rig {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	r := &g45Rig{st: settings}
	r.s = New(Config{
		Settings: func(context.Context) (*jsonx.Object, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			v, err := jsonx.Parse([]byte(r.st))
			if err != nil {
				return nil, err
			}
			o, _ := jsonx.AsObject(v)
			return o, nil
		},
		RT: func(context.Context, *jsonx.Object) (*jsonx.Object, error) {
			r.mu.Lock()
			r.calls++
			r.mu.Unlock()
			return obj("ok", true), nil
		},
		Logf:    t.Logf,
		BotInGo: true,
		DataDir: t.TempDir(),
		Owned:   owned,
	})
	t.Cleanup(r.s.Close)
	return r
}

func (r *g45Rig) set(st string) {
	r.mu.Lock()
	r.st = st
	r.mu.Unlock()
}

func (r *g45Rig) running() *Bot {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return r.s.bots[OwnedID]
}

func (r *g45Rig) count() int {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return len(r.s.bots)
}

func parseObj(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := jsonx.AsObject(v)
	return o
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// G45: Go starts its own bot at boot when weixin.enabled, restarts it when
// the weixin section changes, and never asks Node.
func TestOwnedLifecycleG45(t *testing.T) {
	r := newG45Rig(t, true, `{"weixin":{"enabled":false}}`)
	if !r.s.Owned() {
		t.Fatal("not owned")
	}
	r.s.Boot()
	if r.count() != 0 || r.s.Status().Val("running") != false {
		t.Fatalf("disabled boot: %d bots", r.count())
	}

	r.set(`{"weixin":{"enabled":true,"defaultModel":"p:a"}}`)
	r.s.Boot()
	b := r.running()
	if b == nil || r.count() != 1 || r.s.Transport() == nil {
		t.Fatal("enabled boot made no bot")
	}

	// A write that leaves weixin as it was: no restart.
	same := parseObj(t, `{"weixin":{"enabled":true,"defaultModel":"p:a"},"x":1}`)
	r.s.SettingsWritten(parseObj(t, `{"weixin":{"enabled":true,"defaultModel":"p:a"}}`), same)
	time.Sleep(50 * time.Millisecond)
	if r.running() != b {
		t.Fatal("restarted on an unchanged weixin")
	}

	// A changed weixin: a new bot under the same id.
	r.set(`{"weixin":{"enabled":true,"defaultModel":"p:b"}}`)
	r.s.SettingsWritten(same, parseObj(t, `{"weixin":{"enabled":true,"defaultModel":"p:b"}}`))
	eventually(t, "restart", func() bool { nb := r.running(); return nb != nil && nb != b })
	if b.ctx.Err() == nil {
		t.Fatal("the old bot kept running")
	}

	// Disabled: the restart stops it and starts nothing.
	r.set(`{"weixin":{"enabled":false}}`)
	r.s.SettingsWritten(parseObj(t, `{"weixin":{"enabled":true,"defaultModel":"p:b"}}`), parseObj(t, `{"weixin":{"enabled":false}}`))
	eventually(t, "stop", func() bool { return r.count() == 0 && r.s.Transport() == nil })

	// A falsy weixin (removed) restarts nothing, as Boolean(merged.weixin).
	r.set(`{"weixin":{"enabled":true}}`)
	r.s.SettingsWritten(parseObj(t, `{"weixin":{"enabled":true}}`), parseObj(t, `{"weixin":null}`))
	time.Sleep(50 * time.Millisecond)
	if r.count() != 0 {
		t.Fatal("a falsy weixin restarted the bot")
	}

	// The QR login's start: a bot when none runs, the same one after.
	r.s.LoginStart()
	lb := r.running()
	if lb == nil {
		t.Fatal("LoginStart made no bot")
	}
	r.s.LoginStart()
	if r.running() != lb || r.count() != 1 {
		t.Fatal("LoginStart replaced a running bot")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.calls != 0 {
		t.Fatalf("Node was asked %d times", r.calls)
	}
}

// Not owned (Node's lifecycle, or the transport in Node): Boot and
// SettingsWritten do nothing.
func TestNotOwnedG45(t *testing.T) {
	r := newG45Rig(t, false, `{"weixin":{"enabled":true}}`)
	r.s.Boot()
	r.s.SettingsWritten(nil, parseObj(t, `{"weixin":{"enabled":true}}`))
	time.Sleep(50 * time.Millisecond)
	if r.s.Owned() || r.count() != 0 {
		t.Fatal("an unowned bot started")
	}
	t.Setenv(EnvNodeBot, "1")
	if OwnedEnabled() {
		t.Fatal("kill switch")
	}
}
