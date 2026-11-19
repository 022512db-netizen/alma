package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/surface"
)

// A window gone idle with its drawables still float16 extended sRGB, its
// last frame showing no wide color, draws one frame more to switch them
// back; one whose last frame still shows a wide color keeps them, and asks
// for nothing.
func TestIdleSwitchesStaleWideBack(t *testing.T) {
	for _, tc := range []struct {
		name  string
		wide  []scene.WideColors
		frame bool
	}{
		{"no wide color shown", nil, true},
		{"a wide color shown", []scene.WideColors{{Set: scene.WideColor}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked := 0
			past := time.Now().Add(-2 * frameIdle)
			h := &windowHost{
				conn:      &surface.Conn{Invalidate: func() { asked++ }},
				last:      &scene.Scene{Wide: tc.wide},
				lastFrame: past,
				wide:      true,
				wideUntil: past.Add(wideHold),
			}
			h.idle()
			if got := asked == 1; got != tc.frame {
				t.Fatalf("idle asked for %d frames, want a frame: %v", asked, tc.frame)
			}
			// sRGB drawables already: nothing to switch.
			asked, h.wide = 0, false
			h.idle()
			if asked != 0 {
				t.Fatalf("idle asked for %d frames with sRGB drawables", asked)
			}
		})
	}
}
