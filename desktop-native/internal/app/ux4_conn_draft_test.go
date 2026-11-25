package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestUx4ConnDraft: the Reconnecting… pill coming and going keeps the
// composer what it was — its text, its focus and an input method's
// composition (Discord: tangcuyu, Linux over the relay: the chat of
// another computer reconnected every few seconds, and each time what was
// being typed was wiped). The pill used to take a place among the main
// pane's children, so its arrival moved the conversation and the composer
// to new places and they were built afresh.
func TestUx4ConnDraft(t *testing.T) {
	defer func(g time.Duration) { ux4ConnGrace = g }(ux4ConnGrace)
	ux4ConnGrace = 0
	a, _ := liveApp()
	a.defaultModel = "p:m"
	a.client = api.NewClient("http://127.0.0.1:1")
	a.connected = true
	tt := ui.NewTester(a.View, 1200, 800)
	tt.Frame()
	tt.Frame()
	tt.Type("hello over the relay ")
	tt.Frame()
	tt.Compose("nihao", 5)
	tt.Frame()
	for i := 0; i < 4; i++ {
		a.connected = i%2 == 1
		tt.Frame()
		tt.Frame()
		if got := tt.HasText("Reconnecting…"); got == a.connected {
			t.Fatalf("round %d: pill shown %v while connected %v", i, got, a.connected)
		}
		if got := a.draft[a.current]; got != "hello over the relay " {
			t.Fatalf("round %d: draft %q", i, got)
		}
		if on, _ := tt.TextInputActive(); !on {
			t.Fatalf("round %d: the composer lost focus", i)
		}
	}
	// The composition survived: Enter commits it (and does not send).
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := a.draft[a.current]; got != "hello over the relay nihao" {
		t.Fatalf("after commit: draft %q", got)
	}
}
