//go:build darwin

package metal

import (
	"image"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/scene"
)

// patchWindow is a renderer of a layer in no window, 450×350 points of two
// pixels each, whose geometry is flipped as an NSView's may be.
func patchWindow(t *testing.T, flipped bool) *Renderer {
	t.Helper()
	if _, err := DefaultDevice(); err != nil {
		t.Skipf("no Metal device: %v", err)
	}
	var root id
	pool(func() {
		root = send(send(class("CALayer"), "alloc"), "init")
		msgSetRect(root, sel("setFrame:"), cgRect{0, 0, 450, 350})
		if flipped {
			send(root, "setGeometryFlipped:", 1)
		}
	})
	r, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		r.Release()
		release(&root)
	})
	return r
}

func patchScene() *scene.Scene {
	s := gputest.OpaqueScene(900, 700)
	s.Scale = 2
	s.Background = scene.Color{R: 30, G: 34, B: 40, A: 255}
	return s
}

// spin changes the small box at the end of the scene, step by step.
func spin(s *scene.Scene, step int) {
	op := &s.Ops[len(s.Ops)-1]
	op.Rect = scene.Rect{X: 300 + float32(step%7), Y: 250, W: 40, H: 30}
	op.Color.R = byte(10 + 31*step)
}

func draw(t *testing.T, r *Renderer, s *scene.Scene, want redrawn, what string) {
	t.Helper()
	if err := r.Render(s); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	// A frame waiting for its drawable is drawn once that comes, by the
	// main thread, which a test does not run.
	if r.pre.wait(); r.pending.cb != 0 {
		pool(func() { r.finishPending(true) })
	}
	got := r.redrew
	if got == redrewPart {
		// Whether a drawable holds an earlier frame is up to Core
		// Animation.
		got = redrewWhole
	}
	if got != want {
		t.Fatalf("%s: drawn as %d (%s), not %d", what, r.redrew, r.FrameInfo(), want)
	}
	if shown := r.patches.host != 0; shown != (want == redrewPatches) && want != redrewNothing {
		t.Fatalf("%s: patches shown: %v", what, shown)
	}
}

// settle has the last frame that changed much lie patchAfter back.
func settle(r *Renderer) { r.patches.moved = time.Now().Add(-2 * patchAfter) }

// layerPixels draws layer and those in it as Core Animation shows them, but
// for what Metal draws, in w×h pixels.
func layerPixels(t *testing.T, layer id, w, h int, scale float64) []byte {
	t.Helper()
	g, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		t.Fatal(err)
	}
	var create func(data unsafe.Pointer, w, h, bits, stride, space uintptr, info uint32) uintptr
	var scaleCTM, translate func(ctx uintptr, x, y float64)
	var free func(ctx uintptr)
	purego.RegisterLibFunc(&create, g, "CGBitmapContextCreate")
	purego.RegisterLibFunc(&scaleCTM, g, "CGContextScaleCTM")
	purego.RegisterLibFunc(&translate, g, "CGContextTranslateCTM")
	purego.RegisterLibFunc(&free, g, "CGContextRelease")
	pix := make([]byte, 4*w*h)
	ctx := create(unsafe.Pointer(&pix[0]), uintptr(w), uintptr(h), 8, uintptr(4*w), srgb, 2|2<<12)
	if ctx == 0 {
		t.Fatal("no bitmap context")
	}
	defer free(ctx)
	pool(func() {
		if byte(send(layer, "contentsAreFlipped")) != 0 {
			// It draws in its own geometry, from the top down.
			translate(ctx, 0, float64(h))
			scaleCTM(ctx, 1, -1)
		}
	})
	scaleCTM(ctx, scale, scale)
	pool(func() { send(layer, "renderInContext:", ctx) })
	return pix
}

// comparePatches compares the patches r shows of s with what Metal draws
// there.
func comparePatches(t *testing.T, r *Renderer, s *scene.Scene) {
	t.Helper()
	gpu, err := newRenderer()
	if err != nil {
		t.Fatal(err)
	}
	defer gpu.Release()
	want, err := gpu.renderOffscreen(s)
	if err != nil {
		t.Fatal(err)
	}
	got := layerPixels(t, r.superlayer, s.Width, s.Height, r.scale)
	in := func(x, y int) bool {
		for _, p := range r.patches.rects {
			if image.Pt(x, y).In(p) {
				return true
			}
		}
		return false
	}
	covered, off, worst, stray := 0, 0, 0, 0
	for y := range s.Height {
		for x := range s.Width {
			g, w := got[4*(y*s.Width+x):][:4], want[4*(y*s.Width+x):][:4]
			if !in(x, y) {
				if g[3] != 0 {
					stray++
				}
				continue
			}
			covered++
			d := 0
			for c := range 4 {
				d = max(d, int(max(g[c], w[c])-min(g[c], w[c])))
			}
			if worst = max(worst, d); d > 2 {
				off++
			}
		}
	}
	t.Logf("%d pixels in patches %v: the most off by %d, %d by more than 2; %d pixels beside them", covered, r.patches.rects, worst, off, stray)
	if covered == 0 || stray > 0 || worst > 24 || off*100 > covered {
		t.Errorf("the patches do not show what Metal draws")
	}
}

