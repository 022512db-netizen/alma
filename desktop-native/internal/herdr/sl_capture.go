package herdr

// Screen capture for the phone's view of the Mac (screen live, origin
// c37f69b0): the bridge's {kind:'display'} source, a whole display or one
// window captured as the video track directly, with the computer's sound
// alongside. Electron's hidden bridge page gets it from Chromium's
// getUserMedia(chromeMediaSource:'desktop'); the native app captures with
// ScreenCaptureKit through purego (sl_sck_darwin.go); on Windows the app
// grabs the display with GDI at the session's frame rate and hands the
// pictures straight to the encoder (app/sl_wincapture_windows.go, through
// SlSetCapture). Linux has none: its pictures are the server's JPEG shots.

import (
	"image"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// SlCaptureOptions is one capture.
type SlCaptureOptions struct {
	// DisplayID (CGDirectDisplayID) or, when 0, WindowID (CGWindowID).
	DisplayID uint32
	WindowID  uint32
	// MaxW×MaxH is the box the picture is made to fit (even sizes).
	MaxW, MaxH int
	FPS        int
	// Audio captures the system's sound too (PCM gets it).
	Audio bool
	// HideCursor leaves the Mac's cursor out of the picture: the viewer
	// draws its own pointer (the phone's mouse mode), and a cursor baked
	// into the video would be a second one, trailing it by the video's
	// delay. Zero (the default, and every older server) keeps it in.
	HideCursor bool
	// Full captures BGRA instead of 4:2:0 for an encoder that keeps all
	// the colour (HEVC 4:4:4).
	Full bool
	// Video gets each new picture (it retains what it keeps).
	Video func(Z4NativeFrame)
	// PCM gets the sound as interleaved 48 kHz stereo float32.
	PCM func(pcm []float32)
	// Stopped is told when the system ends the capture.
	Stopped func(err error)

	// probe reads only this part of the display (x, y, w, h in points
	// from its top-left) at exactly MaxW×MaxH, in sRGB: the privacy
	// screen's check that the phone's capture leaves it out
	// (SlProbeDisplay, macOS).
	probe [4]float64
}

// SlCapture is a running capture.
type SlCapture interface {
	// Size is the size the pictures are made at.
	Size() (w, h int)
	// Audio says whether sound is being captured.
	Audio() bool
	Stop()
}

// SlReconfigurer is a capture whose box and frame rate change while it
// runs (ScreenCaptureKit's updateConfiguration). srcW×srcH is the
// source's new size in pixels when it changed (a window resized; 0 keeps
// it): the stream is sized when it starts, and a window that changes
// shape is otherwise drawn into the old size, top-left, black beside it.
type SlReconfigurer interface {
	Reconfigure(maxW, maxH, fps, srcW, srcH int) error
}

// SlRefresher is a capture that can be made to hand a new picture now.
type SlRefresher interface {
	Refresh() error
}

// SlSampleClock is a capture that says when its stream last handed any
// picture, a repeat of an unchanged screen included: a still screen hands
// no new frames, so this, not the last frame, tells a live stream from one
// that stopped without saying so.
type SlSampleClock interface {
	LastSample() time.Time
}

// SlCursorHider is a capture that takes the Mac's cursor out of its
// picture, or back in, while it runs (a viewer switching between touch
// and mouse mode).
type SlCursorHider interface {
	SetCursorHidden(hidden bool) error
}

// SlShowsCursor is whether a capture draws the Mac's cursor into the
// picture for a create's or update's cursor field: only an explicit false
// (the viewer draws its own pointer) leaves it out; absent keeps it, as
// before the field existed.
func SlShowsCursor(cursor *bool) bool {
	return cursor == nil || *cursor
}

// SlSource is one capturable thing, as desktopCapturer lists it.
type SlSource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	DisplayID string `json:"display_id"`
}

var (
	slStartCapture func(SlCaptureOptions) (SlCapture, error)
	slListSources  func(screens, windows bool) ([]SlSource, error)
	slMainDisplay  func() uint32
)

