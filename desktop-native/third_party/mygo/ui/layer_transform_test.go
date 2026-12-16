package ui

import (
	"image"
	"math"
	"testing"
)

// brightBBox finds the bounding box and weighted center of pixels in img
// (within clip) whose red channel exceeds thresh.
func brightBBox(img *image.RGBA, clip image.Rectangle, thresh uint8) (cx, cy float64, minX, maxX, minY, maxY, count int) {
	b := img.Bounds().Intersect(clip)
	minX, minY = b.Max.X, b.Max.Y
	maxX, maxY = b.Min.X-1, b.Min.Y-1
	var sx, sy, sw float64
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.R > thresh {
				w := float64(c.R - thresh)
				sx += float64(x) * w
				sy += float64(y) * w
				sw += w
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
				count++
			}
		}
	}
	if sw > 0 {
		cx, cy = sx/sw, sy/sw
	}
	return cx, cy, minX, maxX, minY, maxY, count
}

// TestGroupLayerRebasesTransformedChild verifies that an untransformed
// offscreen groupLayer (Opacity < 1 or Disabled) rebases transformed
// descendants into canvas coordinates so Scale/Rotate stay centered on the
// child instead of drifting by (I - A) * canvasOrigin.
func TestGroupLayerRebasesTransformedChild(t *testing.T) {
	for _, tc := range []struct {
		name  string
		scale float32
		rot   float32
	}{
		{"scale_down_0.65", 0.65, 0},
		{"scale_overshoot_1.08", 1.08, 0},
		{"rotate_45", 1, 45},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const (
				winW, winH = 360, 260
				boxX, boxY = 220, 150
				boxW, boxH = 100, 60
				sqSize     = 20
			)
			tt := NewTester(func(c *Context) {
				Box(c).Size(winW, winH).Background(RGB(0, 0, 0)).Children(func() {
					// Opacity(0.5) on a container with background + child triggers paintGroup.
					Box(c.Key("grp")).Absolute().Left(boxX).Top(boxY).Size(boxW, boxH).
						Background(RGB(20, 20, 20)).Opacity(0.5).
						Justify(Center).AlignItems(Center).Children(func() {
						ch := Box(c.Key("ch")).Size(sqSize, sqSize).Background(RGB(255, 255, 255)).
							TransformOrigin(0.5, 0.5)
						if tc.scale != 1 {
							ch.Scale(tc.scale, tc.scale)
						}
						if tc.rot != 0 {
							ch.Rotate(tc.rot)
						}
					})
				})
			}, winW, winH)
			tt.Frame()
			img := tt.Image()
			wantCX := float64(boxX + boxW/2)
			wantCY := float64(boxY + boxH/2)
			cx, cy, minX, maxX, minY, maxY, n := brightBBox(img, image.Rect(boxX, boxY, boxX+boxW, boxY+boxH), 80)
			if n == 0 {
				t.Fatalf("transformed child vanished from groupLayer (expected near %.1f,%.1f)", wantCX, wantCY)
			}
			if math.Abs(cx-wantCX) > 1.5 || math.Abs(cy-wantCY) > 1.5 {
				t.Fatalf("child center = (%.2f, %.2f) bbox=[%d..%d, %d..%d], want (%.1f, %.1f)",
					cx, cy, minX, maxX, minY, maxY, wantCX, wantCY)
			}
		})
	}
}

// TestNestedBlurScaleInsideGroupLayer reproduces mcIconSwap inside a disabled
// button: an untransformed groupLayer (Disabled -> opacity 0.5) containing a
// child with Scale + Blur (paintEffect) and a sibling transformed child.
func TestNestedBlurScaleInsideGroupLayer(t *testing.T) {
	const (
		winW, winH = 420, 280
		btnX, btnY = 240, 170
		btnW, btnH = 120, 40
	)
	for _, sc := range []float32{0.65, 0.85, 1.06, 1.0} {
		var blur float32 = 1.4
		if sc == 1.0 {
			blur = 0
		}
		tt := NewTester(func(c *Context) {
			Box(c).Size(winW, winH).Background(RGB(0, 0, 0)).Children(func() {
				// Disabled button (opacity 0.5, multi-child -> paintGroup).
				Row(c.Key("btn")).Absolute().Left(btnX).Top(btnY).Size(btnW, btnH).
					Padding(0, 12).Gap(20).AlignItems(Center).
					Background(RGB(30, 30, 30)).Disabled(true).Children(func() {
					// First child: Scale + Blur (triggers nested paintEffect).
					ic := Box(c.Key("ic")).Size(16, 16).Justify(Center).AlignItems(Center).
						TransformOrigin(0.5, 0.5).Scale(sc, sc).Opacity(0.9)
					if blur > 0 {
						ic.Blur(blur)
					}
					ic.Children(func() {
						Box(c).Size(12, 12).Background(RGB(255, 255, 255))
					})
					// Second child: Scale after the nested paintEffect must still be centered
					// (proving nested paintEffect did not clobber outer group's rebased worlds).
					sib := Box(c.Key("sib")).Size(16, 16).Justify(Center).AlignItems(Center).
						TransformOrigin(0.5, 0.5).Scale(0.75, 0.75)
					sib.Children(func() {
						Box(c).Size(12, 12).Background(RGB(255, 255, 255))
					})
				})
			})
		}, winW, winH)
		tt.Frame()
		img := tt.Image()

		// Icon slot is at x=[btnX+12 .. btnX+28], y=[btnY+12 .. btnY+28] -> center (260, 190).
		icWantX, icWantY := float64(btnX+12+8), float64(btnY+btnH/2)
		icClip := image.Rect(btnX, btnY, btnX+40, btnY+btnH)
		cx, cy, _, _, _, _, n := brightBBox(img, icClip, 40)
		if n == 0 {
			t.Fatalf("scale=%.2f blur=%.1f: icon vanished from disabled button (want center %.1f,%.1f)", sc, blur, icWantX, icWantY)
		}
		if math.Abs(cx-icWantX) > 1.5 || math.Abs(cy-icWantY) > 1.5 {
			t.Fatalf("scale=%.2f blur=%.1f: icon center = (%.2f, %.2f), want (%.1f, %.1f)", sc, blur, cx, cy, icWantX, icWantY)
		}

		// Sibling slot is at x=[btnX+12+16+20 .. btnX+12+16+20+16] -> center (296, 190).
		sibWantX, sibWantY := float64(btnX+12+16+20+8), float64(btnY+btnH/2)
		sibClip := image.Rect(btnX+40, btnY, btnX+btnW, btnY+btnH)
		scx, scy, _, _, _, _, sn := brightBBox(img, sibClip, 40)
		if sn == 0 {
			t.Fatalf("scale=%.2f: sibling vanished after nested paintEffect", sc)
		}
		if math.Abs(scx-sibWantX) > 1.5 || math.Abs(scy-sibWantY) > 1.5 {
			t.Fatalf("scale=%.2f: sibling center = (%.2f, %.2f), want (%.1f, %.1f)", sc, scx, scy, sibWantX, sibWantY)
		}
	}
}

