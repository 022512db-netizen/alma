package app

import (
	"bytes"
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// Switching the sidebar from Herdr back to Alma mounts Alma's whole column
// anew. Its first frame must already be the settled one: the toggle's tabs
// in their places with the thumb under one, the open row on its ground.
// The first frame used to draw the tabs centred in halves with no thumb
// and the open row bare, and the next put them right: drawn on screen for
// a refresh (longer, as that frame is the switch's slow one), the whole
// sidebar blinked at every switch.
func TestSidebarSwitchFirstFrameSettled(t *testing.T) {
	for _, mode := range []string{"simple", "project", "gtd"} {
		t.Run(mode, func(t *testing.T) {
			a, _ := liveApp()
			now := time.Now().UTC()
			ws := "w1"
			a.sb.workspaces = []api.Workspace{{ID: ws, Name: "proj", Path: "/src/proj", ShowInList: true, CreatedAt: now.Format(time.RFC3339)}}
			a.threads[0].WorkspaceID = &ws
			for i := range 12 {
				th := api.Thread{ID: fmt.Sprintf("x%d", i), Title: fmt.Sprintf("Thread %d", i),
					UpdatedAt: now.Add(-time.Duration(i+1) * 5 * time.Hour).Format(time.RFC3339)}
				if i%2 == 0 {
					th.WorkspaceID = &ws
				}
				a.threads = append(a.threads, th)
			}
			a.sidebarMode = mode
			a.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", hdmRemote(), hdsPrefs{})
			tt := ui.NewTester(a.View, 900, 640)
			settle := func() {
				for range 4 {
					tt.Advance(200 * time.Millisecond)
					tt.Frame()
				}
			}
			side := func(im *image.RGBA) []byte { // the sidebar's pixels
				w := int(a.sb.width*float32(im.Bounds().Dx())/900) - 2
				var out []byte
				for y := 0; y < im.Bounds().Dy(); y++ {
					o := y * im.Stride
					out = append(out, im.Pix[o:o+w*4]...)
				}
				return out
			}
			settle()
			a.navigate(a.hdsSidePath(true)) // ⌘⇧A
			settle()
			if !a.hdsOn() {
				t.Fatal("Herdr's side did not open")
			}
			herdrSide := side(tt.Image())
			// Back to Alma. The Tester's clock stands still through the
			// frames one call runs, so nothing animates between them: the
			// first frame that is no longer Herdr's must be the last one.
			var frames [][]byte
			tt.OnFrame(func(im *image.RGBA) { frames = append(frames, side(im)) })
			a.navigate(a.hdsSidePath(false))
			tt.Frame()
			tt.OnFrame(nil)
			if a.hdsOn() {
				t.Fatal("Alma's side did not come back")
			}
			last := frames[len(frames)-1]
			for i, f := range frames {
				if bytes.Equal(f, herdrSide) {
					continue
				}
				if !bytes.Equal(f, last) {
					t.Fatalf("frame %d of %d, Alma's first, differs from where it settles", i, len(frames))
				}
				return
			}
			t.Fatal("no frame showed Alma's side")
		})
	}
}
