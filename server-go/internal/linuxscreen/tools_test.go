package linuxscreen

import (
	"errors"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/screenlive"
)

// Every tool here is a fake Runner: nothing runs hyprctl, swaymsg, niri,
// grim or loginctl, and the screencopy probe talks to an in-test pipe.

type fakeTools struct {
	env   map[string]string
	out   map[string]string // "tool args…" → stdout
	fail  map[string]string // "tool args…" → error, stdout kept
	ran   []string
	limit map[string]time.Duration
}

func (f *fakeTools) tools() *Tools {
	return &Tools{
		Getenv: func(k string) string { return f.env[k] },
		Run: func(tool string, args []string, timeout time.Duration) ([]byte, error) {
			line := strings.Join(append([]string{tool}, args...), " ")
			f.ran = append(f.ran, line)
			if f.limit == nil {
				f.limit = map[string]time.Duration{}
			}
			f.limit[line] = timeout
			if msg, ok := f.fail[line]; ok {
				return []byte(f.out[line]), errors.New(msg)
			}
			if out, ok := f.out[line]; ok {
				return []byte(out), nil
			}
			return nil, errors.New("Install " + tool + " on this computer")
		},
		Wayland:   &Wayland{Dial: func(string) (net.Conn, error) { return nil, errors.New("no compositor in tests") }},
		DirExists: func(string) bool { return false },
	}
}

func TestG202cOutputsPerCompositor(t *testing.T) {
	f := &fakeTools{env: map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "x"}, out: map[string]string{"hyprctl -j monitors": hypr}}
	tl := f.tools()
	if got := tl.Outputs(); len(got) != 2 || got[1].Name != "HEADLESS-1" || f.limit["hyprctl -j monitors"] != 2*time.Second {
		t.Fatal(got, f.limit)
	}
	f.out["hyprctl -j monitors"] = "not json"
	if got := tl.Outputs(); got != nil {
		t.Fatal(got)
	}

	f = &fakeTools{env: map[string]string{"SWAYSOCK": "/s"}, out: map[string]string{"swaymsg -r -t get_outputs": `[{"name":"eDP-1","active":true,"focused":true,"rect":{"x":0,"y":0,"width":1280,"height":800}}]`}}
	if got := f.tools().Outputs(); len(got) != 1 || !got[0].Focused {
		t.Fatal(got)
	}

	f = &fakeTools{env: map[string]string{"NIRI_SOCKET": "/n"}, out: map[string]string{
		"niri msg --json focused-output": `{"name":"B"}`,
		"niri msg --json outputs":        `{"A":{"name":"A","logical":{"x":0,"y":0,"width":10,"height":10,"scale":1}},"B":{"name":"B","logical":{"x":10,"y":0,"width":10,"height":10,"scale":2}}}`,
	}}
	if got := f.tools().Outputs(); len(got) != 2 || got[0].Focused || !got[1].Focused {
		t.Fatalf("%+v", got)
	}
	// Elsewhere (GNOME, KDE, X11), nothing to ask.
	f = &fakeTools{env: map[string]string{"WAYLAND_DISPLAY": "wayland-0"}}
	if got := f.tools().Outputs(); got != nil || len(f.ran) != 0 {
		t.Fatal(got, f.ran)
	}
}

func TestG202cWakeAndCursor(t *testing.T) {
	f := &fakeTools{env: map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "x"}, out: map[string]string{
		"hyprctl dispatch dpms on DP-2": "ok",
		"hyprctl cursorpos":             "1280, 720\n",
	}}
	tl := f.tools()
	if err := tl.WakeOutputs([]string{"DP-2"}); err != nil {
		t.Fatal(err)
	}
	if x, y, ok := tl.CursorPosition(); !ok || x != 1280 || y != 720 {
		t.Fatal(x, y)
	}
	if tl.Hyprctl() != tl.Hyprctl() {
		t.Fatal("forms not remembered")
	}

	// Sway: power on, else dpms on (before 1.8).
	f = &fakeTools{env: map[string]string{"SWAYSOCK": "/s"}, out: map[string]string{"swaymsg output A dpms on": ""}, fail: map[string]string{"swaymsg output A power on": "Unknown/invalid command 'power'"}}
	if err := f.tools().WakeOutputs([]string{"A"}); err != nil || strings.Join(f.ran, ",") != "swaymsg output A power on,swaymsg output A dpms on" {
		t.Fatal(f.ran, err)
	}
	if _, _, ok := f.tools().CursorPosition(); ok {
		t.Fatal("Sway has no cursorpos")
	}
}

