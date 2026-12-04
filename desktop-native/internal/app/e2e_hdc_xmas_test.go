//go:build e2e

package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestE2EHdcXmas: on Christmas, a herdr chat where someone says Merry
// Christmas snows as an Alma thread with the marker does, with snow on the
// composer and the stocking under the reply; the stocking's snow toggle
// stops it.
func TestE2EHdcXmas(t *testing.T) {
	cvXmasNow = func() time.Time { return time.Date(2026, 12, 25, 12, 0, 0, 0, time.Local) }
	t.Cleanup(func() { cvXmasNow = time.Now })
	cvLocalPath = func() string { return t.TempDir() + "/local.json" }
	hdcE2EOverlay = func(a *App, c *ui.Context, pl *theme.Palette) { a.cvSnowfall(c, pl) }
	t.Cleanup(func() { hdcE2EOverlay = nil })
	for _, dark := range []bool{false, true} {
		hdcE2EFixture = func(fx *hdcFixture) {
			var chat map[string]any
			_ = json.Unmarshal(fx.Chats["p2"], &chat)
			page, _ := chat["page"].(map[string]any)
			page["items"] = []any{
				map[string]any{"id": "u1", "kind": "user", "text": "Merry Christmas! Anything left on the release checklist?", "time": "2026-12-25T09:00:00Z"},
				map[string]any{"id": "a1", "kind": "assistant", "text": "Merry Christmas! 🎄 Nothing urgent: the build is green and the notes are drafted. Enjoy the day.", "time": "2026-12-25T09:01:00Z"},
			}
			fx.Chats["p2"], _ = json.Marshal(chat)
		}
		t.Cleanup(func() { hdcE2EFixture = nil })
		e := hdcE2ESetup(t, dark)
		e.cur = "p2"
		e.tt.Frame()
		e.until(t, "reply", func() bool { return e.tt.HasText("Enjoy the day.") })
		e.idle(1500 * time.Millisecond)
		x := e.a.cvXmas()
		if !e.a.cvIsSnowing() {
			t.Fatalf("the Christmas chat is not snowing: %+v", x.hd)
		}
		if !e.tt.HasText("Merry") {
			t.Fatalf("no stocking under the reply")
		}
		shot(t, e.tt, "hdc-xmas-1-snow-"+artScheme(dark))
		e.a.cvXmasToggleEffect()
		e.idle(300 * time.Millisecond)
		if e.a.cvIsSnowing() {
			t.Fatalf("the snow toggle did not stop the snow")
		}
		shot(t, e.tt, "hdc-xmas-2-nosnow-"+artScheme(dark))
		e.a.cvXmasToggleEffect()
	}
	// A chat with no greeting does not snow.
	hdcE2EFixture = nil
	e := hdcE2ESetup(t, false)
	e.cur = "p2"
	e.tt.Frame()
	e.idle(1500 * time.Millisecond)
	if e.a.cvIsSnowing() {
		t.Fatalf("a chat with no greeting snows")
	}
}
