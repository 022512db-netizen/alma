package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// TestBlurEffectPreservesShadowAndBackdrop verifies that an element combining
// Blur, Shadow/FloatShadow, Opacity, and BackdropBlur (such as message menu
// reveal animations):
//  1. Expands the offscreen blur layer to include its shadows (no hard black
//     rectangular shadow clip around rounded corners when Blur > 0 is small),
//  2. Paints BackdropBlur on the parent scene at the element's opacity instead
//     of inside the empty offscreen canvas,
//  3. Group-fades on the compositing OpImage without allocating a duplicate
//     groupLayer, and releases effectLayer once Blur returns to 0.
func TestBlurEffectPreservesShadowAndBackdrop(t *testing.T) {
	defer func(v bool) { FlatShadows = v }(FlatShadows)
	FlatShadows = false

	prevBackdrop := backdropBlurPainter
	defer func() { backdropBlurPainter = prevBackdrop }()
	var backdropCalls int
	var backdropOp float32
	backdropBlurPainter = func(p *Painter, box Rect, radii [4]float32, sigma float32) {
		backdropCalls++
		backdropOp = p.opacity
		p.add(scene.Op{Kind: scene.OpEffect, Rect: p.snap(box), Radii: p.radii(radii), Opacity: p.opacity})
	}

	var blur float32 = 0.25
	var op float32 = 0.85
	bg := RGB(40, 40, 46)
	card := RGB(60, 60, 68)

	tt := NewTester(func(c *Context) {
		Box(c).Size(320, 260).Background(bg).Children(func() {
			p := Column(c.Key("menu")).Absolute().Left(60).Top(50).Size(200, 120).
				Radius(12).Clip().Background(card.Alpha(0.95)).
				FloatShadow(0, 6, 16, -2, RGBA(0, 0, 0, 0.45)).
				Opacity(op).BackdropBlur(24)
			if blur > 0 {
				p.Blur(blur)
			}
			p.Children(func() {
				Box(c).Size(100, 20).Background(RGB(200, 200, 210))
			})
		})
	}, 320, 260)
	backdropCalls = 0
	tt.Frame()

	// 1. BackdropBlur ran once on the parent scene at the element's opacity,
	// before the compositing OpImage, and never inside the offscreen canvas.
	if backdropCalls != 1 {
		t.Fatalf("backdropBlur calls = %d, want 1", backdropCalls)
	}
	if abs32(backdropOp-op) > 0.01 {
		t.Fatalf("backdropBlur opacity = %v, want %v", backdropOp, op)
	}

	// 2. Effect canvas covers shadow reach beyond box (box is 200x120; at blur=0.25,
	// 3*blur is only 0.75px, so unexpanded box+3*blur would be ~202x122 and clip
	// the shadow tightly to box).
	effectIdx, imgIdx := -1, -1
	var imgOp *scene.Op
	for i := range tt.h.last.Ops {
		switch tt.h.last.Ops[i].Kind {
		case scene.OpEffect:
			effectIdx = i
		case scene.OpImage:
			imgIdx = i
			imgOp = &tt.h.last.Ops[i]
		}
	}
	if imgOp == nil {
		t.Fatal("expected OpImage for blurred element")
	}
	if effectIdx < 0 || effectIdx >= imgIdx {
		t.Fatalf("expected parent OpEffect before OpImage, got effectIdx=%d imgIdx=%d", effectIdx, imgIdx)
	}
	if imgOp.Image != nil && imgOp.Image.Scene != nil {
		for _, op := range imgOp.Image.Scene.Ops {
			if op.Kind == scene.OpEffect {
				t.Fatal("unexpected BackdropBlur OpEffect inside offscreen effect canvas")
			}
		}
	}
	if imgOp.Rect.W < 240 || imgOp.Rect.H < 160 {
		t.Fatalf("blurred OpImage rect = %+v, too tight around 200x120 box (shadows clipped)", imgOp.Rect)
	}
	if abs32(imgOp.Opacity-op) > 0.01 {
		t.Fatalf("blurred OpImage opacity = %v, want %v", imgOp.Opacity, op)
	}

	// No duplicate groupLayer should be allocated while paintEffect owns the layer.
	for _, st := range tt.rt.states {
		if st.groupLayer != nil {
			t.Fatal("unexpected groupLayer allocated alongside effectLayer")
		}
	}

	// 3. Shadow pixels must extend cleanly past the bottom edge (y=170) without
	// being clipped off right at box.Y+box.H+3*blur (~171).
	imgBlur := tt.Image()
	belowDrop := int(bg.R) - int(imgBlur.RGBAAt(160, 178).R)
	if belowDrop < 2 {
		t.Fatalf("shadow clipped below blurred menu: RGB drop at y=178 is %d, want >= 2", belowDrop)
	}

	// 4. Transitioning to blur=0 should release effectLayer and match the shadow
	// seamlessly (no sudden jump from a clipped rectangle to a full shadow).
	blur = 0
	op = 1
	tt.Frame()
	for _, st := range tt.rt.states {
		if st.effectLayer != nil {
			t.Fatal("effectLayer not released after Blur returned to 0")
		}
	}
	imgRest := tt.Image()
	restDrop := int(bg.R) - int(imgRest.RGBAAt(160, 178).R)
	if restDrop < 2 {
		t.Fatalf("steady-state shadow drop at y=178 is %d, want >= 2", restDrop)
	}
	// At op=0.85, blur=0.25 the shadow at y=178 must already be close to rest (within ~30%).
	if float32(belowDrop) < float32(restDrop)*0.6 {
		t.Fatalf("shadow popped on blur->0 transition: blurred drop=%d vs rest drop=%d", belowDrop, restDrop)
	}
}

// TestShadowMarginCoversThreeSigma verifies shadowMargin accounts for the
// renderer's 3*sigma+1 = 1.5*blur+1 outer shadow support.
func TestShadowMarginCoversThreeSigma(t *testing.T) {
	n := &node{
		shadows: []shadow{{x: 0, y: 16, blur: 44, spread: 0, color: RGBA(0, 0, 0, 0.5)}},
	}
	// 16 + 1.5*44 + 0 + 1 = 83
	if got := n.shadowMargin(); got < 83 {
		t.Fatalf("shadowMargin = %v, want >= 83", got)
	}
}