func TestPatchesShowSmallFrames(t *testing.T) {
	for _, flipped := range []bool{false, true} {
		r := patchWindow(t, flipped)
		s := patchScene()
		draw(t, r, s, redrewWhole, "the first frame")
		spin(s, 1)
		draw(t, r, s, redrewWhole, "a small frame right after") // the drawables are new
		spin(s, 2)
		draw(t, r, s, redrewWhole, "another")
		for i := range 4 {
			spin(s, 3+i)
			draw(t, r, s, redrewWhole, "one before patchAfter")
		}
		settle(r)
		for i := range 5 {
			spin(s, 8+i)
			draw(t, r, s, redrewPatches, "one after it")
		}
		comparePatches(t, r, s)
		draw(t, r, s, redrewNothing, "the same frame again")

		// Something else moves too: another patch.
		s.Ops[11].Color.G ^= 0xff
		op := s.Ops[len(s.Ops)-1]
		op.Rect = scene.Rect{X: 700, Y: 20, W: 24, H: 24}
		s.Ops = append(s.Ops, op)
		s.Ops[11].Color.G ^= 0xff
		draw(t, r, s, redrewPatches, "a second box")
		if len(r.patches.rects) != 2 {
			t.Fatalf("the second box is in %v", r.patches.rects)
		}
		comparePatches(t, r, s)

		// The layer is trimmed as an idle one, patches or not.
		r.trim()
		if !r.trimmed {
			t.Fatal("the layer is not trimmed")
		}
		draw(t, r, s, redrewNothing, "the same frame once trimmed")
		spin(s, 20)
		draw(t, r, s, redrewPatches, "a small frame once trimmed")
		if !r.trimmed {
			t.Fatal("a patch made the drawables anew")
		}
		comparePatches(t, r, s)

		// A frame that changes much is Metal's, and shows alone.
		s.Ops[4].Color.B ^= 0xff
		s.Ops[4].Rect.H--
		s.Clear.R++
		draw(t, r, s, redrewWhole, "a large frame")
		if n := send(send(r.layer, "sublayers"), "count"); n != 0 {
			t.Fatalf("%d layers of patches are left", n)
		}
		spin(s, 21)
		draw(t, r, s, redrewWhole, "a small frame after it")
	}
}

func TestPatchesRest(t *testing.T) {
	r := patchWindow(t, false)
	s := patchScene()
	draw(t, r, s, redrewWhole, "the first frame")
	settle(r)
	spin(s, 1)
	draw(t, r, s, redrewPatches, "a small frame")
	r.patches.n, r.patches.took = 100, time.Second
	spin(s, 2)
	draw(t, r, s, redrewPatches, "a slow one")
	spin(s, 3)
	draw(t, r, s, redrewWhole, "the one after it")
	settle(r)
	spin(s, 4)
	draw(t, r, s, redrewWhole, "one while patches rest")
	r.patches.rest = time.Time{}
	settle(r)
	spin(s, 5)
	draw(t, r, s, redrewPatches, "one after their rest")
	// The layer's size changes: the patches go with the frame of the size.
	pool(func() { msgSetRect(r.superlayer, sel("setFrame:"), cgRect{0, 0, 440, 350}) })
	s.Width = 880
	spin(s, 6)
	draw(t, r, s, redrewWhole, "a frame of another size")
}

func TestJoinRect(t *testing.T) {
	r := image.Rect
	rects := joinRect(nil, r(0, 0, 10, 10))
	rects = joinRect(rects, r(20, 0, 30, 10))
	rects = joinRect(rects, r(2, 2, 5, 5))
	if len(rects) != 2 {
		t.Fatalf("%v", rects)
	}
	rects = joinRect(rects, r(8, 4, 22, 12))
	if len(rects) != 1 || rects[0] != r(0, 0, 30, 12) {
		t.Fatalf("%v", rects)
	}
}