// TestEffectAndCacheLayerRebaseTransformedChild verifies Blur and Cache layers
// without a transform of their own still rebase transformed descendants.
func TestEffectAndCacheLayerRebaseTransformedChild(t *testing.T) {
	for _, useCache := range []bool{false, true} {
		name := "blur"
		if useCache {
			name = "cache"
		}
		t.Run(name, func(t *testing.T) {
			const (
				winW, winH = 360, 260
				boxX, boxY = 200, 140
				boxW, boxH = 80, 60
			)
			tt := NewTester(func(c *Context) {
				Box(c).Size(winW, winH).Background(RGB(0, 0, 0)).Children(func() {
					host := Box(c.Key("host")).Absolute().Left(boxX).Top(boxY).Size(boxW, boxH).
						Background(RGB(20, 20, 20)).Justify(Center).AlignItems(Center)
					if useCache {
						host.Cache()
					} else {
						host.Blur(1.0)
					}
					host.Children(func() {
						Box(c.Key("ch")).Size(20, 20).Background(RGB(255, 255, 255)).
							TransformOrigin(0.5, 0.5).Scale(0.65, 0.65)
					})
				})
			}, winW, winH)
			tt.Frame()
			img := tt.Image()
			wantCX, wantCY := float64(boxX+boxW/2), float64(boxY+boxH/2)
			cx, cy, _, _, _, _, n := brightBBox(img, image.Rect(boxX-10, boxY-10, boxX+boxW+10, boxY+boxH+10), 60)
			if n == 0 {
				t.Fatalf("%s layer: transformed child vanished", name)
			}
			if math.Abs(cx-wantCX) > 1.5 || math.Abs(cy-wantCY) > 1.5 {
				t.Fatalf("%s layer: child center = (%.2f, %.2f), want (%.1f, %.1f)", name, cx, cy, wantCX, wantCY)
			}
		})
	}
}

// TestTransformedGroupCancellingChildTransform verifies that when a child's
// transform cancels its parent's transform (leaving child.world identity),
// rendering the parent into a groupLayer still applies the inverse parent
// transform to the child inside the canvas so the final composite preserves 1x.
func TestTransformedGroupCancellingChildTransform(t *testing.T) {
	const (
		winW, winH = 360, 260
		boxX, boxY = 120, 80
		boxW, boxH = 80, 80
	)
	tt := NewTester(func(c *Context) {
		Box(c).Size(winW, winH).Background(RGB(0, 0, 0)).Children(func() {
			Box(c.Key("grp")).Absolute().Left(boxX).Top(boxY).Size(boxW, boxH).
				Background(RGB(20, 20, 20)).Opacity(0.5).
				TransformOrigin(0.5, 0.5).Scale(2, 2).
				Justify(Center).AlignItems(Center).Children(func() {
				// Scale(0.5, 0.5) cancels parent's Scale(2, 2) around the shared center -> final size 20x20.
				Box(c.Key("ch")).Size(20, 20).Background(RGB(255, 255, 255)).
					TransformOrigin(0.5, 0.5).Scale(0.5, 0.5)
			})
		})
	}, winW, winH)
	tt.Frame()
	img := tt.Image()
	_, _, minX, maxX, minY, maxY, n := brightBBox(img, image.Rect(0, 0, winW, winH), 80)
	if n == 0 {
		t.Fatal("child vanished")
	}
	w, h := maxX-minX+1, maxY-minY+1
	// Expected ~20x20 (without fix, child was painted at 1x inside 2x layer -> ~40x40).
	if w > 24 || h > 24 || w < 16 || h < 16 {
		t.Fatalf("child rendered size = %dx%d, want ~20x20", w, h)
	}
}
