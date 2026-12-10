package linuxscreen

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

// fakeMachine is a machine for the session resolver: loginctl's answers,
// the files that exist (path to owner uid), and this user's process
// environments. Nothing real is run or read.
type fakeMachine struct {
	sessions   string
	show       map[string]string
	files      map[string]int
	environs   []map[string]string
	noLoginctl bool
	calls      [][]string
}

func (m *fakeMachine) probe() SessionProbe {
	return SessionProbe{
		UID:  1000,
		Home: "/home/alice",
		Run: func(cmd string, args ...string) (string, bool) {
			m.calls = append(m.calls, append([]string{cmd}, args...))
			if cmd != "loginctl" || m.noLoginctl {
				return "", false
			}
			switch args[0] {
			case "list-sessions":
				return m.sessions, true
			case "show-session":
				s, ok := m.show[args[1]]
				return s, ok
			}
			return "", false
		},
		Exists: func(p string) bool {
			if _, ok := m.files[p]; ok {
				return true
			}
			for f := range m.files {
				if strings.HasPrefix(f, p+"/") {
					return true
				}
			}
			return false
		},
		Readdir: func(p string) []string {
			seen := map[string]bool{}
			var out []string
			for f := range m.files {
				if rest, ok := strings.CutPrefix(f, p+"/"); ok {
					n := strings.Split(rest, "/")[0]
					if !seen[n] {
						seen[n] = true
						out = append(out, n)
					}
				}
			}
			sort.Strings(out)
			return out
		},
		OwnerUID: func(p string) (int, bool) {
			uid, ok := m.files[p]
			return uid, ok
		},
		Environs: func() []map[string]string { return m.environs },
	}
}

func showSess(kv ...string) string {
	var b strings.Builder
	for i := 0; i+1 < len(kv); i += 2 {
		b.WriteString(kv[i] + "=" + kv[i+1] + "\n")
	}
	return b.String()
}

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// Ubuntu 24.04 (systemd 255): SESSION UID USER SEAT TTY STATE IDLE SINCE.
const gdmSessions = "     2 1000 alice seat0 tty2 active no -\n    c1  120 gdm   seat0 tty1 active no -\n"

