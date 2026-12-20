package ui

import (
	"bytes"
	"testing"
	"time"
)

// TestCaretBlinkRepaintsAlone: a focused field's caret blinks by painting
// itself again (paintCaret), not by building the view anew, in a text area
// and a one-line input alike; a caret the app draws (CaretWidth(0)) asks
// for nothing; and the blink stops after 30s of no typing as before.
func TestCaretBlinkRepaintsAlone(t *testing.T) {
	for _, tc := range []struct {
		name  string
		area  bool
		width float32
	}{{"area", true, 2}, {"input", false, 2}, {"area-app-caret", true, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			v := "hello"
			builds := 0
			tt := NewTester(func(c *Context) {
				builds++
				Column(c).Fill().Background(Hex("#18181b")).Padding(8).Children(func() {
					var el Element
					if tc.area {
						el = TextAreaBase(c, &v).Lines(2, 4)
					} else {
						el = TextInputBase(c, &v)
					}
					el.Label("field").FontSize(13).Width(160).CaretWidth(tc.width).AutoFocus()
				})
			}, 200, 80)
			tt.SetRefreshRate(60)
			tt.Frame()
			tt.Advance(10 * time.Millisecond)
			r, ok := tt.Find("field")
			if !ok {
				t.Fatal("no field")
			}
			b0 := builds
			shot := func() []byte { return cropRectRGBA(tt.Image(), r, 1) }
			on := shot()
			tt.Advance(600 * time.Millisecond) // past one blink of 530ms
			off := shot()
			tt.Advance(600 * time.Millisecond)
			back := shot()
			if builds != b0 {
				t.Errorf("view built %d times while the caret blinked, want 0", builds-b0)
			}
			if tc.width == 0 {
				if !bytes.Equal(on, off) || tt.FramePending() {
					t.Errorf("an app-drawn caret: the field changed or asks for frames (pending %v)", tt.FramePending())
				}
				return
			}
			if bytes.Equal(on, off) || !bytes.Equal(on, back) {
				t.Errorf("the caret did not blink: on==off %v, on==back %v", bytes.Equal(on, off), bytes.Equal(on, back))
			}
			tt.Advance(31 * time.Second)
			if tt.FramePending() {
				t.Error("the blink still asks for frames after 30s")
			}
		})
	}
}
