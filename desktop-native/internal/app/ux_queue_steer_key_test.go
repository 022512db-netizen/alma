package app

// ⌘↩ in a queued message's edit steers the edited text into the running
// response (after T3Code); ↩ only saves it.

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestQueueEditCmdEnterSteers(t *testing.T) {
	a, _ := liveApp()
	a.defaultModel = "p:m"
	id := a.current
	a.handleEvent(ev("message_added", mustMsg("m1", "user", "hello", 0)))
	tt := ui.NewTester(a.View, 1100, 760)
	a.cmp.queue[id] = []*cmpQueued{{id: "q1", content: "first"}, {id: "q2", content: "second"}}
	a.generating[id] = true
	a.socket = &api.Socket{} // not connected: the send is only recorded
	var mu sync.Mutex
	var sent []string
	api.Gb1OnSend = func(_ *api.Socket, typ string, data any) {
		b, _ := json.Marshal(data)
		mu.Lock()
		sent = append(sent, typ+" "+string(b))
		mu.Unlock()
	}
	t.Cleanup(func() { api.Gb1OnSend = nil })
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	edit := func() {
		tt.Key(ui.Alt, ui.KeyUp)
		tt.Frame()
		tt.Frame()
		tt.Type("!")
		tt.Frame()
	}
	// ↩: saved, still queued.
	edit()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if q := a.cmp.queue[id]; len(q) != 2 || q[1].content != "second!" || a.cmp.editID != "" {
		t.Fatalf("↩ in the edit: queue %v, editing %q", len(q), a.cmp.editID)
	}
	// ⌘↩: saved and steered, out of the queue.
	a.cmp.editID, a.cmp.editText = "q2", "second!"
	tt.Frame()
	tt.Frame()
	tt.Type("?")
	tt.Frame()
	if a.cmp.editText != "second!?" {
		t.Fatalf("the edit has %q", a.cmp.editText)
	}
	mu.Lock()
	if len(sent) != 0 {
		t.Fatalf("↩ sent %v", sent)
	}
	mu.Unlock()
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	ok := false
	for range 200 {
		mu.Lock()
		for _, s := range sent {
			if strings.HasPrefix(s, "steer_generation ") && strings.Contains(s, "second!?") {
				ok = true
			}
		}
		mu.Unlock()
		if ok {
			break
		}
		tt.Frame()
	}
	if !ok {
		t.Fatalf("⌘↩ in the edit steered nothing; sent %v", sent)
	}
}
