package app

import "testing"

// A reply that failed out of sight leaves a red mark, not the sky one; the
// thread's opening or its next turn clears it, and a failure in front of
// the user marks nothing.
func TestUx26FailedBadge(t *testing.T) {
	a, _ := liveApp()
	a.current = ""
	a.handleEvent(ev("generation_error", map[string]any{"threadId": "t1", "error": "rate limited"}))
	if !a.unread["t1"] || !a.ux26Failed("t1") {
		t.Fatal("a failure out of sight left no failed mark")
	}
	if a.ux26DotTip("t1") == a.ux26DotTip("t2") {
		t.Fatal("the failed dot reads as a finished one")
	}
	a.handleEvent(ev("thread_generating", map[string]any{"id": "t1", "isGenerating": true}))
	if a.ux26Failed("t1") {
		t.Fatal("a new turn kept the failed mark")
	}
	a.handleEvent(ev("thread_generating", map[string]any{"id": "t1", "isGenerating": false}))
	a.handleEvent(ev("generation_completed", map[string]any{"threadId": "t1"}))
	if !a.unread["t1"] || a.ux26Failed("t1") {
		t.Fatal("a finished turn after a failure isn't a plain unread mark")
	}

	a.handleEvent(ev("generation_error", map[string]any{"threadId": "t1", "error": "x"}))
	a.openThread("t1")
	if a.ux26Failed("t1") {
		t.Fatal("opening the thread kept the failed mark")
	}

	a.w8().focused = true
	a.handleEvent(ev("generation_error", map[string]any{"threadId": "t1", "error": "x"}))
	if a.unread["t1"] {
		t.Fatal("a failure in front of the user marked the thread")
	}
}
