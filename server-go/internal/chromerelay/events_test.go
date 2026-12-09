package chromerelay

import (
	"fmt"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G198: the extension's cdp_event frames reach Go's listeners. The
// extension is a fake on the relay socket.
func TestG198CDPEvents(t *testing.T) {
	f := newFixture(t, Config{})
	e := connected(t, f)
	var mu sync.Mutex
	var got []string
	add := func(s string) {
		mu.Lock()
		got = append(got, s)
		mu.Unlock()
	}
	seen := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
	off := f.hub.OnCDPEvent("Page.screencastFrame", func(p any, tab float64, hasTab bool) {
		o, _ := jsonx.AsObject(p)
		add(fmt.Sprintf("a %v %v %v", tab, hasTab, o != nil && o.Val("data") == "x"))
	})
	// A listener that fails does not keep the others from hearing it.
	f.hub.OnCDPEvent("Page.screencastFrame", func(any, float64, bool) { panic("listener") })
	f.hub.OnCDPEvent("Page.screencastFrame", func(p any, tab float64, hasTab bool) {
		add(fmt.Sprintf("b %v %v", tab, isUndef(p)))
	})
	e.send(`{"type":"cdp_event","method":"Page.screencastFrame","tabId":7,"params":{"data":"x"}}`)
	e.send(`{"type":"cdp_event","method":"Page.loadEventFired","tabId":7}`)
	e.send(`{"type":"cdp_event","method":"Page.screencastFrame","tabId":"7"}`)
	waitFor(t, "events", func() bool { return len(seen()) == 4 })
	if fmt.Sprint(seen()) != "[a 7 true true b 7 false a 0 false false b 0 true]" {
		t.Fatal(seen())
	}
	off()
	e.send(`{"type":"cdp_event","method":"Page.screencastFrame","tabId":8}`)
	waitFor(t, "event", func() bool { return len(seen()) == 5 })
	if s := seen(); s[4] != "b 8 true" {
		t.Fatal(s)
	}
	// The hub still answers requests after a listener's panic.
	done := make(chan error, 1)
	go func() { _, err := f.hub.Request("tabs.list", nil); done <- err }()
	req, err := e.read()
	if err != nil {
		t.Fatal(err)
	}
	for req.Val("type") == "pong" || req.Val("method") != "tabs.list" {
		if req, err = e.read(); err != nil {
			t.Fatal(err)
		}
	}
	e.send(fmt.Sprintf(`{"id":%q,"result":[]}`, req.Val("id")))
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A paired phone removed: the hooks close their sockets too.
func TestG198ClosePhonesHook(t *testing.T) {
	f := newFixture(t, Config{})
	var calls []string
	f.hub.OnClosePhones(func(code int, reason string) { calls = append(calls, fmt.Sprintf("%d %s", code, reason)) })
	f.hub.ClosePhones(4001, "phone removed")
	if fmt.Sprint(calls) != "[4001 phone removed]" {
		t.Fatal(calls)
	}
}
