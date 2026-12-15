package screenlive

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ---- a fake of the computer's own screen (never the native app's) ----

type fakeOwn struct {
	mu       sync.Mutex
	calls    []string
	shotErr  error
	winErr   error
	locked   bool
	service  bool
	unlockTo string
	closed   bool
	relocks  int
}

func (f *fakeOwn) note(c string) { f.mu.Lock(); defer f.mu.Unlock(); f.calls = append(f.calls, c) }

func (f *fakeOwn) of(prefix string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

func idOr(p *int64) string {
	if p == nil {
		return "-"
	}
	return jsonx.FormatNumber(float64(*p))
}

func (f *fakeOwn) screen() *OwnScreen {
	return &OwnScreen{
		Shot: func(ctx context.Context, a OwnShot) (*Frame, error) {
			f.note("shot " + idOr(a.DisplayID) + " " + jsonx.FormatNumber(a.MaxWidth) + " " + jsonx.MarshalString(a.Cursor))
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.shotErr != nil {
				return nil, f.shotErr
			}
			return &Frame{Data: jpegA, Width: 1600, Height: 900}, nil
		},
		ShotWindow: func(ctx context.Context, a OwnShot) (*Frame, *jsonx.Object, error) {
			f.note("shotWindow " + idOr(a.WindowID))
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.winErr != nil {
				return nil, nil, f.winErr
			}
			return &Frame{Data: jpegB, Width: 800, Height: 600}, obj("app", "Notepad", "title", "notes.txt", "width", 800.4, "height", 600.0, "displayId", 65537.0), nil
		},
		Input: func(ctx context.Context, args *jsonx.Object) error {
			f.note("input " + jsonx.MarshalString(args))
			return nil
		},
		Displays: func(ctx context.Context) ([]ScreenDisplay, error) {
			return []ScreenDisplay{
				{ID: 2, Name: "Display 1", Width: 1920, Height: 1080, Scale: 1},
				{ID: 65537, Name: "DELL U2720Q", Width: 2560, Height: 1440, Scale: 1.5, Primary: true},
			}, nil
		},
		Windows: func(ctx context.Context, icons bool, thumbWidth int) ([]*jsonx.Object, error) {
			f.note("windows " + jsonx.MarshalString(icons) + " " + jsonx.FormatNumber(float64(thumbWidth)))
			return []*jsonx.Object{
				obj("id", 9.0, "app", "Notepad", "title", "notes.txt", "width", 800.4, "height", 599.6, "pid", 10.0),
				obj("id", 11.0, "app", "Paint", "title", "untitled", "width", 640.0, "height", 480.0, "pid", 12.0),
			}, nil
		},
		FocusWindow: func(ctx context.Context, id int64) error {
			f.note("focus " + jsonx.FormatNumber(float64(id)))
			return nil
		},
		CloseWindow: func(ctx context.Context, id int64) error {
			f.note("close " + jsonx.FormatNumber(float64(id)))
			return nil
		},
		SessionState: func(ctx context.Context) (bool, bool, error) {
			f.note("state")
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.locked, f.service, nil
		},
		Unlock: func(ctx context.Context, pw string) (string, error) {
			f.note("unlock " + pw)
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.unlockTo == "unlocked" {
				f.locked = false
			}
			return f.unlockTo, nil
		},
		Lock: func(ctx context.Context) error {
			f.note("lock")
			f.mu.Lock()
			defer f.mu.Unlock()
			f.locked = true
			return nil
		},
		Close:        func() { f.mu.Lock(); defer f.mu.Unlock(); f.closed = true },
		HonorsCursor: true,
	}
}

// ownRig: a Windows computer, its own app grabbing; the Mac helper never answers.
func ownRig(t *testing.T, f *fakeOwn, problem string) *rig {
	t.Helper()
	r := newRig(t, twoDisplays)
	r.helper.answer = func(lane, cmd string, args *jsonx.Object) (any, error) {
		t.Errorf("the Mac helper was called: %s", cmd)
		return nil, nil
	}
	r.hub.d.Helper = nil
	r.hub.d.HelperAvailable = func() bool { return false }
	r.hub.d.OwnGrabs = "windows"
	r.hub.d.OpenOwn = func(ctx context.Context) (*OwnScreen, string) {
		if problem != "" {
			return nil, problem
		}
		return f.screen(), ""
	}
	r.hub.d.OwnRelock = func(ctx context.Context) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.relocks++
		return nil
	}
	return r
}

