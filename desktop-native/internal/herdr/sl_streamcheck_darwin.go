//go:build darwin

package herdr

// A stream that shows another display. On some Macs a continuous capture
// (an SCStream, CGDisplayStream) of a virtual display hands the main
// display's picture instead, letterboxed into the virtual one's shape,
// while a still of it (CGDisplayCreateImage, SCScreenshotManager) is
// right: seen on a Mac whose only screen is a remote-desktop tool's
// virtual display, where Fit to phone screen then showed the Mac's
// landscape screen with black bars, never the phone-shaped display made
// for it. Before a display other than the main one is streamed, a small
// frame of its stream is held against a still of it; when they differ the
// capture refuses, and the bridge paints the video from the server's
// stills (kind "canvas"), which show the right display.

import (
	"errors"
	"fmt"
	"log"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	// slSCCols is the check's width in cells; its height keeps the
	// display's shape.
	slSCCols = 16
	// slSCLimit is the mean difference per channel (of 255) above which
	// the stream shows something else: the same screen read twice differs
	// by a few at most, a different one by tens.
	slSCLimit = 32
	// slSCTrust is how long a stream found right is trusted before the
	// next capture of its display checks again.
	slSCTrust = 30 * time.Second
)

var slSC struct {
	once sync.Once
	err  error

	createImage func(id uint32) uintptr
	sRGB        func(name uintptr) uintptr
	bitmap      func(data unsafe.Pointer, w, h, bpc, bpr uintptr, cs uintptr, info uint32) uintptr
	draw        func(ctx uintptr, r slCGRect, img uintptr)
	interp      func(ctx uintptr, q int32)
	release     func(p uintptr)
	sRGBName    uintptr

	mu      sync.Mutex
	verdict map[uint32]slSCVerdict
}

type slSCVerdict struct {
	right bool
	at    time.Time
}

// ErrSlStreamElsewhere: streams of the display show another display's
// picture; its pictures have to be stills.
const ErrSlStreamElsewhere = slErr("a stream of this display shows another display")

func slLoadSC() error {
	slSC.once.Do(func() {
		v := &slSC
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			v.err = err
			return
		}
		reg := func(fptr any, name string) {
			p, err := purego.Dlsym(cg, name)
			if err != nil {
				if v.err == nil {
					v.err = err
				}
				return
			}
			purego.RegisterFunc(fptr, p)
		}
		// Marked obsolete in the SDK, still shipped: the one capture that
		// reads the display itself.
		reg(&v.createImage, "CGDisplayCreateImage")
		reg(&v.sRGB, "CGColorSpaceCreateWithName")
		reg(&v.bitmap, "CGBitmapContextCreate")
		reg(&v.draw, "CGContextDrawImage")
		reg(&v.interp, "CGContextSetInterpolationQuality")
		reg(&v.release, "CFRelease")
		if v.err != nil {
			return
		}
		p, err := purego.Dlsym(cg, "kCGColorSpaceSRGB")
		if err != nil || p == 0 {
			v.err = errors.New("CoreGraphics has no kCGColorSpaceSRGB")
			return
		}
		v.sRGBName = **(**uintptr)(unsafe.Pointer(&p))
	})
	return slSC.err
}

// slStartChecked is slStartSCK, refusing a display whose streams show
// another display.
func slStartChecked(o SlCaptureOptions) (SlCapture, error) {
	if o.DisplayID != 0 && o.probe[2] == 0 && !slStreamShowsDisplay(o.DisplayID) {
		return nil, fmt.Errorf("display %d: %w", o.DisplayID, ErrSlStreamElsewhere)
	}
	return slStartSCK(o)
}

