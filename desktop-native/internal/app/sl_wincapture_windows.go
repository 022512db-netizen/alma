//go:build windows

package app

// Windows' display capture for the bridge's {kind:'display'} source
// (sl_rtcbridge.go): the app grabs the monitor with GDI at the session's
// frame rate and hands each new picture straight to the encoder.
//
// Before, a Windows computer's picture was the server's screenshot pump
// (electron/screen-live.ts): every frame a GDI grab here, a JPEG encode in
// Go, base64 to the server, back over the host socket, a JPEG decode, then
// H.264 — at most 8 a second, a 1080p display fewer, so a Mac watching a
// Windows PC saw a slide show (X: @Tomyu_2034, "远程其他电脑的帧率好低").
// Now that loop only remains for one window alone and for a server or app
// older than this.
//
// A still screen hands nothing new (the grab is compared with the last
// one), as ScreenCaptureKit does; LastSample still moves, so the watchdog
// (sl_rtcwatch.go) does not take the quiet for a dead stream. Behind the
// lock screen or a UAC prompt nothing can be grabbed: the phone keeps the
// last picture and the server tells it the computer is locked
// (screen-live.ts' lock probe).

import (
	"errors"
	"image"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func init() {
	herdr.SlSetCapture(slwStartCapture, slwListSources, slwMainDisplay)
}

// slwMaxFPS caps the grab rate: GDI reads the composed screen on the CPU.
const slwMaxFPS = 60

// slwMonitorEvery: how often the monitor's rect is looked up again
// (resolution, scaling or arrangement changed).
const slwMonitorEvery = time.Second

type slwCapture struct {
	mu         sync.Mutex
	display    *int64
	maxW, maxH int
	fps        int
	hideCursor bool
	w, h       int
	last       time.Time
	video      func(herdr.Z4NativeFrame)
	pool       []*image.RGBA

	refresh chan struct{}
	first   chan error
	stop    chan struct{}
	done    chan struct{}
	once    sync.Once
}

func slwStartCapture(o herdr.SlCaptureOptions) (herdr.SlCapture, error) {
	if o.WindowID != 0 {
		return nil, errors.New("one window alone is not captured as video on Windows")
	}
	if o.Video == nil {
		return nil, errors.New("no picture sink")
	}
	c := &slwCapture{
		maxW: o.MaxW, maxH: o.MaxH, fps: o.FPS, hideCursor: o.HideCursor,
		video:   o.Video,
		refresh: make(chan struct{}, 1),
		first:   make(chan error, 1),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
		last:    time.Now(),
	}
	if o.DisplayID != 0 {
		id := int64(o.DisplayID)
		c.display = &id
	}
	mon, err := slwMonitor(c.display)
	if err != nil {
		return nil, err
	}
	c.w, c.h = herdr.SlFit(float64(mon.Right-mon.Left), float64(mon.Bottom-mon.Top), c.maxW, c.maxH)
	go c.run(o.Stopped)
	// A grab that fails from the start (no GDI picture of this screen at
	// all) is no capture: the bridge then takes the server's pictures, as
	// before, rather than streaming nothing.
	select {
	case err = <-c.first:
	case <-time.After(3 * time.Second):
		err = errors.New("the screen gave no picture")
	}
	if err != nil {
		c.Stop()
		return nil, err
	}
	return c, nil
}

func (c *slwCapture) Size() (int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.w, c.h
}

func (c *slwCapture) Audio() bool { return false }

func (c *slwCapture) Stop() {
	c.once.Do(func() { close(c.stop) })
	<-c.done
}

// Reconfigure takes the session's new box and rate (the source's size is
// read from the monitor itself).
func (c *slwCapture) Reconfigure(maxW, maxH, fps, _, _ int) error {
	c.mu.Lock()
	if maxW > 0 && maxH > 0 {
		c.maxW, c.maxH = maxW, maxH
	}
	if fps > 0 {
		c.fps = fps
	}
	c.mu.Unlock()
	return c.Refresh()
}

// Refresh hands the next grab even when nothing changed.
func (c *slwCapture) Refresh() error {
	select {
	case c.refresh <- struct{}{}:
	default:
	}
	return nil
}

func (c *slwCapture) SetCursorHidden(hidden bool) error {
	c.mu.Lock()
	c.hideCursor = hidden
	c.mu.Unlock()
	return c.Refresh()
}

func (c *slwCapture) LastSample() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// frame is a picture of w×h for the encoder, reused once released.
func (c *slwCapture) frame(w, h int) *herdr.Z4RGBAFrame {
	c.mu.Lock()
	var img *image.RGBA
	for len(c.pool) > 0 && img == nil {
		p := c.pool[len(c.pool)-1]
		c.pool = c.pool[:len(c.pool)-1]
		if p.Rect.Dx() == w && p.Rect.Dy() == h {
			img = p
		}
	}
	c.mu.Unlock()
	if img == nil {
		img = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	return herdr.NewZ4RGBAFrame(img, func(f *herdr.Z4RGBAFrame) {
		c.mu.Lock()
		if len(c.pool) < 3 && f.Img.Rect.Dx() == c.w && f.Img.Rect.Dy() == c.h {
			c.pool = append(c.pool, f.Img)
		}
		c.mu.Unlock()
	})
}

// slwGrabber holds the GDI objects of one picture size.
type slwGrabber struct {
	screen, mem, dib, old uintptr
	bits                  unsafe.Pointer
	w, h                  int // the screen's own size
	scaled                []byte
}

func (g *slwGrabber) free() {
	if g.mem != 0 {
		if g.old != 0 {
			slwSelectObject.Call(g.mem, g.old)
		}
		slwDeleteDC.Call(g.mem)
	}
	if g.dib != 0 {
		slwDeleteObject.Call(g.dib)
	}
	if g.screen != 0 {
		slwReleaseDC.Call(0, g.screen)
	}
	*g = slwGrabber{scaled: g.scaled}
}

func (g *slwGrabber) ensure(w, h int) error {
	if g.dib != 0 && g.w == w && g.h == h {
		return nil
	}
	g.free()
	g.screen, _, _ = slwGetDC.Call(0)
	if g.screen == 0 {
		return errors.New("no screen to capture (is anyone signed in at the computer?)")
	}
	g.mem, _, _ = slwCreateCompatibleDC.Call(g.screen)
	if g.mem == 0 {
		g.free()
		return errors.New("CreateCompatibleDC failed")
	}
	bi := slwBitmapInfoHeader{Size: uint32(unsafe.Sizeof(slwBitmapInfoHeader{})), Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	g.dib, _, _ = slwCreateDIBSection.Call(g.screen, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&g.bits)), 0, 0)
	if g.dib == 0 || g.bits == nil {
		g.free()
		return errors.New("CreateDIBSection failed")
	}
	g.old, _, _ = slwSelectObject.Call(g.mem, g.dib)
	g.w, g.h = w, h
	return nil
}

// grab copies mon into the DIB at its own size and returns its BGRA bytes,
// scaled down to w×h when they differ. GDI's own scaling (StretchBlt with
// HALFTONE) cost tens of milliseconds a frame on a 4K screen, and with it
// a Windows screen streamed at 5–11 frames a second (Discord: rgg); a plain
// copy and an area average on several cores keep the same smoothness.
func (g *slwGrabber) grab(mon slwRect, w, h int, cursor bool) ([]byte, bool) {
	srcW, srcH := int(mon.Right-mon.Left), int(mon.Bottom-mon.Top)
	const colorOnColor, srcCopy = 3, 0x00CC0020
	slwSetStretchBltMode.Call(g.mem, colorOnColor)
	// No CAPTUREBLT (see slwShot): it makes the cursor flicker at video rate.
	if r, _, _ := slwStretchBlt.Call(g.mem, 0, 0, uintptr(srcW), uintptr(srcH),
		g.screen, uintptr(mon.Left), uintptr(mon.Top), uintptr(srcW), uintptr(srcH), srcCopy); r == 0 {
		return nil, false
	}
	if cursor {
		slwDrawCursor(g.mem, mon, 1)
	}
	slwGdiFlush.Call()
	px := unsafe.Slice((*byte)(g.bits), g.w*g.h*4)
	if w == g.w && h == g.h {
		return px, true
	}
	if cap(g.scaled) < w*h*4 {
		g.scaled = make([]byte, w*h*4)
	}
	g.scaled = g.scaled[:w*h*4]
	slScaleBGRA(g.scaled, w, h, px, g.w, g.h)
	return g.scaled, true
}

func (c *slwCapture) run(stopped func(error)) {
	defer close(c.done)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var g slwGrabber
	defer g.free()
	var prev []byte
	var mon slwRect
	var monAt time.Time
	var err error
	tried := false
	for {
		started := time.Now()
		forced := false
		select {
		case <-c.stop:
			return
		case <-c.refresh:
			forced = true
		default:
		}
		c.mu.Lock()
		maxW, maxH, fps, hide := c.maxW, c.maxH, c.fps, c.hideCursor
		c.mu.Unlock()
		if monAt.IsZero() || started.Sub(monAt) >= slwMonitorEvery {
			if mon, err = slwMonitor(c.display); err != nil {
				if !tried {
					c.first <- err
					return
				}
				if stopped != nil {
					stopped(err)
				}
				return
			}
			monAt = started
		}
		w, h := herdr.SlFit(float64(mon.Right-mon.Left), float64(mon.Bottom-mon.Top), maxW, maxH)
		alive := false
		desk := slwCheckDesktop()
		var px []byte
		ok := false
		if desk != nil {
			alive = errors.Is(desk, errSlwLocked)
			// The lock screen and UAC prompts, through the service.
			if slwSecureUp() {
				if px, err = slwSecureGrab(mon, w, h, !hide); err == nil {
					desk, ok = nil, true
				}
			}
		} else if err = g.ensure(int(mon.Right-mon.Left), int(mon.Bottom-mon.Top)); err == nil {
			px, ok = g.grab(mon, w, h, !hide)
		}
		if ok {
			alive = true
			changed := forced || len(prev) != len(px) || !slwSame(prev, px)
			c.mu.Lock()
			c.w, c.h = w, h
			c.mu.Unlock()
			if changed {
				prev = append(prev[:0], px...)
				f := c.frame(w, h)
				slwToRGBA(f.Img.Pix, px)
				c.video(f)
				f.Release()
			}
		}
		if !tried {
			tried = true
			switch {
			case alive:
				c.first <- nil
			case desk != nil:
				c.first <- desk
			case err != nil:
				c.first <- err
			default:
				c.first <- errors.New("StretchBlt failed")
			}
		}
		// Nothing new to show (a still screen, the lock screen) is not a
		// dead capture; grabs that fail are, and the watchdog restarts it.
		if alive {
			c.mu.Lock()
			c.last = time.Now()
			c.mu.Unlock()
		}
		fps = min(max(fps, 1), slwMaxFPS)
		wait := time.Second/time.Duration(fps) - time.Since(started)
		if wait < 2*time.Millisecond {
			wait = 2 * time.Millisecond
		}
		select {
		case <-c.stop:
			return
		case <-c.refresh:
			// Hand the next grab at once.
			select {
			case c.refresh <- struct{}{}:
			default:
			}
		case <-time.After(wait):
		}
	}
}

// slwSame compares two grabs a word at a time.
func slwSame(a, b []byte) bool {
	n := len(a) / 8
	wa := unsafe.Slice((*uint64)(unsafe.Pointer(unsafe.SliceData(a))), n)
	wb := unsafe.Slice((*uint64)(unsafe.Pointer(unsafe.SliceData(b))), n)
	for i := range wa {
		if wa[i] != wb[i] {
			return false
		}
	}
	return string(a[n*8:]) == string(b[n*8:])
}

// slwToRGBA turns a DIB's BGRA into opaque RGBA, a band of it per core.
func slwToRGBA(dst, src []byte) {
	n := min(len(dst), len(src)) / 4
	const row = 1024
	herdr.Z4Bands(row, n/row+1, func(r0, r1 int) {
		for i := r0 * row * 4; i < min(r1*row, n)*4; i += 4 {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], 255
		}
	})
}