func TestG202cScreencopyAndActiveWindow(t *testing.T) {
	f := &fakeTools{env: map[string]string{"WAYLAND_DISPLAY": "wayland-1", "XDG_RUNTIME_DIR": "/run/user/1000", "NIRI_SOCKET": "/n"},
		out: map[string]string{"niri msg --json focused-window": `{"title":"nvim","app_id":"kitty"}`}}
	tl := f.tools()
	if tl.Screencopy() != nil || tl.ActiveWindow() != nil {
		t.Fatal("asked before probing")
	}
	fc := &fakeCompositor{globals: []global{{9, "zwlr_screencopy_manager_v1", 3}}}
	tl.Wayland = &Wayland{Dial: fc.dial(t)}
	if !tl.ProbeScreencopy() || tl.Compositor() != "niri" {
		t.Fatal(tl.Compositor())
	}
	// Asked once.
	tl.Wayland = nil
	if !tl.ProbeScreencopy() {
		t.Fatal("probed again")
	}
	if w := tl.ActiveWindow(); w == nil || *w != (ActiveWindow{"kitty", "nvim"}) {
		t.Fatal(w)
	}
	// No compositor answering: no screencopy.
	f2 := &fakeTools{env: f.env}
	tl2 := f2.tools()
	if tl2.ProbeScreencopy() || tl2.Compositor() != "" {
		t.Fatal("screencopy without a compositor")
	}

	f = &fakeTools{env: map[string]string{"WAYLAND_DISPLAY": "w", "HYPRLAND_INSTANCE_SIGNATURE": "x"}, out: map[string]string{"hyprctl -j activewindow": "garbage"}}
	if f.tools().ActiveWindow() != nil {
		t.Fatal("parsed garbage")
	}
}

func TestG202cScreenShot(t *testing.T) {
	f := &fakeTools{env: map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "x"}, out: map[string]string{
		"hyprctl -j monitors":                         hypr,
		"grim -t jpeg -q 60 -s 1.000 -o HEADLESS-1 -": "JPEG",
	}}
	got, err := f.tools().ScreenShot(1280, 0.6)
	if err != nil || string(got) != "JPEG" || f.limit["grim -t jpeg -q 60 -s 1.000 -o HEADLESS-1 -"] != GrimTimeout {
		t.Fatal(string(got), err, f.ran)
	}
	f.out["hyprctl -j monitors"] = strings.Replace(hypr, `"focused":true,`, `"focused":true,"dpmsStatus":false,`, 1)
	f.ran = nil
	if got, err := f.tools().ScreenShot(1280, 0.6); got != nil || err != nil || len(f.ran) != 1 {
		t.Fatal(got, err, f.ran)
	}
}

