package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestUx22Awake: the computer is held awake from the first reply that
// starts to the last that ends, once, and let go on Close.
func TestUx22Awake(t *testing.T) {
	held, takes := 0, 0
	defer func(f func() func()) { ux22KeepAwake = f }(ux22KeepAwake)
	ux22KeepAwake = func() func() {
		held++
		takes++
		return func() { held-- }
	}
	a, _ := liveApp()
	gen := func(id string, on bool) {
		b, _ := json.Marshal(map[string]any{"id": id, "isGenerating": on})
		a.update(func() { a.handleEvent(api.Event{Type: "thread_generating", Data: b}) })
	}
	gen("t1", true)
	gen("t2", true)
	if held != 1 || takes != 1 {
		t.Fatalf("two replies running: held %d, taken %d times; want 1, 1", held, takes)
	}
	gen("t1", false)
	if held != 1 {
		t.Fatalf("one reply still running: held %d, want 1", held)
	}
	gen("t2", false)
	if held != 0 {
		t.Fatalf("no reply running: held %d, want 0", held)
	}
	gen("t1", true)
	a.Close()
	if held != 0 || takes != 2 {
		t.Fatalf("after Close: held %d, taken %d times; want 0, 2", held, takes)
	}
}