// ErrSlSourceGone: the display or window to capture is no longer there
// (unplugged, or a virtual display taken away). Starting it again can't
// help; the watchdog moves to the main display instead.
const ErrSlSourceGone = slErr("the display or window is gone")

// SlMainDisplay is the main display to fall back to (0 where unknown): a
// real one, not a display of Alma's own.
func SlMainDisplay() uint32 {
	if slMainDisplay == nil {
		return 0
	}
	return slMainDisplay()
}

const errSlNoCapture = slErr("no screen capture on this system")

// SlSetCapture installs a capture an OS's own part of the app provides
// (Windows: app/sl_wincapture_windows.go), where this package has none.
func SlSetCapture(start func(SlCaptureOptions) (SlCapture, error), list func(screens, windows bool) ([]SlSource, error), mainDisplay func() uint32) {
	slStartCapture, slListSources, slMainDisplay = start, list, mainDisplay
}

// SlFit is the even size w×h scales down to within mw×mh.
func SlFit(w, h float64, mw, mh int) (int, int) { return slFit(w, h, mw, mh) }

// Z4RGBAFrame is a captured picture that is a plain RGBA image (a GDI
// grab on Windows): any encoder takes it (Z4RTCSend.encodeNative). free,
// when set, gets it back once the last holder released it, to be reused.
type Z4RGBAFrame struct {
	Img  *image.RGBA
	refs atomic.Int32
	free func(*Z4RGBAFrame)
}

// NewZ4RGBAFrame wraps img, held once by the caller.
func NewZ4RGBAFrame(img *image.RGBA, free func(*Z4RGBAFrame)) *Z4RGBAFrame {
	f := &Z4RGBAFrame{Img: img, free: free}
	f.refs.Store(1)
	return f
}

func (f *Z4RGBAFrame) Size() (w, h int) { return f.Img.Rect.Dx(), f.Img.Rect.Dy() }
func (f *Z4RGBAFrame) Retain()          { f.refs.Add(1) }
func (f *Z4RGBAFrame) Release() {
	if f.refs.Add(-1) == 0 && f.free != nil {
		f.free(f)
	}
}

// SlCaptureAvailable says whether this OS can capture a display source.
func SlCaptureAvailable() bool { return slStartCapture != nil }

// SlStartCapture starts a capture.
func SlStartCapture(o SlCaptureOptions) (SlCapture, error) {
	if slStartCapture == nil {
		return nil, errSlNoCapture
	}
	if o.FPS <= 0 {
		o.FPS = 30
	}
	if o.MaxW <= 0 || o.MaxH <= 0 {
		o.MaxW, o.MaxH = z4RTCMaxW, z4RTCMaxH
	}
	return slStartCapture(o)
}

// SlListSources lists the displays and/or windows (none where there is no
// capture). It needs the Screen Recording permission on macOS; the caller
// checks first, since asking prompts.
func SlListSources(screens, windows bool) ([]SlSource, error) {
	if slListSources == nil {
		return nil, nil
	}
	return slListSources(screens, windows)
}

// SlParseSource reads a desktopCapturer id: screen:<display>:0 or
// window:<window>:0.
func SlParseSource(id string) (display, window uint32, ok bool) {
	parts := strings.Split(id, ":")
	if len(parts) < 2 {
		return 0, 0, false
	}
	n, err := strconv.ParseUint(parts[1], 10, 32)
	if err != nil {
		return 0, 0, false
	}
	switch parts[0] {
	case "screen":
		return uint32(n), 0, true
	case "window":
		if n == 0 {
			return 0, 0, false
		}
		return 0, uint32(n), true
	}
	return 0, 0, false
}

// slFit is the even size w×h scales down to within mw×mh.
func slFit(w, h float64, mw, mh int) (int, int) {
	if w < 2 || h < 2 {
		return 2, 2
	}
	sc := min(1.0, float64(mw)/w, float64(mh)/h)
	return max(2, int(w*sc)&^1), max(2, int(h*sc)&^1)
}
