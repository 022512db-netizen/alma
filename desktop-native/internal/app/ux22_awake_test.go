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

// TestUx22AwakeSetting: with Keep the computer awake turned off, a reply
// takes no hold, and turning it off mid-reply lets go at once; on again,
// the running reply takes it back.
func TestUx22AwakeSetting(t *testing.T) {
	held := 0
	defer func(f func() func()) { ux22KeepAwake = f }(ux22KeepAwake)
	ux22KeepAwake = func() func() {
		held++
		return func() { held-- }
	}
	a, _ := liveApp()
	set := func(on bool) {
		a.update(func() {
			a.settingsTree = map[string]any{"general": map[string]any{"keepAwakeWhileAgentsWork": on}}
		})
	}
	gen := func(id string, on bool) {
		b, _ := json.Marshal(map[string]any{"id": id, "isGenerating": on})
		a.update(func() { a.handleEvent(api.Event{Type: "thread_generating", Data: b}) })
	}
	if !a.ux22KeepAwakeOn() {
		t.Fatal("keep awake is off by default")
	}
	set(false)
	gen("t1", true)
	if held != 0 {
		t.Fatalf("setting off, a reply running: held %d, want 0", held)
	}
	set(true)
	if held != 1 {
		t.Fatalf("setting back on mid-reply: held %d, want 1", held)
	}
	set(false)
	if held != 0 {
		t.Fatalf("setting off mid-reply: held %d, want 0", held)
	}
	set(true)
	gen("t1", false)
	if held != 0 {
		t.Fatalf("reply ended: held %d, want 0", held)
	}
}

// TestUx22AwakeForPhones: Remote Access's "Keep this computer awake for the
// phone" holds the computer awake with no reply running, and lets go once
// it is turned off (Discord: Lifesign).
func TestUx22AwakeForPhones(t *testing.T) {
	held := 0
	defer func(f func() func()) { ux22KeepAwake = f }(ux22KeepAwake)
	ux22KeepAwake = func() func() {
		held++
		return func() { held-- }
	}
	a, _ := liveApp()
	set := func(on bool) {
		a.update(func() {
			a.settingsTree = map[string]any{"general": map[string]any{"keepAwakeForPhones": on}}
		})
	}
	if a.ux22KeepAwakeForPhones() {
		t.Fatal("keep awake for the phone is on by default")
	}
	set(true)
	if held != 1 {
		t.Fatalf("turned on, no reply running: held %d, want 1", held)
	}
	set(false)
	if held != 0 {
		t.Fatalf("turned off: held %d, want 0", held)
	}
}
