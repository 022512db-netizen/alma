package ui

import (
	"bytes"
	"image"
	"testing"
	"time"
)

func cropRectRGBA(img *image.RGBA, r Rect, scale float32) []byte {
	x0 := max(0, int(r.X*scale))
	y0 := max(0, int(r.Y*scale))
	x1 := min(img.Bounds().Dx(), int((r.X+r.W)*scale))
	y1 := min(img.Bounds().Dy(), int((r.Y+r.H)*scale))
	var out []byte
	for y := y0; y < y1; y++ {
		off := y*img.Stride + x0*4
		out = append(out, img.Pix[off:off+(x1-x0)*4]...)
	}
	return out
}

// TestRepaintFramePreservesUntrackedBesideTracked guards against repaintFrame
// clearing rt.untracked before checking rt.repaintParts(). When a tracked Draw
// callback (in rt.drawn) coexists with an untracked Draw callback inside a
// groupLayer (Opacity < 1 on a multi-child container), repaintFrame must paint
// whole so the groupLayer's animation keeps advancing instead of freezing on
// its stale canvas texture.
func TestRepaintFramePreservesUntrackedBesideTracked(t *testing.T) {
	bg := Hex("#18181b")
	fg := Hex("#f4f4f5")
	builds := 0
	trackedPaints := 0
	untrackedPaints := 0

	view := func(c *Context) {
		builds++
		Column(c).Fill().Background(bg).Padding(8).Gap(8).Children(func() {
			// Tracked Draw directly in main scene -> recorded in rt.drawn.
			Box(c.Key("tracked")).Size(20, 20).Draw(func(pt *Painter, r Rect) {
				trackedPaints++
				a := float32(0.2 + 0.8*float64(pt.Now().UnixMilli()%1000)/1000.0)
				pt.Fill(r, fg.Alpha(a), 4)
				pt.AnimationFrameRate(30)
			})
			// Multi-child Opacity(0.55) creates a groupLayer -> Draw runs in
			// canvas scene (cp.s != &rt.scene), setting rt.untracked = true.
			Row(c.Key("dim-row")).Gap(8).Opacity(0.55).Children(func() {
				Box(c.Key("label")).Size(40, 20).Background(fg.Alpha(0.3))
				Box(c.Key("untracked")).Size(20, 20).Label("dim-anim").Draw(func(pt *Painter, r Rect) {
					untrackedPaints++
					a := float32(0.2 + 0.8*float64(pt.Now().UnixMilli()%1000)/1000.0)
					pt.Fill(r, fg.Alpha(a), 4)
					pt.AnimationFrameRate(30)
				})
			})
		})
	}

	tt := NewTester(view, 200, 120)
	tt.SetRefreshRate(60)
	tt.Frame()

	dimRect, ok := tt.Find("dim-anim")
	if !ok {
		t.Fatal("missing dim-anim element")
	}

	builds0 := builds
	tracked0 := trackedPaints
	untracked0 := untrackedPaints
	pix0 := cropRectRGBA(tt.Image(), dimRect, 1)

	tt.Advance(500 * time.Millisecond)

	if builds != builds0 {
		t.Fatalf("view rebuilt %d times during repaint-only animation, want 0", builds-builds0)
	}
	if trackedPaints <= tracked0+5 {
		t.Fatalf("tracked Draw ran %d times in 500ms, want > 5", trackedPaints-tracked0)
	}
	if untrackedPaints <= untracked0+5 {
		t.Fatalf("untracked Draw inside groupLayer froze: ran %d times in 500ms, want > 5", untrackedPaints-untracked0)
	}
	pix1 := cropRectRGBA(tt.Image(), dimRect, 1)
	if bytes.Equal(pix0, pix1) {
		t.Fatal("untracked Draw pixels inside groupLayer did not update across repaint frames")
	}
}

