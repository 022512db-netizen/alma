package linuxscreen

import (
	"context"
	"encoding/base64"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/screenlive"
)

// olRig is the ways in, every one faked: nothing adopts the real
// session, connects a pointer, opens the portal or grabs a display.
type olRig struct {
	mu       sync.Mutex
	env      map[string]string
	m        *fakeMachine
	native   map[string]string
	host     bool
	hostLate bool
	waited   []time.Duration
	ptrErr   error
	portal   error
	x11      []*X11Problem
	tried    []string
	logs     []string
}

func newOlRig(env map[string]string) *olRig {
	return &olRig{env: env, m: &fakeMachine{noLoginctl: true, files: map[string]int{}}}
}

// marked is a stand-in screen, noted by name when it is made.
func (r *olRig) marked(name string) *screenlive.OwnScreen {
	r.tried = append(r.tried, name)
	return &screenlive.OwnScreen{Close: func() { r.tried = append(r.tried, "close "+name) }}
}

func (r *olRig) opts() LinuxScreenOptions {
	get := func(k string) string { r.mu.Lock(); defer r.mu.Unlock(); return r.env[k] }
	set := func(k, v string) { r.mu.Lock(); defer r.mu.Unlock(); r.env[k] = v }
	return LinuxScreenOptions{
		Getenv: get,
		Setenv: set,
		Adopter: &SessionAdopter{Getenv: get, Setenv: set,
			Unsetenv: func(k string) { r.mu.Lock(); defer r.mu.Unlock(); delete(r.env, k) },
			Logf:     func(f string, a ...any) { r.logs = append(r.logs, f) }},
		Native:  func() map[string]string { return r.native },
		Probe:   r.m.probe(),
		HasHost: func() bool { return r.host },
		WaitHost: func(d time.Duration) bool {
			r.waited = append(r.waited, d)
			return r.hostLate
		},
		Pointer: func() (PointerDevice, error) {
			if r.ptrErr != nil {
				return nil, r.ptrErr
			}
			return &fakePtr{}, nil
		},
		Wayland: func(PointerDevice) *screenlive.OwnScreen { return r.marked("wayland") },
		Portal: func() (*screenlive.OwnScreen, error) {
			if r.portal != nil {
				return nil, r.portal
			}
			return r.marked("portal"), nil
		},
		X11: func() (*screenlive.OwnScreen, *X11Problem) {
			r.tried = append(r.tried, "x11")
			if len(r.x11) > 0 {
				p := r.x11[0]
				r.x11 = r.x11[1:]
				if p != nil {
					return nil, p
				}
			}
			return r.marked("own x11"), nil
		},
		Hosted:   func() *screenlive.OwnScreen { return r.marked("hosted") },
		UserName: func() string { return "alice" },
		Logf:     func(f string, a ...any) { r.logs = append(r.logs, f) },
	}
}

func TestG202jWaylandWays(t *testing.T) {
	// wlroots: the server's own pointer and grim.
	r := newOlRig(map[string]string{"WAYLAND_DISPLAY": "wayland-1"})
	if s, problem := OpenLinuxScreen(r.opts()); s == nil || problem != "" || !reflect.DeepEqual(r.tried, []string{"wayland"}) {
		t.Fatal(problem, r.tried)
	}
	// GNOME, KDE: no virtual pointer, so the portal.
	r = newOlRig(map[string]string{"WAYLAND_DISPLAY": "wayland-0"})
	r.ptrErr = errors.New("zwlr_virtual_pointer_manager_v1 is not offered")
	if s, problem := OpenLinuxScreen(r.opts()); s == nil || problem != "" || !reflect.DeepEqual(r.tried, []string{"portal"}) {
		t.Fatal(problem, r.tried)
	}
	// The portal said no: why is the answer.
	r.portal = errors.New("The screen share was declined at the computer")
	r.tried = nil
	if s, problem := OpenLinuxScreen(r.opts()); s != nil || problem != "The screen share was declined at the computer" {
		t.Fatal(problem)
	}
}

func TestG202jNoSession(t *testing.T) {
	r := newOlRig(map[string]string{"HOME": "/home/alice"})
	s, problem := OpenLinuxScreen(r.opts())
	if s != nil || problem != NoSessionMessage("alice") || len(r.tried) != 0 {
		t.Fatal(problem, r.tried)
	}
	// The native app said where its session is: the server takes it.
	r.native = map[string]string{"DISPLAY": ":1", "XAUTHORITY": "/home/alice/.Xauthority"}
	r.host = true
	if s, problem = OpenLinuxScreen(r.opts()); s == nil || problem != "" || r.env["DISPLAY"] != ":1" || r.env["XAUTHORITY"] != "/home/alice/.Xauthority" {
		t.Fatal(problem, r.env)
	}
	if !reflect.DeepEqual(r.tried, []string{"hosted"}) || len(r.waited) != 0 {
		t.Fatal(r.tried, r.waited)
	}
}

