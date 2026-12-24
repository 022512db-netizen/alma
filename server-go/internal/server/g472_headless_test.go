package server

import (
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/linuxscreen"
)

func TestLinuxHasDesktop(t *testing.T) {
	f := &linuxFake{env: map[string]string{}, now: time.Unix(1, 0)}
	r := f.reach()
	if linuxHasDesktop(f, r) || linuxHasDesktop(nil, r) {
		t.Fatal("a server nobody is signed in to has no desktop")
	}
	for _, k := range []string{"DISPLAY", "WAYLAND_DISPLAY"} {
		f.env = map[string]string{k: "x"}
		if !linuxHasDesktop(nil, r) {
			t.Fatalf("%s is set: there is a desktop", k)
		}
	}
	f.env = map[string]string{}
	// Started outside the session (systemd, ssh), as alma-server is.
	probe := r.Probe()
	probe.Run = func(cmd string, args ...string) (string, bool) {
		if args[0] == "list-sessions" {
			return "2 1000 tess seat0 tty2\n", true
		}
		return "Id=2\nType=x11\nDisplay=:0\nRemote=no\nActive=yes\nClass=user\nState=active\n", true
	}
	r.Probe = func() linuxscreen.SessionProbe { return probe }
	if !linuxHasDesktop(nil, r) {
		t.Fatal("this user's own session is a desktop")
	}
}

func TestHeadlessIsLookedForOffTheRequest(t *testing.T) {
	now := time.Unix(100, 0)
	desktop, asked := make(chan bool), 0
	c := &headlessCheck{now: func() time.Time { return now }, look: func() bool { asked++; return <-desktop }}
	settle := func(v bool) {
		t.Helper()
		desktop <- v
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
			c.mu.Lock()
			done := !c.looking
			c.mu.Unlock()
			if done {
				return
			}
			if time.Now().After(end) {
				t.Fatal("the look never ended")
			}
		}
	}
	if c.headless() || c.headless() { // answers at once, and asks once
		t.Fatal("not known yet is not headless")
	}
	settle(false)
	if !c.headless() {
		t.Fatal("no desktop was found")
	}
	now = now.Add(headlessEvery) // someone signed in to one since
	if !c.headless() {
		t.Fatal("the last answer holds while it looks again")
	}
	settle(true)
	if c.headless() || asked != 2 {
		t.Fatalf("a desktop now; asked %d times", asked)
	}
}
