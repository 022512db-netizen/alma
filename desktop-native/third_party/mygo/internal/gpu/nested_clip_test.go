package gpu

import (
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// A clip inside a rounded one keeps the rounded one's corners: a list
// scrolled in a rounded card (Settings' sidebar) must not paint its
// selected row's square corners over the card's.
func TestNestedClipKeepsOuterCorners(t *testing.T) {
	build := func(inner scene.Rect) Instance {
		s := &scene.Scene{Width: 400, Height: 400}
		s.Ops = append(s.Ops,
			scene.Op{Kind: scene.OpPushClip, Rect: scene.Rect{X: 10, Y: 10, W: 200, H: 300}, Radii: scene.Uniform(12)},
			scene.Op{Kind: scene.OpPushClip, Rect: inner},
			scene.Op{Kind: scene.OpFill, Rect: scene.Rect{W: 400, H: 400}, Color: scene.Color{R: 40, G: 80, B: 160, A: 128}},
			scene.Op{Kind: scene.OpPopClip},
			scene.Op{Kind: scene.OpPopClip},
		)
		b := &Builder{NoFold: true}
		b.Build(s, func(*scene.Image) uintptr { return 1 })
		if len(b.Instances) == 0 {
			t.Fatalf("inner %v: nothing drawn", inner)
		}
		return b.Instances[len(b.Instances)-1]
	}
	// The scroll area ends where the card does: its bottom corners are
	// the card's.
	in := build(scene.Rect{X: 10, Y: 50, W: 200, H: 260})
	if in.Transform1[3] != 0 || in.ClipRadii != [4]float32{0, 0, 12, 12} {
		t.Errorf("shared bottom: radii %v mask %v, want [0 0 12 12] unmasked", in.ClipRadii, in.Transform1[3])
	}
	// Clear of every rounded corner: a plain rectangle.
	in = build(scene.Rect{X: 40, Y: 50, W: 100, H: 100})
	if in.Transform1[3] != 0 || in.ClipRadii != [4]float32{} {
		t.Errorf("clear: radii %v mask %v", in.ClipRadii, in.Transform1[3])
	}
	// Into a rounded corner without sharing it: the mask cuts both.
	in = build(scene.Rect{X: 5, Y: 300, W: 100, H: 20})
	if in.Transform1[3] == 0 {
		t.Errorf("overlapping corner: not masked (radii %v)", in.ClipRadii)
	}
}
