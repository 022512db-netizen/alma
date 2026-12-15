package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/surface"
)

// TestGroupCanvasDoesNotChurnDuringClippedSlide verifies that a fading panel
// clipped by an animating outer width (sidebar, Lead panel) allocates its
// offscreen group layer once for the whole open and close animations instead of
// destroying and recreating its GPU render target every 64px.
func TestGroupCanvasDoesNotChurnDuringClippedSlide(t *testing.T) {
	var clipW float32 = 16
	var op float32 = 0.2
	const panelW, panelH = 340, 720
	tt := NewTester(func(c *Context) {
		Box(c).Fill().Background(Hex("#ffffff")).Children(func() {
			Box(c.Key("outer")).Width(clipW).Height(panelH).Clip().Children(func() {
				inner := Column(c.Key("inner")).Width(panelW).Height(panelH).Background(Hex("#f5f5f5")).Opacity(op)
				inner.Children(func() {
					Box(c).Width(100).Height(20).Background(Hex("#111111"))
					Box(c).Width(100).Height(20).Background(Hex("#333333"))
				})
			})
		})
	}, 1000, panelH)
	tt.SetScale(2)
	tt.Frame()

	findLayer := func() *Canvas {
		for _, s := range tt.rt.states {
			if s.groupLayer != nil {
				return s.groupLayer
			}
		}
		return nil
	}

	cv := findLayer()
	if cv == nil {
		t.Fatal("expected groupLayer for translucent multi-element panel")
	}
	initW, initH := cv.img.W, cv.img.H
	if initW < panelW*2 {
		t.Fatalf("initial groupLayer width = %d, want >= %d (full panel pixels)", initW, panelW*2)
	}

	// Opening sweep: 16 -> 336 DIPs (32 -> 672 px at 2x).
	for w := float32(32); w <= 336; w += 24 {
		clipW = w
		op = min(0.95, w/panelW)
		tt.Frame()
		got := findLayer()
		if got != cv {
			t.Fatalf("w=%v: groupLayer pointer changed during open slide", w)
		}
		if got.img.W != initW || got.img.H != initH {
			t.Fatalf("w=%v: groupLayer resized to %dx%d during open slide, want stable %dx%d", w, got.img.W, got.img.H, initW, initH)
		}
	}

	// Closing sweep: 336 -> 16 DIPs must not shrink mid-fade.
	for w := float32(320); w >= 16; w -= 24 {
		clipW = w
		op = max(0.05, w/panelW)
		tt.Frame()
		got := findLayer()
		if got != cv {
			t.Fatalf("w=%v: groupLayer pointer changed during close slide", w)
		}
		if got.img.W != initW || got.img.H != initH {
			t.Fatalf("w=%v: groupLayer resized to %dx%d during close slide, want stable %dx%d", w, got.img.W, got.img.H, initW, initH)
		}
	}

	// Settling at opacity 1 releases the canvas back to the pool.
	op = 1
	clipW = panelW
	tt.Frame()
	if findLayer() != nil {
		t.Fatal("groupLayer still attached after settling at opacity 1")
	}
	if len(tt.rt.groupPool) == 0 {
		t.Fatal("expected released groupLayer in pool")
	}

	// Re-entering with a small pooled canvas must pre-size once to full panel
	// pixels on frame 0 and stay constant through the entire slide.
	tt.rt.groupPool[len(tt.rt.groupPool)-1].resize(64, 64)
	clipW = 16
	op = 0.2
	tt.Frame()
	reused := findLayer()
	if reused == nil {
		t.Fatal("expected groupLayer on re-entry")
	}
	wantW, wantH := layerSide(panelW*2), layerSide(panelH*2)
	if reused.img.W != wantW || reused.img.H != wantH {
		t.Fatalf("pooled groupLayer sized to %dx%d on frame 0, want pre-sized %dx%d", reused.img.W, reused.img.H, wantW, wantH)
	}
	for w := float32(48); w <= 336; w += 48 {
		clipW = w
		op = min(0.95, w/panelW)
		tt.Frame()
		if got := findLayer(); got != reused || got.img.W != wantW || got.img.H != wantH {
			t.Fatalf("w=%v: pooled groupLayer churned to %dx%d, want stable %dx%d", w, got.img.W, got.img.H, wantW, wantH)
		}
	}
}

type fakePacedSurface struct {
	platform.Surface
	immediate bool
	frameNow  int
}

func (f *fakePacedSurface) FrameNow() { f.frameNow++ }

type fakeImmediatePacedSurface struct {
	fakePacedSurface
}

func (f *fakeImmediatePacedSurface) FramesAtOnce() {}

type fakeWaiterGPU struct {
	ready bool
	wake  func()
}

func (g *fakeWaiterGPU) Render(*scene.Scene) error { return nil }
func (g *fakeWaiterGPU) Release()                  {}
func (g *fakeWaiterGPU) Ready(wake func()) bool {
	if g.ready {
		return true
	}
	g.wake = wake
	return false
}

// TestWaitDisplayTimestampOnImmediateVsDisplayLink verifies that Windows
// immediate surfaces (WM_PAINT) sample current time when waking at vblank
// instead of reusing a 1-refresh-stale waitedAt timestamp, while display-link
// surfaces (macOS) preserve waitedAt.
func TestWaitDisplayTimestampOnImmediateVsDisplayLink(t *testing.T) {
	staleAt := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("immediate surface clears stale frameAt", func(t *testing.T) {
		surf := &fakeImmediatePacedSurface{}
		gpu := &fakeWaiterGPU{ready: false}
		var posted []func()
		rt := newRuntime(func(*context) {}, nil)
		h := &windowHost{
			conn: &surface.Conn{
				Surface: surf,
				Post:    func(fn func()) { posted = append(posted, fn) },
			},
			rt:  rt,
			gpu: gpu,
		}
		if !h.waitDisplay(staleAt) {
			t.Fatal("expected waitDisplay to defer while GPU is busy")
		}
		if gpu.wake == nil {
			t.Fatal("expected waiter wake callback")
		}
		gpu.wake()
		for len(posted) > 0 {
			fn := posted[0]
			posted = posted[1:]
			fn()
		}
		if surf.frameNow != 1 {
			t.Fatalf("FrameNow calls = %d, want 1", surf.frameNow)
		}
		if !rt.frameAt.IsZero() {
			t.Fatalf("ImmediateFrameSurface left stale frameAt = %v, want zero (sample now)", rt.frameAt)
		}
	})

	t.Run("display-link surface preserves waitedAt", func(t *testing.T) {
		surf := &fakePacedSurface{}
		gpu := &fakeWaiterGPU{ready: false}
		var posted []func()
		rt := newRuntime(func(*context) {}, nil)
		h := &windowHost{
			conn: &surface.Conn{
				Surface: surf,
				Post:    func(fn func()) { posted = append(posted, fn) },
			},
			rt:  rt,
			gpu: gpu,
		}
		if !h.waitDisplay(staleAt) {
			t.Fatal("expected waitDisplay to defer while GPU is busy")
		}
		gpu.wake()
		for len(posted) > 0 {
			fn := posted[0]
			posted = posted[1:]
			fn()
		}
		if surf.frameNow != 1 {
			t.Fatalf("FrameNow calls = %d, want 1", surf.frameNow)
		}
		if !rt.frameAt.Equal(staleAt) {
			t.Fatalf("display-link frameAt = %v, want %v", rt.frameAt, staleAt)
		}
	})
}
