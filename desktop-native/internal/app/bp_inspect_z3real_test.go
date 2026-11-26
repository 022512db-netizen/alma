//go:build z3real

package app

import (
	"strings"
	"testing"
	"time"
)

// Select element on a real engine, end to end: the picker is injected
// into the page, an element is clicked and described, Send is pressed,
// and the poll hands the report to the composer's send (soulz: picking
// an element and sending did nothing — it never reached the chat).
func TestZ3RealInspectSendReachesComposer(t *testing.T) {
	_, _, u := z3RealSetup(t)
	posted := make(chan func(), 1024)
	a := New()
	a.post = func(fn func()) { posted <- fn }
	a.current = ""
	tab := &bpTab{id: "z3-inspect", url: u, title: "Z3", view: z3RealView}
	b := a.bpS()

	drain := func(what string, d time.Duration, cond func() bool) {
		t.Helper()
		deadline := time.After(d)
		for !cond() {
			select {
			case fn := <-posted:
				fn()
			case <-deadline:
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	pageHas := func(js string) func() bool {
		return func() bool {
			v, _ := z3RealView.Page().Eval(js)
			return v == true
		}
	}

	a.bpSetInspect(tab, true)
	drain("the picker", 10*time.Second, pageHas(`!!window.__almaIabInspect && !!document.querySelector('.alma-eip-input')`))

	// Click the box, as a user picks it, then describe the change and Send.
	if _, err := z3RealView.Page().Eval(`const el = document.getElementById('box'); const r = el.getBoundingClientRect();
const o = { bubbles: true, cancelable: true, clientX: r.x + 20, clientY: r.y + 20, button: 0 };
el.dispatchEvent(new MouseEvent('mousemove', o));
el.dispatchEvent(new MouseEvent('click', o));
const ta = document.querySelector('.alma-eip-input'); ta.value = 'make it blue'; ta.dispatchEvent(new Event('input'));
document.querySelector('.alma-eip-primary').click();
return true`); err != nil {
		t.Fatal(err)
	}

	sent := func() bool {
		for _, it := range a.toasts {
			// No server in this test: cmpSubmit answers "not connected",
			// which proves the pick reached the composer's send.
			if strings.Contains(it.title, "Not connected") {
				return true
			}
		}
		return false
	}
	drain("the pick to reach the composer's send", 20*time.Second, sent)
	if b.inspecting {
		t.Error("the inspect session is still on after Send")
	}
	if v, _ := z3RealView.Page().Eval(`!!window.__almaIabInspect || !!document.querySelector('.alma-eip-input')`); v != false {
		t.Errorf("the picker is still in the page: %v", v)
	}
}