func TestG202jXDisplay(t *testing.T) {
	// The app hands over its host a moment after the server starts.
	r := newOlRig(map[string]string{"DISPLAY": ":0"})
	r.hostLate = true
	if s, _ := OpenLinuxScreen(r.opts()); s == nil || !reflect.DeepEqual(r.tried, []string{"hosted"}) || !reflect.DeepEqual(r.waited, []time.Duration{NativeHostGrace}) {
		t.Fatal(r.tried, r.waited)
	}
	// No app: the server grabs the display itself.
	r = newOlRig(map[string]string{"DISPLAY": ":0"})
	if s, _ := OpenLinuxScreen(r.opts()); s == nil || !reflect.DeepEqual(r.tried, []string{"x11", "own x11"}) {
		t.Fatal(r.tried)
	}
	// It can't: why.
	r = newOlRig(map[string]string{"DISPLAY": ":0"})
	r.x11 = []*X11Problem{{Message: "Can't capture the X display :0: connection refused"}}
	if s, problem := OpenLinuxScreen(r.opts()); s != nil || problem != "Can't capture the X display :0: connection refused" {
		t.Fatal(problem)
	}
}

func TestG202jXwayland(t *testing.T) {
	// DISPLAY is Xwayland and this user's Wayland socket is there: the
	// Wayland session, keeping what the environment already had.
	r := newOlRig(map[string]string{"DISPLAY": ":0", "XDG_SESSION_TYPE": "tty"})
	r.m.files = map[string]int{"/run/user/1000/wayland-0": 1000, "/run/user/1000/bus": 1000}
	r.m.environs = []map[string]string{{"WAYLAND_DISPLAY": "wayland-0", "XDG_SESSION_TYPE": "wayland", "XDG_CURRENT_DESKTOP": "GNOME"}}
	r.x11 = []*X11Problem{{Message: XwaylandMessage(":0"), Xwayland: true}}
	r.ptrErr = errors.New("not wlroots")
	s, problem := OpenLinuxScreen(r.opts())
	if s == nil || problem != "" || !reflect.DeepEqual(r.tried, []string{"x11", "portal"}) {
		t.Fatal(problem, r.tried)
	}
	if r.env["WAYLAND_DISPLAY"] != "wayland-0" || r.env["XDG_SESSION_TYPE"] != "tty" || r.env["XDG_CURRENT_DESKTOP"] != "GNOME" || r.env["XDG_RUNTIME_DIR"] != "/run/user/1000" {
		t.Fatal(r.env)
	}
	if last := r.logs[len(r.logs)-1]; !strings.Contains(last, "is Xwayland; using the Wayland session instead") {
		t.Fatal(r.logs)
	}
	// No Wayland session to be found: the Xwayland problem stands.
	r = newOlRig(map[string]string{"DISPLAY": ":0"})
	r.x11 = []*X11Problem{{Message: XwaylandMessage(":0"), Xwayland: true}}
	if s, problem := OpenLinuxScreen(r.opts()); s != nil || problem != XwaylandMessage(":0") || r.env["WAYLAND_DISPLAY"] != "" {
		t.Fatal(problem, r.env)
	}
}

// The portal's stream watches the lock: the picture from before the lock
// (the portal gives it again while nothing new comes) or a black one is
// not shown; the lock screen is.
func TestG202jPortalOwn(t *testing.T) {
	h := &fakePortal{onStart: ready(1920, 1080, false)}
	var mu sync.Mutex
	var pics [][]byte
	h.onShot = func(h *fakePortal) {
		mu.Lock()
		pic := pics[0]
		pics = pics[1:]
		mu.Unlock()
		if pic == nil {
			h.say(map[string]any{"type": "same"}, nil)
			return
		}
		h.say(map[string]any{"type": "frame", "format": "jpeg", "width": 64, "height": 36, "stride": 0, "size": len(pic)}, pic)
	}
	next := func(pic []byte) { mu.Lock(); pics = append(pics, pic); mu.Unlock() }
	jpeg := func(level uint8) []byte {
		b, err := base64.StdEncoding.DecodeString(grey(t, 64, 36, level))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	p := openPortalT(t, h, portalOpts(t, h))
	locked := false
	now := time.Unix(100, 0)
	s := PortalOwn(p, func() bool { return locked }, func() time.Time { return now })
	if s.Displays != nil {
		t.Fatal("one monitor offers none")
	}
	ctx := context.Background()
	shot := func() (*screenlive.Frame, error) {
		return s.Shot(ctx, screenlive.OwnShot{MaxWidth: 1280, Quality: 0.7})
	}
	next(jpeg(200))
	if f, err := shot(); err != nil || f.Width != 64 {
		t.Fatal(f, err)
	}
	h.next(t, 1) // config
	// Locked, nothing new: the desktop from before is not shown. Woken with a Shift tap.
	locked = true
	next(nil)
	if _, err := shot(); codeOf(err) != "locked" {
		t.Fatal(err)
	}
	if got := h.next(t, 2); got[0]["cmd"] != "keysym" || got[0]["keysym"] != float64(0xffe1) || got[1]["state"] != 0.0 {
		t.Fatal(got)
	}
	// Black: still locked.
	next(jpeg(0))
	if _, err := shot(); codeOf(err) != "locked" {
		t.Fatal(err)
	}
	// The lock screen came up: it is shown.
	next(jpeg(120))
	if f, err := shot(); err != nil || f.Data != base64.StdEncoding.EncodeToString(jpeg(120)) {
		t.Fatal(err)
	}
	s.Close()
}