// slStreamShowsDisplay says whether a stream of the display shows it
// (true when it can't tell).
func slStreamShowsDisplay(id uint32) bool {
	if slLoadVD() != nil || slLoadSC() != nil || id == slVD.mainID() {
		return true
	}
	slSC.mu.Lock()
	v, seen := slSC.verdict[id]
	slSC.mu.Unlock()
	if seen && (!v.right || time.Since(v.at) < slSCTrust) {
		return v.right
	}
	right, ok := slCheckStream(id)
	if !ok {
		return true
	}
	slSC.mu.Lock()
	if slSC.verdict == nil {
		slSC.verdict = map[uint32]slSCVerdict{}
	}
	slSC.verdict[id] = slSCVerdict{right: right, at: time.Now()}
	slSC.mu.Unlock()
	return right
}

// slCheckStream holds a small frame of the display's stream against a
// still of it; ok is false when either can't be had.
func slCheckStream(id uint32) (right, ok bool) {
	b := slVD.bounds(id)
	if b.W < 1 || b.H < 1 {
		return true, false
	}
	w, h := slSCSize(b.W, b.H)
	streamed, err := SlProbeDisplay(id, 0, 0, b.W, b.H, w, h)
	if err != nil {
		return true, false
	}
	still := slStill(id, w, h)
	if still == nil {
		return true, false
	}
	d := slMeanDiff(streamed, still)
	right = d <= slSCLimit
	if !right {
		log.Printf("[screen-live] display %d: its stream shows another display (differs from a still by %d): stills instead", id, d)
	}
	return right, true
}

// slSCSize is the check's cells for a display of w×h points.
func slSCSize(w, h float64) (int, int) {
	rows := int(float64(slSCCols)*h/w + 0.5)
	return slSCCols, min(max(rows, 4), 64)
}

// slStill is the display's own picture as w×h BGRA in sRGB, nil when it
// can't be had. It is drawn at slSCFine times the size and averaged down,
// as the stream's scaling does: drawn straight at a few cells each is one
// pixel of the screen, unlike the stream's.
func slStill(id uint32, w, h int) []byte {
	s := &slSC
	img := s.createImage(id)
	if img == 0 {
		return nil
	}
	defer s.release(img)
	cs := s.sRGB(s.sRGBName)
	if cs == 0 {
		return nil
	}
	defer s.release(cs)
	fw, fh := w*slSCFine, h*slSCFine
	fine := make([]byte, fw*fh*4)
	// premultipliedFirst | byteOrder32Little: BGRA in memory, as the
	// stream's frames are.
	const info = 2 | 2<<12
	ctx := s.bitmap(unsafe.Pointer(&fine[0]), uintptr(fw), uintptr(fh), 8, uintptr(fw*4), cs, info)
	if ctx == 0 {
		return nil
	}
	const high = 3 // kCGInterpolationHigh
	s.interp(ctx, high)
	s.draw(ctx, slCGRect{0, 0, float64(fw), float64(fh)}, img)
	s.release(ctx)
	return slBoxDown(fine, fw, fh, slSCFine)
}

// slSCFine is how many times larger a still is drawn before averaging.
const slSCFine = 16

// slBoxDown averages each k×k block of a BGRA picture of w×h.
func slBoxDown(px []byte, w, h, k int) []byte {
	ow, oh := w/k, h/k
	out := make([]byte, ow*oh*4)
	for y := range oh {
		for x := range ow {
			var sum [4]int
			for j := range k {
				row := ((y*k+j)*w + x*k) * 4
				for i := range k {
					for c := range 4 {
						sum[c] += int(px[row+i*4+c])
					}
				}
			}
			o := (y*ow + x) * 4
			for c := range 4 {
				out[o+c] = byte(sum[c] / (k * k))
			}
		}
	}
	return out
}

// slMeanDiff is the mean difference per colour channel of two BGRA
// pictures of the same size (255 when they aren't).
func slMeanDiff(a, b []byte) int {
	if len(a) != len(b) || len(a) == 0 {
		return 255
	}
	sum, n := 0, 0
	for i := 0; i+3 < len(a); i += 4 {
		for c := range 3 {
			d := int(a[i+c]) - int(b[i+c])
			if d < 0 {
				d = -d
			}
			sum += d
			n++
		}
	}
	return sum / n
}