func opened(s *Session) func() bool {
	return func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.own != nil }
}

func TestG201g2OpenProblem(t *testing.T) {
	f := &fakeOwn{}
	r := ownRig(t, f, "Open the Alma app on this computer to stream and control its screen")
	s := r.hub.Open(r.conn, Options{})
	t.Cleanup(s.Close)
	settle(t, "status", func() bool { return len(r.conn.sent("status")) == 1 })
	want := `{"type":"status","bound":false,"displayId":1,"width":1512,"height":982,"scale":2,"mode":"jpeg","locked":false,"platform":"windows",` +
		`"unlockAtComputer":false,"error":"Open the Alma app on this computer to stream and control its screen"}`
	if got := jsonx.MarshalString(r.conn.sent("status")[0]); got != want {
		t.Fatalf("status\n got %s\nwant %s", got, want)
	}
	// Nothing to grab: the pump never runs.
	r.clock.advance(5 * time.Second)
	if len(r.conn.sent("frame")) != 0 || len(f.calls) != 0 {
		t.Fatal("grabbed", f.calls)
	}
	// The windows list says why.
	s.Message([]byte(`{"type":"windows"}`))
	settle(t, "windows", func() bool { return len(r.conn.sent("windows")) == 1 })
	if w := r.conn.sent("windows")[0]; w.Val("error") != "Choosing a window is only available on macOS and Windows" {
		t.Fatal(w)
	}
	s.Message([]byte(`{"type":"unlock","password":"pw"}`))
	if u := r.conn.sent("unlock_result"); len(u) != 1 || u[0].Val("error") != "Unlocking is only available on macOS and Windows" {
		t.Fatal(u)
	}
}

