package recorder

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Wlroots is screen-linux.ts' wlroots pieces: Hyprland, Sway and any
// compositor that offers wlr-screencopy (niri, river, labwc, Wayfire) grab
// through grim, which asks nothing (Discord: Alex, lantian_x).
type Wlroots interface {
	// Screencopy is whether the compositor offers wlr-screencopy, nil
	// before ProbeScreencopy has asked.
	Screencopy() *bool
	ProbeScreencopy() bool
	// Compositor is wlrootsCompositor(): "" when grim can't grab here.
	Compositor() string
	// ActiveWindow is the focused window; ok false when unknown or
	// nothing has focus.
	ActiveWindow() (appName, title string, ok bool)
	// ScreenShot is grim's JPEG of the focused monitor; nil while it is
	// asleep.
	ScreenShot(maxLongEdge, quality float64) ([]byte, error)
}

// wlrootsSession is screenCaptureWouldPrompt's wlroots: a Wayland session
// whose grabs go through grim.
func (r *Recorder) wlrootsSession() bool {
	if r.opt.Getenv("WAYLAND_DISPLAY") == "" {
		return false
	}
	if r.opt.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" || r.opt.Getenv("SWAYSOCK") != "" {
		return true
	}
	if r.opt.Wlroots == nil {
		return false
	}
	sc := r.opt.Wlroots.Screencopy()
	return sc != nil && *sc
}

// captureViaGrim is grim's JPEG of the focused monitor. The X11 grab the
// native app does elsewhere on Linux sees no Wayland window (Discord:
// Alex).
func (r *Recorder) captureViaGrim(compareOnly, jpg bool, quality float64, tmp string) (*bitmap, string, error) {
	maxLongEdge := fullCaptureMaxLongEdge
	if compareOnly {
		maxLongEdge = max(cmpWidth, cmpHeight)
		quality = compareCaptureQuality
	}
	data, err := r.opt.Wlroots.ScreenShot(float64(maxLongEdge), quality)
	if err != nil {
		return nil, "", err
	}
	// The monitor is asleep: an empty frame, which the caller skips.
	if data == nil {
		return nil, "", nil
	}
	img := decodeImage(data)
	if img.empty() {
		return nil, "", errors.New("grim gave a picture that did not decode")
	}
	r.mu.Lock()
	if !r.grimShotLogged {
		r.grimShotLogged = true
		r.logf("[ActivityRecorder] capturing through grim")
	}
	r.mu.Unlock()
	// PNG snapshots re-encode from the image; only JPEG keeps grim's bytes.
	if compareOnly || !jpg {
		return img, "", nil
	}
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return nil, "", err
	}
	out := filepath.Join(tmp, "cap-"+randomUUID()[:8]+".jpg")
	if err := os.WriteFile(out, data, 0o644); err != nil {
		return nil, "", err
	}
	return img, out, nil
}

// pollWlrootsWindow is pollFrontmostWindow on a wlroots compositor: the
// focused app, and its title for the analyzer's title stream, as the
// macOS window poll gives it.
func (r *Recorder) pollWlrootsWindow() {
	app, title, ok := r.opt.Wlroots.ActiveWindow()
	if !ok {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	if !sameValue(app, r.front.appName) {
		r.onFrontmostChanged(app, app)
	}
	prev := r.lastWindowTitle
	if title == "" || r.sessionID == "" || (prev != nil && prev.app == app && prev.title == title) {
		return
	}
	d := jsonx.NewObject()
	d.Set("title", title)
	d.Set("bundleId", app)
	d.Set("source", "window")
	if err := r.st.insertEvent(r.sessionID, r.nowMs(), "window_title", app, d); err != nil {
		return
	}
	r.lastWindowTitle = &windowTitleSeen{app: app, title: title}
}