// TestRepaintFrameOverlayScrollbarFadesBesideTrackedDraw verifies that an
// overlay scrollbar (untracked painter) still fades out cleanly when a tracked
// Draw callback animates in the same window, and that repaintParts resumes once
// the scrollbar finishes fading.
func TestRepaintFrameOverlayScrollbarFadesBesideTrackedDraw(t *testing.T) {
	old := ScrollbarsOnScroll
	ScrollbarsOnScroll = true
	defer func() { ScrollbarsOnScroll = old }()

	var sc ScrollState
	var scID uint64
	builds := 0
	view := func(c *Context) {
		builds++
		Column(c).Fill().Background(RGB(255, 255, 255)).Children(func() {
			Box(c.Key("tracked")).Size(16, 16).Draw(func(pt *Painter, r Rect) {
				a := float32(0.2 + 0.8*float64(pt.Now().UnixMilli()%1000)/1000.0)
				pt.Fill(r, RGB(0, 0, 0).Alpha(a), 3)
				pt.AnimationFrameRate(30)
			})
			e := Scroll(c.Key("sc")).TrackScroll(&sc).Width(200).Height(200)
			scID = e.ID()
			e.Children(func() {
				for i := range 40 {
					Box(c.Key(i)).Height(30).Background(RGB(255, 255, 255))
				}
			})
		})
	}

	tt := NewTester(view, 240, 240)
	tt.SetRefreshRate(60)
	tt.Frame()
	tt.Move(100, 100)
	tt.Scroll(100, 100, 0, 24)
	st := tt.rt.states[scID]
	if st == nil || !st.barsShown {
		t.Fatal("expected overlay scrollbar shown after scroll")
	}

	// Past scrollLatchGap (200ms) + 1.0s hold + 0.3s fade, scrollbar must hide.
	tt.Advance(scrollLatchGap + 20*time.Millisecond)
	buildsMid := builds
	tt.Advance(1400 * time.Millisecond)
	if builds != buildsMid {
		t.Fatalf("scrollbar fade triggered %d view rebuilds, want 0", builds-buildsMid)
	}
	if st.barsShown {
		t.Fatal("overlay scrollbar stayed stuck visible beside tracked Draw callback")
	}

	// Once scrollbar fade ends, tracked animation must resume fast repaintParts.
	tt.Advance(100 * time.Millisecond)
	paintsAfter := tt.rt.paints
	partsAfter := tt.rt.partPaints
	tt.Advance(400 * time.Millisecond)
	if tt.rt.partPaints <= partsAfter+5 {
		t.Fatalf("expected repaintParts to resume after scrollbar fade (partPaints +%d)", tt.rt.partPaints-partsAfter)
	}
	if tt.rt.paints != paintsAfter {
		t.Fatalf("expected zero full paints after scrollbar fade settled, got +%d", tt.rt.paints-paintsAfter)
	}
}

// TestRepaintFramePoseSettleBesideTrackedDraw verifies that an AnimatePose
// running alongside a tracked Draw callback paints its final settled frame
// instead of stopping short, then returns to repaintParts.
func TestRepaintFramePoseSettleBesideTrackedDraw(t *testing.T) {
	targetX := float32(0)
	view := func(c *Context) {
		Column(c).Fill().Background(RGB(255, 255, 255)).Children(func() {
			Box(c.Key("tracked")).Size(16, 16).Draw(func(pt *Painter, r Rect) {
				a := float32(0.2 + 0.8*float64(pt.Now().UnixMilli()%1000)/1000.0)
				pt.Fill(r, RGB(0, 0, 0).Alpha(a), 3)
				pt.AnimationFrameRate(30)
			})
			Box(c.Key("mover")).Size(20, 20).Background(RGB(220, 40, 40)).
				AnimatePose(Pose{X: targetX}, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
		})
	}

	tt := NewTester(view, 200, 100)
	tt.SetRefreshRate(60)
	tt.Frame()

	targetX = 80
	tt.Frame()

	// Advance past the 100ms duration so the pose settles.
	tt.Advance(150 * time.Millisecond)
	img := tt.Image()
	// At X=80, box occupies [80, 100) × [16, 36); check a center pixel is red.
	px := img.RGBAAt(90, 26)
	if px.R < 200 || px.G > 80 {
		t.Fatalf("settled pose did not paint at final X=80: pixel(90,26)=%+v", px)
	}

	// After settling, repaintParts must handle the tracked Draw without full paints.
	tt.Advance(50 * time.Millisecond)
	paints0 := tt.rt.paints
	parts0 := tt.rt.partPaints
	tt.Advance(400 * time.Millisecond)
	if tt.rt.partPaints <= parts0+5 {
		t.Fatalf("expected repaintParts after pose settled, got +%d", tt.rt.partPaints-parts0)
	}
	if tt.rt.paints != paints0 {
		t.Fatalf("expected zero full paints after pose settled, got +%d", tt.rt.paints-paints0)
	}
}
