package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Reply sits among a finished message's hover actions and quotes it in the
// composer; a reply still streaming has none.
func TestUx24Reply(t *testing.T) {
	a, ts := liveApp()
	ts.data.Messages = append(ts.data.Messages, mustMsg("u1", "user", "hi", 0), mustMsg("a1", "assistant", "Hello there", 1))
	p := theme.Light()
	btn := ghostIcon{w: iconBtn, radius: radiusXl, icon: 9.8, fg: p.MutedForeground, hoverBg: p.Muted.Alpha(.5)}
	tt := ui.NewTester(func(c *ui.Context) { a.ux24ReplyButton(c, p, ts, &ts.data.Messages[1], btn) }, 200, 60)
	tt.Frame()
	if err := tt.Click("Reply"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if rt := a.n3aS().pending["t1"]; rt == nil {
		t.Fatal("Reply didn't quote the message")
	}
	a.generating["t1"] = true
	tt.Frame()
	if _, ok := tt.Find("Reply"); ok {
		t.Fatal("a streaming reply offers Reply")
	}
}
