package scene

import (
	"image"
	"testing"
)

// An effect reading images draws the same again until one of them changes:
// an icon lit by a shader, at rest, is not damage.
func TestEffectImagesByVersion(t *testing.T) {
	img, other := NewCanvas(8, 8), NewCanvas(8, 8)
	fx := &Effect{}
	frame := func(m *Image) *Scene {
		s := &Scene{Width: 100, Height: 100, Scale: 1}
		s.Effects = []EffectOp{{Effect: fx, Images: [4]*Image{m}}}
		s.Ops = []Op{{Kind: OpEffect, Rect: Rect{X: 10, Y: 10, W: 8, H: 8}}}
		return s
	}
	var d Differ
	damage := func(s *Scene) []image.Rectangle {
		out, known := d.Diff(s)
		if !known {
			t.Fatal("the damage is not known")
		}
		d.Remember(s)
		return out
	}
	d.Diff(frame(img))
	d.Remember(frame(img))
	if got := damage(frame(img)); len(got) != 0 {
		t.Errorf("the same image damages %v", got)
	}
	img.Changed()
	if got := damage(frame(img)); len(got) != 1 {
		t.Errorf("an image drawn anew damages %v, want where it shows", got)
	}
	if got := damage(frame(img)); len(got) != 0 {
		t.Errorf("shown already, it damages %v", got)
	}
	if got := damage(frame(other)); len(got) != 1 {
		t.Errorf("another image damages %v, want where it shows", got)
	}
}
