package app

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Enter on an empty composer continues a turn that failed partway, and
// only then (after T3Code #27079).
func TestEnterOnEmptyContinuesFailedTurn(t *testing.T) {
	a, _ := liveApp()
	a.defaultModel = "p:m"
	id := a.current
	a.handleEvent(ev("message_added", mustMsg("m1", "user", "hello", 0)))
	a.handleEvent(ev("message_added", mustMsg("m2", "assistant", "half an ans", 1)))
	a.socket = &api.Socket{}
	var mu sync.Mutex
	var sent []string
	api.Gb1OnSend = func(_ *api.Socket, typ string, data any) {
		b, _ := json.Marshal(data)
		mu.Lock()
		sent = append(sent, typ+" "+string(b))
		mu.Unlock()
	}
	t.Cleanup(func() { api.Gb1OnSend = nil })
	tt := ui.NewTester(a.View, 1100, 760)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(sent) }

	// No failure: an empty Enter does nothing.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if n := count(); n != 0 {
		t.Fatalf("empty Enter without a failure sent %v", sent)
	}
	if a.ux64CanEnterContinue(id, "") {
		t.Fatal("nothing failed, nothing to continue")
	}

	// The turn failed partway: the hint shows, Enter sends Continue.
	a.state(id).lastError = "stream dropped"
	tt.Frame()
	if a.ux64Placeholder("x", id) == "x" {
		t.Fatal("the placeholder should say Enter continues")
	}
	if a.ux64CanEnterContinue(id, "something typed") {
		t.Fatal("typed text is a message, not a Continue")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	mu.Lock()
	got := strings.Join(sent, "\n")
	mu.Unlock()
	if !strings.Contains(got, "generate_response") || !strings.Contains(got, `Continue`) {
		t.Fatalf("Enter after a failure sent %q", got)
	}

	// While it answers, no Continue.
	a.generating[id] = true
	if a.ux64CanEnterContinue(id, "") {
		t.Fatal("no Continue while generating")
	}
}
