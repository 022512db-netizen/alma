package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestMzTaskScrollWheelUpWhileStreaming: a wheel notch up in a streaming
// subagent card scrolls it up and lets go of the end, though each frame
// of the notch's glide moves it less than 48px; scrolling back down to
// the end follows the stream again (Discord: PaperFly).
func TestMzTaskScrollWheelUpWhileStreaming(t *testing.T) {
	for _, notch := range []float32{-10, -40, -120} {
		a := &App{}
		rows := 40
		var st *ui.ScrollState
		view := func(c *ui.Context) {
			sc := a.mzTaskScrollOf(ui.Scroll(c.Key("sc")).Width(400).Height(300), "task-1", true)
			st = &a.mzS().tasks["task-1"].st
			sc.Children(func() {
				for i := 0; i < rows; i++ {
					ui.Box(c.Key(i)).Height(20)
				}
			})
		}
		tt := ui.NewTester(view, 400, 300)
		tt.Frame()
		tt.Frame()
		tt.Move(200, 150)
		grow := func(n int) {
			for i := 0; i < n; i++ {
				rows++
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
		}
		grow(5)
		if st.MaxY-st.Y > 1 {
			t.Fatalf("notch %v: not at the end while streaming: Y %v of %v", notch, st.Y, st.MaxY)
		}
		tt.Wheel(200, 150, 0, notch)
		grow(20) // the glide's frames, the stream growing all the while
		if gap := st.MaxY - st.Y; gap < -notch-1 {
			t.Fatalf("notch %v: wheel up did not scroll up: %v from the end (Y %v of %v)", notch, gap, st.Y, st.MaxY)
		}
		y := st.Y
		grow(10)
		if st.Y != y {
			t.Fatalf("notch %v: the stream pulled it back down: Y %v → %v", notch, y, st.Y)
		}
		tt.Wheel(200, 150, 0, 2000)
		grow(20)
		if st.MaxY-st.Y > 1 {
			t.Fatalf("notch %v: back at the end it does not follow: Y %v of %v", notch, st.Y, st.MaxY)
		}
	}
}
