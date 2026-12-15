package screenlive

import (
	"context"
	"testing"
	"time"
)

// linuxRig: a Linux desktop's own screen; its lock screen has no service,
// only keys.
func linuxRig(t *testing.T, f *fakeOwn) *rig {
	t.Helper()
	r := ownRig(t, f, "")
	r.hub.d.OwnGrabs = "linux"
	r.hub.d.OpenOwn = func(context.Context) (*OwnScreen, string) {
		sc := f.screen()
		sc.Windows, sc.ShotWindow, sc.FocusWindow, sc.CloseWindow = nil, nil, nil, nil
		sc.SessionState, sc.Unlock, sc.Lock = nil, nil, nil
		return sc, ""
	}
	return r
}

func (f *fakeOwn) set(err error) { f.mu.Lock(); f.shotErr = err; f.mu.Unlock() }

func relocksOf(f *fakeOwn) int { f.mu.Lock(); defer f.mu.Unlock(); return f.relocks }

func TestG202kLinuxTypeToUnlock(t *testing.T) {
	f := &fakeOwn{shotErr: &CodedError{Code: "locked", Message: "This computer is locked"}}
	r := linuxRig(t, f)
	nine := int64(9)
	s := r.hub.Open(r.conn, Options{WindowID: &nine})
	settle(t, "opened", opened(s))
	s.mu.Lock()
	w := s.windowID
	s.mu.Unlock()
	if w != nil {
		t.Fatal("Linux shows the display")
	}
	r.clock.advance(0)
	settle(t, "told", func() bool {
		st := r.conn.sent("status")
		last := st[len(st)-1]
		return last.Val("typeToUnlock") == true && last.Val("typeUnlock") == true && last.Val("unlockAtComputer") == true
	})

	// A wrong password: typed, and the picture never comes back.
	s.Message([]byte(`{"type":"unlock","password":"wrong"}`))
	settle(t, "typed", func() bool { return len(f.of("input ")) == 2 })
	want := []string{
		`input {"kind":"text","text":"wrong","display_id":65537}`,
		`input {"kind":"key","key":"return","display_id":65537}`,
	}
	if got := f.of("input "); got[0] != want[0] || got[1] != want[1] {
		t.Fatal(got)
	}
	settle(t, "still locked", func() bool {
		r.clock.advance(time.Second)
		return len(r.conn.sent("unlock_result")) == 1
	})
	if u := r.conn.sent("unlock_result")[0]; u.Val("ok") != false || u.Val("outcome") != "still_locked" {
		t.Fatal(u)
	}

	// The right one: the picture is back, so it took.
	s.Message([]byte(`{"type":"unlock","password":"right"}`))
	settle(t, "typed", func() bool { return len(f.of("input ")) == 4 })
	f.set(nil)
	settle(t, "unlocked", func() bool {
		r.clock.advance(250 * time.Millisecond)
		return len(r.conn.sent("unlock_result")) == 2
	})
	if u := r.conn.sent("unlock_result")[1]; u.Val("ok") != true || u.Val("outcome") != "unlocked" {
		t.Fatal(u)
	}
	st := r.conn.sent("status")
	if last := st[len(st)-1]; last.Val("typeToUnlock") != nil || last.Val("unlockAtComputer") != false {
		t.Fatal(last)
	}
	// Unlocked from the phone and the phone has gone: locked again.
	s.Close()
	r.clock.advance(relockGrace)
	if n := relocksOf(f); n != 1 {
		t.Fatalf("relocks %d", n)
	}
}

// The password typed blind on the phone's own keyboard: the desktop that
// unlocks right after was unlocked by the phone.
func TestG202kLinuxTypedBlind(t *testing.T) {
	f := &fakeOwn{shotErr: &CodedError{Code: "locked", Message: "This computer is locked"}}
	r := linuxRig(t, f)
	s := r.hub.Open(r.conn, Options{})
	settle(t, "opened", opened(s))
	r.clock.advance(0)
	settle(t, "told", func() bool {
		st := r.conn.sent("status")
		return st[len(st)-1].Val("typeToUnlock") == true
	})
	s.Message([]byte(`{"type":"text","text":"secret"}`))
	settle(t, "typed", func() bool { return len(f.of("input ")) == 1 })
	f.set(nil)
	settle(t, "back", func() bool {
		r.clock.advance(time.Second)
		st := r.conn.sent("status")
		return st[len(st)-1].Val("unlockAtComputer") == false
	})
	s.Close()
	r.clock.advance(relockGrace)
	if n := relocksOf(f); n != 1 {
		t.Fatalf("relocks %d", n)
	}

	// Unlocked at the desk, the phone idle: it stays the desk's.
	f2 := &fakeOwn{shotErr: &CodedError{Code: "locked", Message: "This computer is locked"}}
	r2 := linuxRig(t, f2)
	s2 := r2.hub.Open(r2.conn, Options{})
	settle(t, "opened", opened(s2))
	r2.clock.advance(0)
	settle(t, "told", func() bool {
		st := r2.conn.sent("status")
		return st[len(st)-1].Val("typeToUnlock") == true
	})
	f2.set(nil)
	settle(t, "back", func() bool {
		r2.clock.advance(time.Second)
		st := r2.conn.sent("status")
		return st[len(st)-1].Val("unlockAtComputer") == false
	})
	s2.Close()
	r2.clock.advance(relockGrace)
	if n := relocksOf(f2); n != 0 {
		t.Fatalf("relocks %d", n)
	}
}

func TestG202kLinuxPlatformAndDesktopStatus(t *testing.T) {
	f := &fakeOwn{}
	r := linuxRig(t, f)
	r.hub.d.Desktop = func() string { return "omarchy" }
	s := r.hub.Open(r.conn, Options{})
	t.Cleanup(s.Close)
	settle(t, "opened", opened(s))
	settle(t, "status", func() bool { return len(r.conn.sent("status")) >= 1 })
	st := r.conn.sent("status")[len(r.conn.sent("status"))-1]
	if st.Val("platform") != "linux" || st.Val("desktop") != "omarchy" {
		t.Fatalf("status platform=%v desktop=%v", st.Val("platform"), st.Val("desktop"))
	}
}
