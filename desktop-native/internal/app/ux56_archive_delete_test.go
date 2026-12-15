package app

import (
	"encoding/json"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The Archived list deletes a thread as the sidebar does: hover shows
// Delete beside Unarchive, the first click arms it, the second deletes it
// with Undo; the row leaves the list.
func TestUx56ArchiveDelete(t *testing.T) {
	arch, _ := json.Marshal(map[string]any{"gtdStatus": "archived"})
	for _, dark := range []bool{false, true} {
		a, _ := liveApp()
		a.settingsTree = map[string]any{}
		a.sidebarMode = "chrono"
		now := time.Now().UTC().Format(time.RFC3339)
		a.threads = append(a.threads,
			api.Thread{ID: "x1", Title: "Old migration plan", Metadata: arch, UpdatedAt: now},
			api.Thread{ID: "x2", Title: "Scratch: regex for log lines", Metadata: arch, UpdatedAt: now},
			api.Thread{ID: "x3", Title: "Release notes draft", Metadata: arch, UpdatedAt: now})
		ux38Shelf.open = false
		tt := ui.NewTester(a.View, 1100, 760)
		tt.SetScale(2)
		tt.SetDark(dark)
		frames := func() {
			for i := 0; i < 20; i++ {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
		}
		snap := func(name string) {
			dir := os.Getenv("UX56_SHOTS")
			if dir == "" {
				return
			}
			if dark {
				name += "-dark"
			}
			f, _ := os.Create(dir + "/" + name + ".png")
			png.Encode(f, tt.Image())
			f.Close()
		}
		frames()
		if err := tt.Click("Archived 3"); err != nil {
			t.Fatalf("no Archived pill: %v", tt.Texts())
		}
		frames()
		tt.Move(0, 0)
		frames()
		r, ok := tt.Find("Scratch: regex for log lines")
		if !ok {
			t.Fatalf("list not open: %v", tt.Texts())
		}
		nextRest, ok := tt.Find("Release notes draft")
		if !ok {
			t.Fatalf("next row missing: %v", tt.Texts())
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		frames()
		dels := tt.FindAll("Delete")
		if len(dels) != 1 {
			t.Fatalf("hover shows %d Delete buttons", len(dels))
		}
		hovR, _ := tt.Find("Scratch: regex for log lines")
		nextHov, _ := tt.Find("Release notes draft")
		if hovR.H != r.H || nextHov.Y != nextRest.Y {
			t.Fatalf("hover shifted archive row: rest=(h=%v nextY=%v) hover=(h=%v nextY=%v)", r.H, nextRest.Y, hovR.H, nextHov.Y)
		}
		snap("ux56-1-hover")
		d := dels[0]
		tt.Move(d.X+d.W/2, d.Y+d.H/2)
		frames()
		tt.ClickAt(d.X+d.W/2, d.Y+d.H/2)
		frames()
		if a.armedDelete != "x2" || a.threadByID("x2") == nil {
			t.Fatalf("first click: armed %q", a.armedDelete)
		}
		armR, _ := tt.Find("Scratch: regex for log lines")
		nextArm, _ := tt.Find("Release notes draft")
		if armR.H != r.H || nextArm.Y != nextRest.Y {
			t.Fatalf("armed delete shifted archive row: rest=(h=%v nextY=%v) armed=(h=%v nextY=%v)", r.H, nextRest.Y, armR.H, nextArm.Y)
		}
		snap("ux56-2-armed")
		b, ok := tt.Find("Click again to confirm")
		if !ok {
			t.Fatal("not armed on screen")
		}
		tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
		for i := 0; i < 5; i++ {
			frames()
		}
		if a.threadByID("x2") != nil {
			t.Fatal("second click did not delete")
		}
		if !tt.HasText("Thread deleted") || !tt.HasText("Archived 2") {
			t.Fatalf("after delete: %v", tt.Texts())
		}
		if l := a.ux38List(); !ux38Shelf.open || len(l) != 2 || len(tt.FindAll("Scratch: regex for log lines")) > 1 { // the toast names it
			t.Fatalf("list: open %v, %d left", ux38Shelf.open, len(l))
		}
		snap("ux56-3-deleted")
		ux38Shelf.open = false
	}
}