func TestG201g2DisplayShotsWindowsAndInput(t *testing.T) {
	f := &fakeOwn{}
	r := ownRig(t, f, "")
	s := r.hub.Open(r.conn, Options{})
	settle(t, "opened", opened(s))
	settle(t, "status", func() bool { return len(r.conn.sent("status")) == 1 })
	want := `{"type":"status","bound":true,"displayId":65537,"width":2560,"height":1440,"scale":1.5,"mode":"jpeg","locked":false,"platform":"windows",` +
		`"displays":[{"id":2,"name":"Display 1","width":1920,"height":1080,"scale":1,"primary":false},{"id":65537,"name":"DELL U2720Q","width":2560,"height":1440,"scale":1.5,"primary":true}],` +
		`"windows":true,"windowOrb":true,"windowClose":"windows","windowFocus":true,"unlockAtComputer":false}`
	if got := jsonx.MarshalString(r.conn.sent("status")[0]); got != want {
		t.Fatalf("status\n got %s\nwant %s", got, want)
	}
	// The app is asked once whether the service sees a lock screen.
	settle(t, "state", func() bool { return len(f.of("state")) == 1 })
	r.clock.advance(0)
	settle(t, "first frame", func() bool { return len(r.conn.sent("frame")) == 1 })
	if c := f.of("shot "); !strings.HasPrefix(c[0], "shot 65537 ") || !strings.HasSuffix(c[0], " true") {
		t.Fatal(c)
	}
	if fr := r.conn.sent("frame")[0]; fr.Val("data") != jpegA || fr.Val("width") != float64(1600) {
		t.Fatal(fr)
	}
	// The app leaves the cursor out when asked: the phone draws none.
	if p := r.conn.sent("pointer"); len(p) != 1 || p[0].Val("phone") != false {
		t.Fatalf("pointer %v", p)
	}

	// Windows: listed by the app, rounded; focused and closed by it.
	s.Message([]byte(`{"type":"windows"}`))
	settle(t, "windows", func() bool { return len(r.conn.sent("windows")) == 1 })
	if c := f.of("windows"); len(c) != 1 || c[0] != "windows true 400" {
		t.Fatal(c)
	}
	if w := jsonx.MarshalString(r.conn.sent("windows")[0]); !strings.Contains(w, `"width":800,"height":600`) {
		t.Fatal(w)
	}
	s.Message([]byte(`{"type":"focus_window","id":11}`))
	settle(t, "focused", func() bool { return len(f.of("focus ")) == 1 })
	s.Message([]byte(`{"type":"close_window","id":9}`))
	settle(t, "closed", func() bool { return len(f.of("close ")) == 1 })
	if c := f.of("close "); c[0] != "close 9" {
		t.Fatal(c)
	}

	// Input goes to the app; a key held has no halves there; no scrollbar to drag.
	s.Message([]byte(`{"type":"pointer","action":"click","x":0.25,"y":0.5}`))
	s.Message([]byte(`{"type":"key","key":"w","phase":"down"}`))
	s.Message([]byte(`{"type":"key","key":"w","phase":"up"}`))
	s.Message([]byte(`{"type":"scroll_to","x":0.5,"y":0.5,"value":0.3}`))
	s.Message([]byte(`{"type":"text","text":"hi"}`))
	settle(t, "inputs", func() bool { return len(f.of("input ")) == 3 })
	got := strings.Join(f.of("input "), "\n")
	wantIn := `input {"kind":"pointer","action":"click","x":0.25,"y":0.5,"button":"left","display_id":65537}` + "\n" +
		`input {"kind":"key","key":"w","display_id":65537}` + "\n" +
		`input {"kind":"text","text":"hi","display_id":65537}`
	if got != wantIn {
		t.Fatalf("inputs\n%s", got)
	}
	// The phone's display and the menu bar are a Mac's.
	s.Message([]byte(`{"type":"phone_display","size":{"w":390,"h":844}}`))
	settle(t, "phone display", func() bool {
		st := r.conn.sent("status")
		return len(st) > 0 && st[len(st)-1].Val("phoneDisplayError") != nil
	})
	s.Close()
	settle(t, "own closed", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.closed })
	time.Sleep(20 * time.Millisecond)
	if n := len(f.of("input ")); n != 3 {
		t.Fatal("a key let go on the way out", f.calls)
	}
}

func TestG201g2WindowShotAndGone(t *testing.T) {
	f := &fakeOwn{}
	r := ownRig(t, f, "")
	wid := int64(9)
	s := r.hub.Open(r.conn, Options{WindowID: &wid})
	t.Cleanup(s.Close)
	settle(t, "focused", func() bool { return len(f.of("focus 9")) == 1 })
	settle(t, "armed", armed(s))
	r.clock.advance(0)
	settle(t, "first frame", func() bool { return len(r.conn.sent("frame")) == 1 })
	if c := f.of("shotWindow"); len(c) != 1 || c[0] != "shotWindow 9" {
		t.Fatal(f.calls)
	}
	st := r.conn.sent("status")
	if len(st) != 1 || !strings.Contains(jsonx.MarshalString(st[0]), `"window":{"id":9,"app":"Notepad","title":"notes.txt"}`) || st[0].Val("width") != float64(800) {
		t.Fatalf("status %v", st)
	}
	// Closed under the phone: back to the display.
	f.mu.Lock()
	f.winErr = &CodedError{Code: "window_closed", Message: "The window was closed"}
	f.mu.Unlock()
	settle(t, "pump idle", func() bool { return r.pending(s) })
	r.clock.advance(jpegInterval)
	settle(t, "gone", func() bool {
		st := r.conn.sent("status")
		return st[len(st)-1].Val("windowClosed") == true
	})
	settle(t, "rescheduled", func() bool { return r.pending(s) })
	r.clock.advance(0)
	settle(t, "display shot", func() bool { return len(f.of("shot ")) == 1 })
}

