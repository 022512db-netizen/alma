package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

type testBrIabPage struct {
	url     string
	reloads int
}

func (p *testBrIabPage) Eval(string) (any, error)  { return "Title", nil }
func (p *testBrIabPage) LoadURL(u string) error    { p.url = u; return nil }
func (p *testBrIabPage) URL() string               { return p.url }
func (p *testBrIabPage) CanGoBack() bool           { return false }
func (p *testBrIabPage) CanGoForward() bool        { return false }
func (p *testBrIabPage) GoBack()                   {}
func (p *testBrIabPage) GoForward()                {}
func (p *testBrIabPage) Reload()                   { p.reloads++ }
func (p *testBrIabPage) Capture() ([]byte, error)  { return nil, nil }
func (p *testBrIabPage) PDF() ([]byte, error)      { return nil, nil }

func TestBrIabBoundSurvivesThreadSwitchWithLiveUserTab(t *testing.T) {
	a := New()
	a.post = func(fn func()) { fn() }

	// Thread A opens a user-owned browser tab with a live page.
	a.current = "th-a"
	s := a.artS()
	s.open = true
	s.tab = artTabPreview
	s.wsID = "ws-a"
	s.threadID = "th-a"

	w := a.bpWorkspace("ws-a")
	tab := a.bpOpenURL(w, "https://example.com/a", "user")
	page := &testBrIabPage{url: tab.url}
	a.brIab().fakes[tab.id] = page

	if bound := a.brIabBound(); len(bound) != 1 || bound[0].key != "ws-a" {
		t.Fatalf("bound while dock open = %+v, want [ws-a]", bound)
	}

	// Switch to Thread B: dock closes (s.open=false), workspace changes.
	a.current = "th-b"
	s.open = false
	s.wsID = "ws-b"
	s.threadID = "th-b"

	// Live page in ws-a MUST stay bound so reload/info do not 500.
	bound := a.brIabBound()
	if len(bound) != 1 || bound[0].key != "ws-a" || bound[0].tab != tab {
		t.Fatalf("bound after thread switch = %+v, want [ws-a]", bound)
	}

	code, out := a.brIabHandle(api.BrIabRequest{Op: "reload", Body: json.RawMessage(`{}`)})
	if code != 200 || page.reloads != 1 {
		t.Fatalf("reload after thread switch = %d %v (reloads=%d), want 200 and reloads=1", code, out, page.reloads)
	}

	// Once the tab's page is gone (closed/slept), it is no longer bound.
	delete(a.brIab().fakes, tab.id)
	if bound := a.brIabBound(); len(bound) != 0 {
		t.Fatalf("bound after page dropped = %+v, want empty", bound)
	}
}

func TestBrIabRebuildOpClearsDeadTab(t *testing.T) {
	a := New()
	a.post = func(fn func()) { fn() }

	w := a.bpWorkspace("ws-r")
	tab := a.bpOpenURL(w, "https://example.com/r", "user")
	tab.dead = true
	a.brIab().fakes[tab.id] = &testBrIabPage{url: tab.url}

	code, _ := a.brIabHandle(api.BrIabRequest{Op: "rebuild", Body: json.RawMessage(`{"workspace":"ws-r"}`)})
	if code != 200 {
		t.Fatalf("rebuild status = %d, want 200", code)
	}
	if tab.dead {
		t.Fatal("rebuild op did not clear tab.dead")
	}
}
