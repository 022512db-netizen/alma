//go:build e2e

package app

// Copying from a herdr chat: text selected in a reply copies by the
// right-click menu's Copy and by the copy key (Command+C on macOS, Ctrl+C
// on Windows and Linux) (Discord: aicetwo31).

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestE2EHdcCopy(t *testing.T) {
	for _, way := range []string{"menu", "key"} {
		t.Run(way, func(t *testing.T) {
			hdcE2EFixture = func(fx *hdcFixture) { fx.Chats["p2"] = json.RawMessage(hdcCiteFixture) }
			t.Cleanup(func() { hdcE2EFixture = nil })
			e := hdcE2ESetup(t, false)
			e.cur = "p2"
			tt := e.tt
			tt.Frame()
			e.until(t, "the chat", func() bool { return tt.HasText("Then I reran the suite with the retry on and a cold cache.") })
			e.idle(600 * time.Millisecond)
			r := e.find(t, "Then I reran the suite with the retry on and a cold cache.")
			y := r.Y + r.H/2
			tt.Press(r.X+1, y)
			tt.Move(r.X+r.W/2, y)
			tt.Move(r.X+r.W-1, y)
			tt.Release(r.X+r.W-1, y)
			e.idle(300 * time.Millisecond)
			tt.SetClipboard("before")
			if way == "menu" {
				if err := tt.RightClick("Then I reran the suite with the retry on and a cold cache."); err != nil {
					t.Fatal(err)
				}
				e.idle(100 * time.Millisecond)
				items := tt.Menu()
				t.Logf("menu: %v", items)
				if err := tt.ChooseMenuItem("Copy"); err != nil {
					t.Fatalf("%v; menu %v", err, items)
				}
			} else {
				tt.Key(ui.Cmd, ui.KeyC)
			}
			e.idle(200 * time.Millisecond)
			if got := tt.Clipboard(); !strings.Contains(got, "reran the suite") {
				t.Fatalf("%s: clipboard %q", way, got)
			}
		})
	}
}