func TestG202cWorkspaces(t *testing.T) {
	ws := `[{"id":1,"name":"1","monitor":"Virtual-1","windows":1},{"id":3,"name":"3","monitor":"HEADLESS-1","windows":0}]`
	mons := strings.Replace(strings.Replace(hypr, `"focused":true,`, `"focused":true,"activeWorkspace":{"id":3,"name":"3"},`, 1),
		`"focused":false,`, `"focused":false,"activeWorkspace":{"id":1,"name":"1"},`, 1)
	f := &fakeTools{env: map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "x"}, out: map[string]string{
		"hyprctl -j monitors":          mons,
		"hyprctl -j workspaces":        ws,
		"hyprctl -j clients":           `[{"class":"kitty","workspace":{"id":1},"focusHistoryID":0,"mapped":true}]`,
		"hyprctl dispatch workspace 3": "ok",
	}}
	tl := f.tools()
	// The focused monitor when no display is given.
	got := tl.Workspaces(nil, nil)
	if len(got) != 1 || got[0].ID != "3" || !got[0].Active || len(got[0].Apps) != 0 {
		t.Fatalf("%+v", got)
	}
	// The monitor showing the display; the apps without clients are none.
	id := int64(70)
	got = tl.Workspaces([]Placed{{70, 0, 0}, {71, -1280, -300}}, &id)
	if len(got) != 1 || got[0].ID != "1" || !got[0].Active || !reflect.DeepEqual(got[0].Apps, []string{"kitty"}) {
		t.Fatalf("%+v", got)
	}
	delete(f.out, "hyprctl -j clients")
	if got = tl.Workspaces([]Placed{{70, 0, 0}}, &id); len(got) != 1 || len(got[0].Apps) != 0 {
		t.Fatalf("%+v", got)
	}
	delete(f.out, "hyprctl -j workspaces")
	if got = tl.Workspaces(nil, nil); got != nil {
		t.Fatalf("%+v", got)
	}
	if err := tl.SwitchWorkspace("3"); err != nil {
		t.Fatal(err)
	}

	sw := &fakeTools{env: map[string]string{"SWAYSOCK": "/s"}, out: map[string]string{
		"swaymsg -r -t get_outputs":    `[{"name":"eDP-1","active":true,"focused":true,"rect":{"x":0,"y":0,"width":1280,"height":800}}]`,
		"swaymsg -r -t get_workspaces": `[{"num":1,"name":"1","visible":true,"focused":true,"output":"eDP-1"}]`,
		`swaymsg workspace "1"`:        "",
	}}
	if got := sw.tools().Workspaces(nil, nil); len(got) != 1 || !got[0].Active {
		t.Fatalf("%+v", got)
	}
	if err := sw.tools().SwitchWorkspace("1"); err != nil {
		t.Fatal(err)
	}
	gnome := (&fakeTools{env: map[string]string{"WAYLAND_DISPLAY": "wayland-0"}}).tools()
	if gnome.Workspaces(nil, nil) != nil {
		t.Fatal("GNOME workspaces")
	}
	if err := gnome.SwitchWorkspace("1"); err == nil || err.Error() != "This desktop has no workspaces to switch" {
		t.Fatal(err)
	}
}