func TestG201g2LockedAtComputerAndService(t *testing.T) {
	f := &fakeOwn{shotErr: &CodedError{Code: "locked", Message: "This computer is locked: unlock it there"}}
	r := ownRig(t, f, "")
	s := r.hub.Open(r.conn, Options{})
	t.Cleanup(s.Close)
	settle(t, "opened", opened(s))
	r.clock.advance(0)
	settle(t, "told", func() bool {
		st := r.conn.sent("status")
		return len(st) == 2 && st[1].Val("unlockAtComputer") == true
	})
	if st := r.conn.sent("status")[1]; st.Val("error") != "This computer is locked: unlock it there" {
		t.Fatal(st)
	}
	if e := r.conn.sent("error"); len(e) != 1 || e[0].Val("code") != "locked" {
		t.Fatal(e)
	}
	// Unlocked at the computer: the picture is back, so is the status.
	f.mu.Lock()
	f.shotErr = nil
	f.mu.Unlock()
	settle(t, "pump idle", func() bool { return r.pending(s) })
	r.clock.advance(time.Second)
	settle(t, "back", func() bool {
		st := r.conn.sent("status")
		return len(st) == 3 && st[2].Val("unlockAtComputer") == false && st[2].Val("error") == nil
	})
	settle(t, "frame", func() bool { return len(r.conn.sent("frame")) == 1 })
}

func TestG201g2LockScreenThroughTheService(t *testing.T) {
	f := &fakeOwn{service: true, locked: true, unlockTo: "still_locked"}
	r := ownRig(t, f, "")
	s := r.hub.Open(r.conn, Options{})
	settle(t, "opened", opened(s))
	settle(t, "locked", func() bool {
		st := r.conn.sent("status")
		return len(st) > 0 && st[len(st)-1].Val("locked") == true
	})
	s.Message([]byte(`{"type":"unlock","password":"wrong"}`))
	settle(t, "refused", func() bool { return len(r.conn.sent("unlock_result")) == 1 })
	if u := r.conn.sent("unlock_result")[0]; jsonx.MarshalString(u) != `{"type":"unlock_result","ok":false,"outcome":"still_locked"}` {
		t.Fatal(u)
	}
	f.mu.Lock()
	f.unlockTo = "unlocked"
	f.mu.Unlock()
	s.Message([]byte(`{"type":"unlock","password":"right"}`))
	settle(t, "unlocked", func() bool { return len(r.conn.sent("unlock_result")) == 2 })
	if u := r.conn.sent("unlock_result")[1]; u.Val("ok") != true || u.Val("outcome") != "unlocked" {
		t.Fatal(u)
	}
	settle(t, "status unlocked", func() bool {
		st := r.conn.sent("status")
		return st[len(st)-1].Val("locked") == false
	})
	if c := f.of("unlock "); len(c) != 2 || c[1] != "unlock right" {
		t.Fatal(c)
	}
	// Unlocked from the phone and the phone has gone: locked again.
	s.Close()
	r.clock.advance(relockGrace)
	f.mu.Lock()
	n := f.relocks
	f.mu.Unlock()
	if n != 1 {
		t.Fatalf("relocks %d", n)
	}

	// Locked from the phone: the app locks it and the poll sees it.
	f2 := &fakeOwn{service: true}
	r2 := ownRig(t, f2, "")
	s2 := r2.hub.Open(r2.conn, Options{})
	t.Cleanup(s2.Close)
	settle(t, "opened", opened(s2))
	settle(t, "first poll", func() bool { s2.mu.Lock(); defer s2.mu.Unlock(); return !s2.lockChecking })
	s2.Message([]byte(`{"type":"lock"}`))
	settle(t, "locked", func() bool {
		st := r2.conn.sent("status")
		return len(st) > 0 && st[len(st)-1].Val("locked") == true
	})
	if len(f2.of("lock")) != 1 {
		t.Fatal(f2.calls)
	}
}
