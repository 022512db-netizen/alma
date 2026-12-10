package linuxscreen

import (
	"context"
	"log"
	"os"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/screenlive"
)

// openlinux.go is openLinuxScreen (electron/screen-linux.ts): which of the
// ways in this session has, tried in Node's order. The server is always
// headless here (no Electron of its own).

// NativeHostGrace is NATIVE_HOST_GRACE_MS: how long the server waits for
// the native app's capture host before grabbing the X display itself (the
// app hands it over right after it starts the server, which can be the
// phone's own /ws/screen).
const NativeHostGrace = 2 * time.Second

// LinuxScreenOptions are the ways in; tests fake every one.
type LinuxScreenOptions struct {
	// Getenv and Setenv are the server's environment (the process's when
	// nil); the Adopter writes through its own.
	Getenv func(string) string
	Setenv func(k, v string)
	// Adopter takes the user's graphical session when the server has none;
	// Native is the session the native app reported (nil: none), Probe
	// what finds one otherwise.
	Adopter *SessionAdopter
	Native  func() map[string]string
	Probe   SessionProbe
	// HasHost and WaitHost are the native app's capture host: registered
	// now, or within the time given.
	HasHost  func() bool
	WaitHost func(time.Duration) bool
	// Pointer connects the wlroots virtual pointer (an error: not
	// wlroots); Wayland is that desktop's screen.
	Pointer func() (PointerDevice, error)
	Wayland func(PointerDevice) *screenlive.OwnScreen
	// Portal is the screen through the xdg-desktop-portal (GNOME, KDE…),
	// already watching the lock.
	Portal func() (*screenlive.OwnScreen, error)
	// X11 is the server's own grab of the X display.
	X11 func() (*screenlive.OwnScreen, *X11Problem)
	// Hosted is the native app's shots, with xdotool input.
	Hosted func() *screenlive.OwnScreen
	// UserName names the user in NoSessionMessage.
	UserName func() string
	Logf     func(format string, args ...any)
}

// OpenLinuxScreen is this session's screen and input, or why there are
// none. A server started outside the desktop (a service, ssh, tmux) first
// takes the user's graphical session as its own.
func OpenLinuxScreen(o LinuxScreenOptions) (*screenlive.OwnScreen, string) {
	getenv, setenv, logf := o.Getenv, o.Setenv, o.Logf
	if getenv == nil {
		getenv = os.Getenv
	}
	if setenv == nil {
		setenv = func(k, v string) { os.Setenv(k, v) }
	}
	if logf == nil {
		logf = log.Printf
	}
	// At most twice: the second time with the Wayland session found beside Xwayland.
	for pass := 0; ; pass++ {
		if o.Adopter != nil {
			var native map[string]string
			if o.Native != nil {
				native = o.Native()
			}
			o.Adopter.Adopt(native, o.Probe)
		}
		if getenv("WAYLAND_DISPLAY") != "" {
			// Not wlroots: GNOME, KDE and the like hand out the screen through the portal.
			if p, err := o.Pointer(); err == nil && p != nil {
				return o.Wayland(p), ""
			}
			s, err := o.Portal()
			if err != nil {
				return nil, err.Error()
			}
			return s, ""
		}
		if getenv("DISPLAY") == "" {
			name := ""
			if o.UserName != nil {
				name = o.UserName()
			}
			return nil, NoSessionMessage(name)
		}
		// The native app (in this X session) grabs the display, drawing the
		// pointer only when asked. Without the app (alma-server on its own)
		// the server grabs the display itself.
		if o.HasHost() || o.WaitHost(NativeHostGrace) {
			return o.Hosted(), ""
		}
		s, problem := o.X11()
		if problem == nil {
			return s, ""
		}
		if !problem.Xwayland || pass > 0 {
			return nil, problem.Message
		}
		// DISPLAY is Xwayland (a Wayland desktop, the server started with
		// DISPLAY set): its root is black but for X apps, so the screen
		// comes from the compositor, through the portal, when this user's
		// Wayland session can be found.
		wl := WaylandBesideXwayland(getenv, o.Probe)
		if wl == nil {
			return nil, problem.Message
		}
		for _, k := range SessionEnvKeys {
			if v, ok := wl[k]; ok && (k == "WAYLAND_DISPLAY" || getenv(k) == "") {
				setenv(k, v)
			}
		}
		logf("[screen] DISPLAY=%s is Xwayland; using the Wayland session instead: WAYLAND_DISPLAY=%s", getenv("DISPLAY"), wl["WAYLAND_DISPLAY"])
	}
}

// PortalOwn is the portal's stream as an OwnScreen, its shots watching
// the lock (withLockCheck): isLocked is cached by the caller.
func PortalOwn(p *PortalScreen, isLocked func() bool, now func() time.Time) *screenlive.OwnScreen {
	if now == nil {
		now = time.Now
	}
	// The portal gives the last picture again while the screen is still;
	// the lock check knows it by identity, so the same picture is the same
	// frame.
	var mu sync.Mutex
	var last *screenlive.Frame
	shot := func(maxWidth, quality float64, displayID *int64) (*screenlive.Frame, error) {
		f, err := p.Shot(maxWidth, quality, displayID)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		if last == nil || *last != f {
			last = &f
		}
		return last, nil
	}
	locked := WithLockCheck(shot, p.Wake, isLocked, now)
	s := &screenlive.OwnScreen{
		Shot: func(_ context.Context, a screenlive.OwnShot) (*screenlive.Frame, error) {
			return locked(a.MaxWidth, a.Quality, a.DisplayID)
		},
		Input: func(_ context.Context, a *jsonx.Object) error { return p.Input(a) },
		Close: p.Close,
	}
	// The monitors to pick from, where the stream spans several.
	if _, spanning := p.Displays(); spanning {
		s.Displays = func(context.Context) ([]screenlive.ScreenDisplay, error) {
			list, _ := p.Displays()
			return list, nil
		}
	}
	return s
}
