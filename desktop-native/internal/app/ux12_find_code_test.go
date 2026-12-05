package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Find marks a match in a code block, and steps onto it and past it
// (Discord: tangcuyu): a code block's matches were counted but never
// drawn, so with one before it the current mark of every later match in
// the message landed nowhere, and the view never moved to it.
func TestFindMarksCodeBlocks(t *testing.T) {
	a, ts := liveApp()
	var code strings.Builder
	for i := 0; i < 40; i++ {
		if i == 35 {
			code.WriteString("./deploy.sh --prod\n")
			continue
		}
		fmt.Fprintf(&code, "echo step %d\n", i)
	}
	a.handleEvent(ev("message_added", mustMsg("u0", "user", "How do I deploy?", 0)))
	a.handleEvent(ev("message_added", mustMsg("a0", "assistant",
		"Run it:\n\n```sh\ndeploy --dry-run\n```\n\nThen:\n\n```sh\n"+code.String()+"```\n\nThe deploy takes a minute.", 1)))
	tt := ui.NewTester(a.View, 1200, 800)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(3)
	if !a.findKey(false) {
		t.Fatal("no find bar")
	}
	frames(2)
	tt.Type("deploy")
	frames(4)
	if n := len(a.find.hits); n != 4 {
		t.Fatalf("hits = %d, want 4", n)
	}
	for a.find.idx != 0 {
		a.findStep(ts, -1)
	}
	frames(6)
	keys := map[string]bool{}
	for k := 0; k < 4; k++ {
		if k > 0 {
			a.findStep(ts, 1)
			frames(6)
		}
		if a.find.reveal {
			t.Fatalf("match %d (%+v) was never drawn as the current one", k, a.find.hits[a.find.idx])
		}
		keys[a.find.revealKey] = true
	}
	if len(keys) != 4 {
		t.Fatalf("the current mark sat in %d places for 4 matches: %v", len(keys), keys)
	}
}