// slwListSources lists the monitors as desktopCapturer ids
// (screen:<HMONITOR>:0); one window alone stays the server's shots.
func slwListSources(screens, _ bool) ([]herdr.SlSource, error) {
	if !screens {
		return nil, nil
	}
	var mons []uintptr
	slwMonitorEnumCallbackOnce.Do(func() {
		slwMonitorEnumCallback = syscall.NewCallback(func(mon, _, _, _ uintptr) uintptr {
			if slwMonitorSink != nil {
				slwMonitorSink(mon)
			}
			return 1
		})
	})
	slwMonitorMu.Lock()
	slwMonitorSink = func(m uintptr) { mons = append(mons, m) }
	slwEnumDisplayMonitors.Call(0, 0, slwMonitorEnumCallback, 0)
	slwMonitorSink = nil
	slwMonitorMu.Unlock()
	out := make([]herdr.SlSource, 0, len(mons))
	for i, m := range mons {
		if uint64(m) > 0xFFFFFFFF {
			continue // a source id holds 32 bits
		}
		id := strconv.FormatUint(uint64(m), 10)
		name := "Display " + strconv.Itoa(i+1)
		if n, w, h := slwMonitorName(m); n != "" {
			name = n + " (" + strconv.Itoa(w) + "×" + strconv.Itoa(h) + ")"
		}
		out = append(out, herdr.SlSource{ID: "screen:" + id + ":0", Name: name, DisplayID: id})
	}
	return out, nil
}

// slwMainDisplay is the primary monitor's HMONITOR.
func slwMainDisplay() uint32 {
	const monitorDefaultToPrimary = 1
	m, _, _ := slwMonitorFromPoint.Call(0, monitorDefaultToPrimary)
	return uint32(m)
}
