package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// After a click in the conversation the page keys scroll it, wherever the
// pointer went next (T3Code #27209).
func TestUx21KeyScroll(t *testing.T) {
	a, ts := liveApp()
	a.defaultModel = "p:m"
	for i := 0; i < 40; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		ts.data.Messages = append(ts.data.Messages, mustMsg(fmt.Sprintf("m%d", i), role, strings.Repeat("word ", 60), i))
	}
	tt := ui.NewTester(a.View, 1200, 800)
	for i := 0; i < 4; i++ {
		tt.Frame()
	}
	if !ts.list.AtEnd() {
		t.Fatal("not at the end")
	}
	r, _ := tt.Find("Hello") // the sidebar row
	tt.ClickAt(800, 300)     // in the conversation
	tt.Frame()
	tt.Move(r.X+5, r.Y+5) // the pointer goes off to the sidebar
	tt.Frame()
	tt.Key(0, ui.KeyPageUp)
	tt.Frame()
	tt.Frame()
	if ts.list.AtEnd() {
		t.Error("PageUp did not scroll the conversation after a click in it")
	}
}