func TestG202fGnomeOnXorg(t *testing.T) {
	m := &fakeMachine{
		sessions: gdmSessions,
		show: map[string]string{
			"2":  showSess("Id", "2", "Name", "alice", "Type", "x11", "Display", ":0", "Remote", "no", "Active", "yes", "Class", "user", "State", "active"),
			"c1": showSess("Id", "c1", "Name", "gdm", "Type", "wayland", "Display", "", "Remote", "no", "Active", "no", "Class", "greeter", "State", "online"),
		},
		files: map[string]int{"/run/user/1000/bus": 1000, "/run/user/1000/gdm/Xauthority": 1000, "/tmp/.X11-unix/X0": 1000, "/tmp/.X11-unix/X1024": 120},
		environs: []map[string]string{
			{"DISPLAY": ":0", "XAUTHORITY": "/run/user/1000/gdm/Xauthority", "XDG_CURRENT_DESKTOP": "ubuntu:GNOME", "XDG_SESSION_ID": "2", "XDG_SESSION_TYPE": "x11"},
		},
	}
	got := FindLinuxSession(envOf(map[string]string{"HOME": "/home/alice", "PATH": "/usr/bin"}), m.probe(), nil)
	want := &FoundSession{Source: "logind", Session: "2", Env: map[string]string{
		"DISPLAY":                  ":0",
		"XAUTHORITY":               "/run/user/1000/gdm/Xauthority",
		"XDG_CURRENT_DESKTOP":      "ubuntu:GNOME",
		"XDG_SESSION_TYPE":         "x11",
		"XDG_RUNTIME_DIR":          "/run/user/1000",
		"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	// Only this user's sessions are looked at, not the greeter's.
	var shown []string
	for _, c := range m.calls {
		if c[1] == "show-session" {
			shown = append(shown, c[2])
		}
	}
	if !reflect.DeepEqual(shown, []string{"2"}) {
		t.Fatal(shown)
	}

	// No process to copy from: GDM's Xauthority, and what the server
	// already has (a systemd user service's runtime dir and bus) stays.
	m = &fakeMachine{
		sessions: gdmSessions,
		show:     map[string]string{"2": showSess("Type", "x11", "Display", ":1", "Remote", "no", "Active", "yes", "Class", "user", "State", "active")},
		files:    map[string]int{"/run/user/1000/bus": 1000, "/run/user/1000/gdm/Xauthority": 1000, "/home/alice/.Xauthority": 1000},
	}
	got = FindLinuxSession(envOf(map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000", "DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus"}), m.probe(), nil)
	if !reflect.DeepEqual(got.Env, map[string]string{"DISPLAY": ":1", "XAUTHORITY": "/run/user/1000/gdm/Xauthority", "XDG_SESSION_TYPE": "x11"}) || got.Session != "2" {
		t.Fatalf("%+v", got)
	}
}

func TestG202fGnomeOnWayland(t *testing.T) {
	m := &fakeMachine{
		sessions: gdmSessions,
		show:     map[string]string{"2": showSess("Type", "wayland", "Display", "", "Remote", "no", "Active", "yes", "Class", "user", "State", "active")},
		files:    map[string]int{"/run/user/1000/bus": 1000, "/run/user/1000/wayland-0": 1000, "/run/user/1000/wayland-0.lock": 1000, "/tmp/.X11-unix/X0": 1000},
		environs: []map[string]string{{"WAYLAND_DISPLAY": "wayland-0", "DISPLAY": ":0", "XDG_CURRENT_DESKTOP": "ubuntu:GNOME", "XAUTHORITY": "/run/user/1000/.mutter-Xwaylandauth.ABC123"}},
	}
	got := FindLinuxSession(envOf(nil), m.probe(), nil)
	want := &FoundSession{Source: "logind", Session: "2", Env: map[string]string{
		"WAYLAND_DISPLAY":          "wayland-0",
		"DISPLAY":                  ":0",
		"XAUTHORITY":               "/run/user/1000/.mutter-Xwaylandauth.ABC123",
		"XDG_CURRENT_DESKTOP":      "ubuntu:GNOME",
		"XDG_RUNTIME_DIR":          "/run/user/1000",
		"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus",
		"XDG_SESSION_TYPE":         "wayland",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	// An Xwayland DISPLAY: the compositor beside it.
	if got := WaylandBesideXwayland(envOf(map[string]string{"DISPLAY": ":0"}), m.probe()); got["WAYLAND_DISPLAY"] != "wayland-0" || got["DISPLAY"] != "" {
		t.Fatal(got)
	}
	if WaylandBesideXwayland(envOf(map[string]string{"WAYLAND_DISPLAY": "wayland-1"}), m.probe()) != nil {
		t.Fatal("has its own")
	}
	if WaylandBesideXwayland(envOf(nil), (&fakeMachine{}).probe()) != nil {
		t.Fatal("no compositor")
	}
}

func TestG202fRemoteAndRank(t *testing.T) {
	// xrdp: a remote X session on :10 with the cookie in ~/.Xauthority.
	m := &fakeMachine{
		sessions: "  5 1000 alice - pts/0 active no -\n 12 1000 alice - - active no -\n",
		show: map[string]string{
			"5":  showSess("Type", "tty", "Display", "", "Remote", "yes", "Active", "yes", "Class", "user", "State", "active"),
			"12": showSess("Type", "x11", "Display", ":10", "Remote", "yes", "Active", "yes", "Class", "user", "State", "active"),
		},
		files: map[string]int{"/run/user/1000/bus": 1000, "/run/user/1000/gdm/Xauthority": 1000, "/home/alice/.Xauthority": 1000, "/tmp/.X11-unix/X10": 1000},
	}
	got := FindLinuxSession(envOf(nil), m.probe(), nil)
	if got.Session != "12" || got.Env["DISPLAY"] != ":10" || got.Env["XAUTHORITY"] != "/home/alice/.Xauthority" {
		t.Fatalf("%+v", got)
	}
	// The session in front wins: active before inactive, local before remote.
	m = &fakeMachine{
		sessions: "3 1000 alice seat0 tty2\n9 1000 alice - -\n4 1000 alice seat0 tty3\n",
		show: map[string]string{
			"3": showSess("Type", "x11", "Display", ":1", "Remote", "no", "Active", "no", "Class", "user", "State", "online"),
			"9": showSess("Type", "x11", "Display", ":10", "Remote", "yes", "Active", "yes", "Class", "user", "State", "active"),
			"4": showSess("Type", "x11", "Display", ":2", "Remote", "no", "Active", "yes", "Class", "user", "State", "active"),
		},
	}
	if got := FindLinuxSession(envOf(nil), m.probe(), nil); got.Env["DISPLAY"] != ":2" {
		t.Fatalf("%+v", got)
	}
	// A session on its way out is passed over.
	m.show["4"] = strings.Replace(m.show["4"], "State=active", "State=closing", 1)
	if got := FindLinuxSession(envOf(nil), m.probe(), nil); got.Env["DISPLAY"] != ":10" {
		t.Fatalf("%+v", got)
	}
}

func TestG202fSocketsAndNone(t *testing.T) {
	// startx from a tty: no graphical session in logind, an X socket of our own.
	m := &fakeMachine{
		sessions: "1 1000 alice seat0 tty1\n",
		show:     map[string]string{"1": showSess("Type", "tty", "Display", "", "Remote", "no", "Active", "yes", "Class", "user", "State", "active")},
		files:    map[string]int{"/tmp/.X11-unix/X0": 0, "/tmp/.X11-unix/X1": 1000, "/home/alice/.Xauthority": 1000},
	}
	want := &FoundSession{Source: "sockets", Env: map[string]string{"DISPLAY": ":1", "XAUTHORITY": "/home/alice/.Xauthority", "XDG_SESSION_TYPE": "x11"}}
	if got := FindLinuxSession(envOf(nil), m.probe(), nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	// wayland-2 before wayland-10: by number, not as text.
	m = &fakeMachine{files: map[string]int{"/run/user/1000/wayland-10": 1000, "/run/user/1000/wayland-2": 1000}}
	if got := FindLinuxSession(envOf(nil), m.probe(), nil); got.Env["WAYLAND_DISPLAY"] != "wayland-2" || got.Source != "sockets" {
		t.Fatalf("%+v", got)
	}
	// None: an ssh login only, no compositor, no X server of ours.
	m = &fakeMachine{
		sessions: "7 1000 alice - pts/0 active no -\n",
		show:     map[string]string{"7": showSess("Type", "tty", "Display", "", "Remote", "yes", "Active", "yes", "Class", "user", "State", "active")},
		files:    map[string]int{"/run/user/1000/bus": 1000, "/tmp/.X11-unix/X0": 120},
	}
	if got := FindLinuxSession(envOf(nil), m.probe(), nil); got != nil {
		t.Fatalf("%+v", got)
	}
	if got := FindLinuxSession(envOf(nil), (&fakeMachine{noLoginctl: true}).probe(), nil); got != nil {
		t.Fatalf("%+v", got)
	}
}

func TestG202fNative(t *testing.T) {
	m := &fakeMachine{sessions: gdmSessions}
	native := SessionEnvFrom(map[string]any{"DISPLAY": ":1", "XAUTHORITY": "/run/user/1000/gdm/Xauthority", "XDG_RUNTIME_DIR": "/run/user/1000", "HOME": "/root", "PATH": "x", "SWAYSOCK": "a\x00b", "NIRI_SOCKET": 3.0})
	if !reflect.DeepEqual(native, map[string]string{"DISPLAY": ":1", "XAUTHORITY": "/run/user/1000/gdm/Xauthority", "XDG_RUNTIME_DIR": "/run/user/1000"}) {
		t.Fatal(native)
	}
	got := FindLinuxSession(envOf(map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}), m.probe(), native)
	if !reflect.DeepEqual(got, &FoundSession{Source: "native", Env: map[string]string{"DISPLAY": ":1", "XAUTHORITY": "/run/user/1000/gdm/Xauthority"}}) {
		t.Fatalf("%+v", got)
	}
	if len(m.calls) != 0 {
		t.Fatal(m.calls)
	}
	if SessionEnvFrom(map[string]any{"XAUTHORITY": "/x"}) != nil || SessionEnvFrom("DISPLAY=:0") != nil || SessionEnvFrom(nil) != nil {
		t.Fatal("no display")
	}
	if got := ParseLoginctlSessions(gdmSessions, 1000); !reflect.DeepEqual(got, []string{"2"}) {
		t.Fatal(got)
	}
	if ParseLoginctlSessions("", 1000) != nil {
		t.Fatal("empty")
	}
}

func TestG202fAdopt(t *testing.T) {
	xorg := func(display string) SessionProbe {
		return (&fakeMachine{
			sessions: "2 1000 alice seat0 tty2\n",
			show:     map[string]string{"2": showSess("Type", "x11", "Display", display, "Remote", "no", "Active", "yes", "Class", "user", "State", "active")},
			files:    map[string]int{"/run/user/1000/gdm/Xauthority": 1000},
		}).probe()
	}
	env := map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000", "PATH": "/usr/bin"}
	var logged []string
	a := &SessionAdopter{
		Getenv:   func(k string) string { return env[k] },
		Setenv:   func(k, v string) { env[k] = v },
		Unsetenv: func(k string) { delete(env, k) },
		Logf:     func(f string, args ...any) { logged = append(logged, f) },
	}
	a.Adopt(nil, xorg(":0"))
	if !reflect.DeepEqual(env, map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000", "PATH": "/usr/bin", "DISPLAY": ":0", "XAUTHORITY": "/run/user/1000/gdm/Xauthority", "XDG_SESSION_TYPE": "x11"}) {
		t.Fatal(env)
	}
	// The same session again says nothing new.
	a.Adopt(nil, xorg(":0"))
	if len(logged) != 1 {
		t.Fatal(logged)
	}
	// A new login is found again.
	a.Adopt(nil, xorg(":1"))
	if env["DISPLAY"] != ":1" || len(logged) != 2 {
		t.Fatal(env, logged)
	}
	// The session gone: what was added goes too.
	if got := a.Adopt(nil, (&fakeMachine{}).probe()); got != nil {
		t.Fatalf("%+v", got)
	}
	if !reflect.DeepEqual(env, map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000", "PATH": "/usr/bin"}) {
		t.Fatal(env)
	}

	// A server with its own display is left alone.
	env = map[string]string{"DISPLAY": ":5"}
	m := &fakeMachine{}
	if got := a.Adopt(nil, m.probe()); got != nil || !reflect.DeepEqual(env, map[string]string{"DISPLAY": ":5"}) || len(m.calls) != 0 {
		t.Fatal(got, env, m.calls)
	}
}

func TestG202fNoSessionMessage(t *testing.T) {
	if got := NoSessionMessage("alice"); got != "No graphical session for the user alice. Log in to the desktop on this computer (a virtual desktop such as xrdp or VNC works too) and open the Alma app there" {
		t.Fatal(got)
	}
	if got := NoSessionMessage(""); !strings.HasPrefix(got, "No graphical session for this user. ") {
		t.Fatal(got)
	}
}