func TestG202cLockAndDisplays(t *testing.T) {
	f := &fakeTools{out: map[string]string{"loginctl show-session auto -p LockedHint --value": "yes\n", "loginctl lock-session": ""}}
	tl := f.tools()
	if !tl.SessionLocked(func() bool { return false }) || tl.LockSession() != nil {
		t.Fatal(f.ran)
	}
	if f.limit["loginctl lock-session"] != 3*time.Second || f.limit["loginctl show-session auto -p LockedHint --value"] != 2*time.Second {
		t.Fatal(f.limit)
	}
	if !(&fakeTools{}).tools().SessionLocked(func() bool { return true }) {
		t.Fatal("events not asked")
	}
	// Omarchy / Hyprland ext-session-lock lockers leave LockedHint at "no" (Discord: Alex).
	hyprLocked := &fakeTools{
		env: map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "sig"},
		out: map[string]string{
			"loginctl show-session auto -p LockedHint --value": "no\n",
			"hyprctl -j monitors":                              `[{"name":"eDP-1","disabled":false,"solitaryBlockedBy":"LOCK"}]`,
		},
	}
	if !hyprLocked.tools().SessionLocked(func() bool { return false }) {
		t.Fatal("expected Hyprland solitaryBlockedBy=LOCK to report locked")
	}
	hyprArr := &fakeTools{
		env: map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "sig"},
		out: map[string]string{
			"loginctl show-session auto -p LockedHint --value": "no\n",
			"hyprctl -j monitors":                              `[{"name":"eDP-1","solitaryBlockedBy":["CANDIDATE","LOCK"]}]`,
		},
	}
	if !hyprArr.tools().SessionLocked(func() bool { return false }) {
		t.Fatal("expected Hyprland array solitaryBlockedBy LOCK to report locked")
	}
	hyprUnlocked := &fakeTools{
		env: map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "sig"},
		out: map[string]string{
			"loginctl show-session auto -p LockedHint --value": "no\n",
			"hyprctl -j monitors":                              `[{"name":"eDP-1","solitaryBlockedBy":"OVERLAY"}]`,
		},
	}
	if hyprUnlocked.tools().SessionLocked(func() bool { return false }) {
		t.Fatal("expected unlocked Hyprland monitor to report unlocked")
	}
	omShell := &fakeTools{
		env: map[string]string{"OMARCHY_PATH": "/usr/share/omarchy"},
		out: map[string]string{
			"loginctl show-session auto -p LockedHint --value": "no\n",
			"omarchy-shell lock isLocked":                      "true\n",
		},
	}
	if !omShell.tools().SessionLocked(func() bool { return false }) {
		t.Fatal("expected omarchy-shell lock isLocked=true to report locked")
	}
	omShellFalse := &fakeTools{
		env: map[string]string{"OMARCHY_PATH": "/usr/share/omarchy"},
		out: map[string]string{
			"loginctl show-session auto -p LockedHint --value": "no\n",
			"omarchy-shell lock isLocked":                      "false\n",
			"omarchy-hyprland-session-locked":                  "",
		},
	}
	if omShellFalse.tools().SessionLocked(func() bool { return false }) {
		t.Fatal("expected explicit omarchy-shell lock isLocked=false to stop fallback")
	}
	omFallback := &fakeTools{
		env: map[string]string{"OMARCHY_PATH": "/usr/share/omarchy"},
		out: map[string]string{
			"loginctl show-session auto -p LockedHint --value": "no\n",
			"omarchy-hyprland-session-locked":                  "",
		},
	}
	if !omFallback.tools().SessionLocked(func() bool { return false }) {
		t.Fatal("expected omarchy-hyprland-session-locked exit 0 to report locked")
	}

	all := []SystemDisplay{
		{ID: 70, Label: "", Bounds: Rect{0, 0, 1600, 900}, Scale: 1},
		{ID: 71, Label: "", Bounds: Rect{-1280, -300, 1920, 1080}, Scale: 1},
	}
	// The focused monitor leads; the compositor's scale and logical size.
	got := LinuxDisplays(all, 70, outs(t, hypr))
	want := []screenlive.ScreenDisplay{
		{ID: 70, Name: "Virtual-1", Width: 1600, Height: 900, Scale: 1},
		{ID: 71, Name: "HEADLESS-1", Width: 1280, Height: 720, Scale: 1.5, Primary: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	got = LinuxDisplays([]SystemDisplay{{ID: 1, Label: "eDP-1", Bounds: Rect{0, 0, 1280, 800}}, {ID: 2, Bounds: Rect{1280, 0, 1920, 1080}, Scale: 2}}, 2, nil)
	want = []screenlive.ScreenDisplay{
		{ID: 1, Name: "eDP-1", Width: 1280, Height: 800, Scale: 1},
		{ID: 2, Name: "Display 2", Width: 1920, Height: 1080, Scale: 2, Primary: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	sway := &fakeTools{env: map[string]string{"WAYLAND_DISPLAY": "w", "SWAYSOCK": "/s"}, out: map[string]string{
		"swaymsg -r -t get_outputs": `[{"name":"eDP-1","make":"BOE","model":"X","active":true,"rect":{"x":0,"y":0,"width":1280,"height":800}}]`,
	}}
	if got := sway.tools().Displays(all[:1], 70); got[0].Name != "eDP-1 · BOE X" || got[0].Width != 1280 || !got[0].Primary {
		t.Fatalf("%+v", got)
	}
	// X11: no compositor asked.
	x11 := &fakeTools{env: map[string]string{"SWAYSOCK": "/s"}}
	if got := x11.tools().Displays(all[:1], 70); got[0].Name != "Display 1" || len(x11.ran) != 0 {
		t.Fatal(got, x11.ran)
	}
}
