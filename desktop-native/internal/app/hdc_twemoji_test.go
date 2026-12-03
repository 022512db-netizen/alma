package app

// herdr's conversation draws emoji as Twemoji, as Alma's messages do
// (pol_twemoji.go): its replies, notes, thinking and what was typed, not
// the system's color font.

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func TestHdcMarkdownTwemoji(t *testing.T) {
	a := New()
	t.Cleanup(a.Close)
	src := "Ship it 🚀 now 👍🏽, the 🇯🇵 build too."
	for _, name := range []string{"reply", "note", "dialogRes", "think", "user"} {
		t.Run(name, func(t *testing.T) {
			var sel ui.TextSelection
			tt := ui.NewTester(func(c *ui.Context) {
				md := a.hdcMarkdown(a.palette(c))
				o := map[string]*markdown.Options{"reply": &md.reply, "note": &md.note,
					"dialogRes": &md.dialogRes, "think": &md.think, "user": &md.user}[name]
				ui.Column(c).Fill().Padding(20).Selectable().Children(func() { markdown.View(c, src, o) })
				sel, _ = c.TextSelection()
			}, 800, 300)
			for range 3 {
				tt.Frame()
				tt.Advance(400 * time.Millisecond)
			}
			r, ok := tt.Find(src)
			if !ok {
				t.Fatalf("not shown: %q", tt.Texts())
			}
			tt.Press(r.X+1, r.Y+r.H/2)
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			tt.Move(r.X+r.W-1, r.Y+r.H/2)
			tt.Release(r.X+r.W-1, r.Y+r.H/2)
			tt.Frame()
			tt.Frame()
			objects := 0
			for _, p := range sel.Parts {
				objects += strings.Count(p.Text, "￼")
			}
			if objects < 3 {
				t.Errorf("lays out %d objects, want the 3 emoji as Twemoji: %+v", objects, sel.Parts)
			}
		})
	}
}
