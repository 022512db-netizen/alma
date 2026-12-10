package screenlive

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ctlAnswers scripts the helper per command; anything else answers ok.
type ctlAnswers struct {
	mu sync.Mutex
	by map[string]func(args *jsonx.Object) (any, error)
}

func (a *ctlAnswers) set(cmd string, f func(args *jsonx.Object) (any, error)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.by[cmd] = f
}

func ctlRig(t *testing.T, opts Options) (*rig, *Session, *ctlAnswers) {
	t.Helper()
	r := newRig(t, twoDisplays)
	a := &ctlAnswers{by: map[string]func(*jsonx.Object) (any, error){}}
	r.helper.answer = func(lane, cmd string, args *jsonx.Object) (any, error) {
		a.mu.Lock()
		f := a.by[cmd]
		a.mu.Unlock()
		if f != nil {
			return f(args)
		}
		switch cmd {
		case "shot_display":
			return obj("data", jpegA, "width", 10.0, "height", 10.0), nil
		case "session_state":
			return obj("locked", false), nil
		}
		return obj("ok", true), nil
	}
	s := r.hub.Open(r.conn, opts)
	t.Cleanup(s.Close)
	settle(t, "first lock check", func() bool { return len(r.helper.of("session_state")) == 1 })
	settle(t, "lock check done", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.lockChecking })
	return r, s, a
}

func ctlRows(rows ...*jsonx.Object) func(*jsonx.Object) (any, error) {
	list := make([]any, len(rows))
	for i, r := range rows {
		list[i] = r
	}
	return func(*jsonx.Object) (any, error) { return obj("windows", list), nil }
}

func TestG201cWindowsList(t *testing.T) {
	r, s, a := ctlRig(t, Options{Bin: true})
	a.set("screen_windows", ctlRows(
		obj("id", 11.0, "pid", 100.0, "app", "Notes", "title", "Groceries", "width", 640.5, "height", 399.4, "focused", true),
		obj("id", 12.0, "pid", 200.0, "app", "Safari", "title", "alma.now", "width", 1200.0, "height", 800.0),
	))
	s.Message([]byte(`{"type":"windows"}`))
	settle(t, "full list", func() bool { return len(r.conn.sent("windows")) == 1 })
	if c := r.helper.of("screen_windows")[0]; c.Lane != "" || c.Args != `{"icons":true,"thumb_width":400}` {
		t.Fatal(c)
	}
	want := `{"type":"windows","windows":[{"id":11,"pid":100,"app":"Notes","title":"Groceries","width":641,"height":399,"focused":true},{"id":12,"pid":200,"app":"Safari","title":"alma.now","width":1200,"height":800}]}`
	if got := jsonx.MarshalString(r.conn.sent("windows")[0]); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// The dock's light list: icons, no thumbnails; the same list twice is "unchanged".
	s.Message([]byte(`{"type":"windows","light":true}`))
	settle(t, "light list", func() bool { return len(r.conn.sent("windows")) == 2 })
	if c := r.helper.of("screen_windows")[1]; c.Args != `{"icons":true,"thumb_width":0}` {
		t.Fatal(c)
	}
	if w := r.conn.sent("windows")[1]; w.Val("light") != true || len(w.Val("windows").([]any)) != 2 {
		t.Fatal(jsonx.MarshalString(w))
	}
	s.Message([]byte(`{"type":"windows","light":true,"icons":false}`))
	settle(t, "unchanged", func() bool { return len(r.conn.sent("windows")) == 3 })
	if got := jsonx.MarshalString(r.conn.sent("windows")[2]); got != `{"type":"windows","light":true,"unchanged":true}` {
		t.Fatal(got)
	}
	if c := r.helper.of("screen_windows")[2]; c.Args != `{"icons":false,"thumb_width":0}` {
		t.Fatal(c)
	}
	// fresh: the whole list again.
	s.Message([]byte(`{"type":"windows","light":true,"fresh":true}`))
	settle(t, "fresh", func() bool { return len(r.conn.sent("windows")) == 4 })
	if w := r.conn.sent("windows")[3]; w.Has("unchanged") {
		t.Fatal(jsonx.MarshalString(w))
	}
	// A failed listing says why.
	a.set("screen_windows", func(*jsonx.Object) (any, error) {
		return nil, &HelperError{Code: "failed", Message: "Screen Recording is off"}
	})
	s.Message([]byte(`{"type":"windows","light":true}`))
	settle(t, "error", func() bool { return len(r.conn.sent("windows")) == 5 })
	if got := jsonx.MarshalString(r.conn.sent("windows")[4]); got != `{"type":"windows","windows":[],"error":"Screen Recording is off","light":true}` {
		t.Fatal(got)
	}

	// No helper: nothing to choose from.
	n := newRig(t, nil)
	n.hub.d.HelperAvailable = func() bool { return false }
	ns := n.hub.Open(n.conn, Options{})
	t.Cleanup(ns.Close)
	ns.Message([]byte(`{"type":"windows"}`))
	if got := jsonx.MarshalString(n.conn.sent("windows")[0]); got != `{"type":"windows","windows":[],"error":"Choosing a window is only available on macOS and Windows"}` {
		t.Fatal(got)
	}
}

func TestG201cFocusWindowAndPrevious(t *testing.T) {
	r, s, a := ctlRig(t, Options{Bin: true})
	a.set("screen_windows", ctlRows(
		obj("id", 11.0, "pid", 100.0, "focused", true),
		obj("id", 12.0, "pid", 100.0),
		obj("id", 13.0, "pid", 300.0),
	))
	s.Message([]byte(`{"type":"focus_window","id":13}`))
	settle(t, "light list after", func() bool { return len(r.conn.sent("windows")) == 1 })
	if c := r.helper.of("focus_window"); len(c) != 1 || c[0].Lane != "input" || c[0].Args != `{"window_id":13}` {
		t.Fatal(c)
	}
	if c := r.helper.of("screen_windows")[0]; c.Args != `{"icons":false,"thumb_width":0}` {
		t.Fatal(c)
	}
	// The orb's lower half: the front window of the app before.
	s.Message([]byte(`{"type":"focus_previous"}`))
	settle(t, "previous focused", func() bool { return len(r.helper.of("focus_window")) == 2 })
	if c := r.helper.of("focus_window")[1]; c.Args != `{"window_id":13}` {
		t.Fatal(c)
	}
	settle(t, "orb list", func() bool { return len(r.conn.sent("windows")) == 2 })
	// Bad ids and a closed window.
	s.Message([]byte(`{"type":"focus_window","id":1.5}`))
	s.Message([]byte(`{"type":"focus_window"}`))
	a.set("focus_window", func(*jsonx.Object) (any, error) {
		return nil, &HelperError{Code: "window_closed", Message: "window 14 was closed"}
	})
	s.Message([]byte(`{"type":"focus_window","id":14}`))
	settle(t, "closed", func() bool { return len(r.conn.sent("error")) == 1 })
	if got := jsonx.MarshalString(r.conn.sent("error")[0]); got != `{"type":"error","message":"The window was closed"}` {
		t.Fatal(got)
	}
	if n := len(r.helper.of("focus_window")); n != 3 {
		t.Fatalf("focus calls %d", n)
	}

	// A window shown alone takes no dock switches.
	w, ws, _ := ctlRig(t, Options{WindowID: func() *int64 { v := int64(42); return &v }()})
	ws.Message([]byte(`{"type":"focus_window","id":13}`))
	ws.Message([]byte(`{"type":"focus_previous"}`))
	time.Sleep(20 * time.Millisecond)
	for _, c := range w.helper.of("focus_window") {
		if c.Args == `{"window_id":13}` {
			t.Fatal(c)
		}
	}
	if len(w.helper.of("screen_windows")) != 0 {
		t.Fatal("previous window looked up")
	}
}

func TestG201cCloseWindow(t *testing.T) {
	r, s, a := ctlRig(t, Options{})
	s.Message([]byte(`{"type":"close_window","id":12}`))
	settle(t, "closed", func() bool { return len(r.helper.of("close_window")) == 1 })
	if c := r.helper.of("close_window")[0]; c.Lane != "" || c.Args != `{"window_id":12}` {
		t.Fatal(c)
	}
	a.set("close_window", func(*jsonx.Object) (any, error) {
		return nil, &HelperError{Code: "window_closed", Message: "gone"}
	})
	s.Message([]byte(`{"type":"close_window","id":13}`))
	settle(t, "second", func() bool { return len(r.helper.of("close_window")) == 2 })
	a.set("close_window", func(*jsonx.Object) (any, error) {
		return nil, &HelperError{Code: "failed", Message: "Accessibility is off"}
	})
	s.Message([]byte(`{"type":"close_window","id":14}`))
	s.Message([]byte(`{"type":"close_window","id":15}`))
	settle(t, "errors", func() bool { return len(r.conn.sent("error")) == 2 }) // forced: not throttled
	if got := jsonx.MarshalString(r.conn.sent("error")[0]); got != `{"type":"error","message":"Accessibility is off"}` {
		t.Fatal(got)
	}
}

func TestG201cClipboard(t *testing.T) {
	r := newRig(t, nil)
	r.helper.answer = shotAnswer(jpegA, 10, 10)
	var mu sync.Mutex
	board := "before the phone"
	var written []string
	transient := false
	r.hub.d.ReadClipboard = func(context.Context) (string, bool) { mu.Lock(); defer mu.Unlock(); return board, true }
	r.hub.d.WriteClipboard = func(_ context.Context, text string) error {
		mu.Lock()
		defer mu.Unlock()
		written = append(written, text)
		board = text
		return nil
	}
	r.hub.d.ClipboardTransient = func() bool { mu.Lock(); defer mu.Unlock(); return transient }
	setBoard := func(v string) { mu.Lock(); board = v; mu.Unlock() }
	reading := func(s *Session) func() bool {
		return func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.clipReading }
	}
	every := clipboardEvery()
	s := r.hub.Open(r.conn, Options{})
	t.Cleanup(s.Close)
	settle(t, "baseline", reading(s))
	// What was there before the socket opened stays.
	r.clock.advance(every)
	settle(t, "poll", reading(s))
	if c := r.conn.sent("clipboard"); len(c) != 0 {
		t.Fatal(c)
	}
	setBoard("copied on the Mac")
	r.clock.advance(every)
	settle(t, "copied", func() bool { return len(r.conn.sent("clipboard")) == 1 })
	if got := jsonx.MarshalString(r.conn.sent("clipboard")[0]); got != `{"type":"clipboard","text":"copied on the Mac"}` {
		t.Fatal(got)
	}
	r.clock.advance(every)
	settle(t, "poll", reading(s))
	if n := len(r.conn.sent("clipboard")); n != 1 {
		t.Fatalf("resent: %d", n)
	}
	// The phone's own typing (a transient paste) is not sent back.
	mu.Lock()
	transient = true
	board = "typed through a paste"
	mu.Unlock()
	r.clock.advance(every)
	settle(t, "poll", reading(s))
	mu.Lock()
	transient = false
	board = "copied on the Mac" // the paste put it back
	mu.Unlock()
	s.Message([]byte(`{"type":"text","text":"x"}`))
	r.clock.advance(every)
	settle(t, "poll", reading(s))
	if n := len(r.conn.sent("clipboard")); n != 1 {
		t.Fatalf("typing echoed: %d", n)
	}
	// Too long stays on the Mac.
	r.clock.advance(clipboardQuiet)
	setBoard(strings.Repeat("😀", clipboardMaxChars/2+1))
	r.clock.advance(every)
	settle(t, "poll", reading(s))
	if n := len(r.conn.sent("clipboard")); n != 1 {
		t.Fatalf("long sent: %d", n)
	}
	// The phone's clipboard comes over, pasted after it is set.
	s.Message([]byte(`{"type":"clipboard","text":"from the phone","paste":true}`))
	settle(t, "pasted", func() bool { return len(r.helper.of("remote_input")) == 2 })
	mu.Lock()
	if len(written) != 1 || written[0] != "from the phone" {
		t.Fatal(written)
	}
	mu.Unlock()
	if c := r.helper.of("remote_input")[1]; c.Args != `{"kind":"key","key":"cmd+v"}` {
		t.Fatal(c.Args)
	}
	r.clock.advance(every)
	settle(t, "poll", reading(s))
	if n := len(r.conn.sent("clipboard")); n != 1 {
		t.Fatalf("phone's text echoed: %d", n)
	}
	// It could not be set.
	r.hub.d.WriteClipboard = func(context.Context, string) error { return errors.New("pasteboard busy") }
	s.Message([]byte(`{"type":"clipboard","text":"again"}`))
	settle(t, "error", func() bool { return len(r.conn.sent("error")) == 1 })
	if got := r.conn.sent("error")[0].Val("message"); got != "Couldn't set the clipboard: pasteboard busy" {
		t.Fatal(got)
	}

	// Dry run: logged, never set.
	d := newRig(t, nil)
	d.hub.d.DryRun = true
	d.hub.d.ReadClipboard = func(context.Context) (string, bool) { t.Error("read in dry run"); return "", false }
	ds := d.hub.Open(d.conn, Options{})
	t.Cleanup(ds.Close)
	ds.Message([]byte(`{"type":"clipboard","text":"héllo","paste":true}`))
	found := false
	for _, l := range *d.logs {
		found = found || l == `[screen-live] dry-run clipboard {"chars":5,"paste":true}`
	}
	if !found {
		t.Fatal(*d.logs)
	}
}

func TestG201cFocus(t *testing.T) {
	r, s, a := ctlRig(t, Options{})
	var mu sync.Mutex
	editable := true
	a.set("remote_focus", func(*jsonx.Object) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		return obj("editable", editable, "secure", false), nil
	})
	idle := func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.focusChecking }
	s.Message([]byte(`{"type":"pointer","action":"click","x":0.5,"y":0.5}`))
	r.clock.advance(119 * time.Millisecond)
	if n := len(r.helper.of("remote_focus")); n != 0 {
		t.Fatal("early")
	}
	r.clock.advance(time.Millisecond)
	settle(t, "focus", func() bool { return len(r.conn.sent("focus")) == 1 })
	// The click landed first.
	r.helper.mu.Lock()
	order := []string{}
	for _, c := range r.helper.calls {
		if c.Cmd == "remote_input" || c.Cmd == "remote_focus" {
			order = append(order, c.Cmd)
		}
	}
	r.helper.mu.Unlock()
	if strings.Join(order, ",") != "remote_input,remote_focus" {
		t.Fatal(order)
	}
	if got := jsonx.MarshalString(r.conn.sent("focus")[0]); got != `{"type":"focus","editable":true,"secure":false,"after":"click"}` {
		t.Fatal(got)
	}
	// It looks again at 400ms and 900ms; after a click the answer goes out each time.
	settle(t, "idle", idle)
	r.clock.advance(280 * time.Millisecond)
	settle(t, "second look", func() bool { return len(r.conn.sent("focus")) == 2 })
	settle(t, "idle", idle)
	r.clock.advance(500 * time.Millisecond)
	settle(t, "third look", func() bool { return len(r.conn.sent("focus")) == 3 })
	settle(t, "idle", idle)
	// The routine look says only changes, and waits while the phone drives:
	// the 1.5s poll right after the click passes, the one at 3s looks.
	r.clock.advance(2100 * time.Millisecond)
	settle(t, "idle", idle)
	looks := len(r.helper.of("remote_focus"))
	if n := len(r.conn.sent("focus")); n != 3 || looks != 4 {
		t.Fatalf("unchanged sent: %d focus, %d looks", n, looks)
	}
	mu.Lock()
	editable = false
	mu.Unlock()
	r.clock.advance(1500 * time.Millisecond)
	settle(t, "left the field", func() bool { return len(r.conn.sent("focus")) == 4 })
	if got := jsonx.MarshalString(r.conn.sent("focus")[3]); got != `{"type":"focus","editable":false,"secure":false}` {
		t.Fatal(got)
	}
	// Keys that move the focus look too; others do not.
	settle(t, "idle", idle)
	s.Message([]byte(`{"type":"key","key":"a"}`))
	r.clock.advance(120 * time.Millisecond)
	time.Sleep(10 * time.Millisecond)
	if n := len(r.conn.sent("focus")); n != 4 {
		t.Fatal("a plain key looked")
	}
	s.Message([]byte(`{"type":"key","key":"Tab"}`))
	r.clock.advance(120 * time.Millisecond)
	settle(t, "tab", func() bool { return len(r.conn.sent("focus")) == 5 })
	if r.conn.sent("focus")[4].Val("after") != "key" {
		t.Fatal(jsonx.MarshalString(r.conn.sent("focus")[4]))
	}
}

func TestG201cLockAndUnlock(t *testing.T) {
	r, s, a := ctlRig(t, Options{})
	if c := r.helper.of("session_state")[0]; c.Lane != "session" || c.Args != `{"wake":true}` {
		t.Fatal(c)
	}
	var mu sync.Mutex
	locked := true
	a.set("session_state", func(*jsonx.Object) (any, error) { mu.Lock(); defer mu.Unlock(); return obj("locked", locked), nil })
	s.mu.Lock()
	s.unlockedByPhone = true
	s.mu.Unlock()
	r.clock.advance(lockPoll)
	settle(t, "locked status", func() bool {
		st := r.conn.sent("status")
		return len(st) == 2 && st[1].Val("locked") == true
	})
	s.mu.Lock()
	if s.unlockedByPhone {
		t.Error("a lock at the desk keeps the phone's unlock")
	}
	s.mu.Unlock()
	// Locked by the poll: the display is woken for the lock screen.
	settle(t, "woken", func() bool {
		c := r.helper.of("session_state")
		return len(c) == 3 && c[2].Args == `{"wake":true}`
	})
	// Wrong passwords, three in a row: a minute's pause.
	a.set("unlock_screen", func(args *jsonx.Object) (any, error) {
		if args.Val("password") != "hunter2" {
			return obj("ok", false, "outcome", "still_locked", "locked", true), nil
		}
		mu.Lock()
		locked = false
		mu.Unlock()
		return obj("ok", true, "outcome", "unlocked", "locked", false), nil
	})
	unlockIdle := func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.unlocking }
	for i := 0; i < 3; i++ {
		s.Message([]byte(`{"type":"unlock","password":"wrong"}`))
		settle(t, "answered", func() bool { return len(r.conn.sent("unlock_result")) == i+1 })
		settle(t, "idle", unlockIdle)
	}
	if c := r.helper.of("unlock_screen")[0]; c.Lane != "unlock" || c.Args != `{"password":"wrong"}` {
		t.Fatal(c)
	}
	if got := jsonx.MarshalString(r.conn.sent("unlock_result")[0]); got != `{"type":"unlock_result","ok":false,"outcome":"still_locked"}` {
		t.Fatal(got)
	}
	r.clock.advance(20 * time.Second)
	s.Message([]byte(`{"type":"unlock","password":"hunter2"}`))
	if got := jsonx.MarshalString(r.conn.sent("unlock_result")[3]); got != `{"type":"unlock_result","ok":false,"outcome":"error","error":"Too many wrong passwords. Try again in 40s"}` {
		t.Fatal(got)
	}
	r.clock.advance(40 * time.Second)
	settle(t, "lock polls idle", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.lockChecking })
	s.Message([]byte(`{"type":"unlock","password":"hunter2"}`))
	settle(t, "unlocked", func() bool { return len(r.conn.sent("unlock_result")) == 5 })
	if got := jsonx.MarshalString(r.conn.sent("unlock_result")[4]); got != `{"type":"unlock_result","ok":true,"outcome":"unlocked"}` {
		t.Fatal(got)
	}
	settle(t, "unlocked status", func() bool {
		st := r.conn.sent("status")
		return st[len(st)-1].Val("locked") == false
	})
	s.mu.Lock()
	if !s.unlockedByPhone {
		t.Error("the phone's unlock not noted")
	}
	s.mu.Unlock()
	// The phone locks it.
	settle(t, "idle", unlockIdle)
	s.Message([]byte(`{"type":"lock"}`))
	settle(t, "lock_screen", func() bool { return len(r.helper.of("lock_screen")) == 1 })
	if c := r.helper.of("lock_screen")[0]; c.Lane != "unlock" {
		t.Fatal(c)
	}
	s.mu.Lock()
	if s.unlockedByPhone {
		t.Error("locked from the phone, still to re-lock")
	}
	s.mu.Unlock()
	found := false
	for _, l := range *r.logs {
		found = found || l == "[screen-live] session unlocked"
	}
	if !found {
		t.Fatal(*r.logs)
	}

	// Dry run and no helper say why.
	d := newRig(t, nil)
	d.hub.d.DryRun = true
	ds := d.hub.Open(d.conn, Options{})
	t.Cleanup(ds.Close)
	ds.Message([]byte(`{"type":"unlock","password":"secret"}`))
	if got := jsonx.MarshalString(d.conn.sent("unlock_result")[0]); got != `{"type":"unlock_result","ok":false,"outcome":"error","error":"Input is in dry-run mode"}` {
		t.Fatal(got)
	}
	if len(d.helper.of("unlock_screen")) != 0 {
		t.Fatal("unlocked in dry run")
	}
	for _, l := range *d.logs {
		if strings.Contains(l, "secret") {
			t.Fatal("password logged")
		}
	}
}

func TestG201cScrollMirror(t *testing.T) {
	r, s, a := ctlRig(t, Options{})
	var mu sync.Mutex
	value := 0.25
	a.set("remote_scroll_info", func(*jsonx.Object) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		return obj("scroll", obj("value", value, "visible", 0.5)), nil
	})
	idle := func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.scroll.reading }
	s.Message([]byte(`{"type":"mouse_mode","on":true}`))
	r.clock.advance(0)
	settle(t, "first read", func() bool { return len(r.conn.sent("scroll_info")) == 1 })
	if c := r.helper.of("remote_scroll_info")[0]; c.Lane != "aside" || c.Args != `{"x":0.5,"y":0.5}` {
		t.Fatal(c)
	}
	if got := jsonx.MarshalString(r.conn.sent("scroll_info")[0]); got != `{"type":"scroll_info","value":0.25,"visible":0.5}` {
		t.Fatal(got)
	}
	settle(t, "idle", idle)
	// A move: read once the pointer rests.
	s.Message([]byte(`{"type":"pointer","action":"move","x":0.2,"y":0.7}`))
	r.clock.advance(100 * time.Millisecond)
	if n := len(r.helper.of("remote_scroll_info")); n != 1 {
		t.Fatalf("read before resting: %d", n)
	}
	r.clock.advance(20 * time.Millisecond)
	settle(t, "rested read", func() bool { return len(r.helper.of("remote_scroll_info")) == 2 })
	settle(t, "idle", idle)
	if c := r.helper.of("remote_scroll_info")[1]; c.Args != `{"x":0.2,"y":0.7}` {
		t.Fatal(c)
	}
	if n := len(r.conn.sent("scroll_info")); n != 1 {
		t.Fatal("unchanged resent")
	}
	// Scrolling: read as it goes.
	mu.Lock()
	value = 0.5
	mu.Unlock()
	s.Message([]byte(`{"type":"scroll","x":0.2,"y":0.7,"dx":0,"dy":40}`))
	r.clock.advance(scrollBusy)
	settle(t, "scrolled read", func() bool { return len(r.conn.sent("scroll_info")) == 2 })
	settle(t, "idle", idle)
	// Mouse mode off: the phone forgets it.
	s.Message([]byte(`{"type":"mouse_mode","on":false}`))
	if got := jsonx.MarshalString(r.conn.sent("scroll_info")[2]); got != `{"type":"scroll_info"}` {
		t.Fatal(got)
	}
	reads := len(r.helper.of("remote_scroll_info"))
	r.clock.advance(3 * time.Second)
	if n := len(r.helper.of("remote_scroll_info")); n != reads {
		t.Fatal("read while off")
	}
	// An older helper that doesn't know the request: the watch stops for good.
	a.set("remote_scroll_info", func(*jsonx.Object) (any, error) {
		return nil, &HelperError{Code: "failed", Message: "unknown cmd remote_scroll_info"}
	})
	s.Message([]byte(`{"type":"mouse_mode","on":true}`))
	r.clock.advance(0)
	settle(t, "dead", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.scroll.dead })
	s.Message([]byte(`{"type":"mouse_mode","on":false}`))
	s.Message([]byte(`{"type":"mouse_mode","on":true}`))
	r.clock.advance(3 * time.Second)
	if n := len(r.helper.of("remote_scroll_info")); n != reads+1 {
		t.Fatalf("read after dead: %d", n-reads)
	}
}

func TestG201cCursorShape(t *testing.T) {
	r, s, a := ctlRig(t, Options{})
	var mu sync.Mutex
	shape := "ibeam"
	a.set("remote_cursor_shape", func(args *jsonx.Object) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		if args.Val("known") == shape {
			return obj("ok", true, "id", shape), nil
		}
		return obj("ok", true, "id", shape, "png", "iVBOR-"+shape, "width", 9.0, "height", 18.0, "hot_x", 4.0, "hot_y", 9.0), nil
	})
	reading := func() bool { r.hub.mu.Lock(); defer r.hub.mu.Unlock(); return !r.hub.shapeReading }
	s.Message([]byte(`{"type":"mouse_mode","on":true}`))
	settle(t, "shape", func() bool { return len(r.conn.sent("cursor")) == 1 })
	if got := jsonx.MarshalString(r.conn.sent("cursor")[0]); got != `{"type":"cursor","id":"ibeam","png":"iVBOR-ibeam","width":9,"height":18,"hot_x":4,"hot_y":9,"scale":1}` {
		t.Fatal(got)
	}
	if c := r.helper.of("remote_cursor_shape")[0]; c.Lane != "" || c.Args != `{}` {
		t.Fatal(c)
	}
	settle(t, "idle", reading)
	r.clock.advance(cursorShapeEvery)
	settle(t, "second read", func() bool { return len(r.helper.of("remote_cursor_shape")) == 2 })
	settle(t, "idle", reading)
	if c := r.helper.of("remote_cursor_shape")[1]; c.Args != `{"known":"ibeam"}` {
		t.Fatal(c)
	}
	if n := len(r.conn.sent("cursor")); n != 1 {
		t.Fatal("same shape resent")
	}
	// A second phone in mouse mode gets the shape at once; both hear a change.
	c2 := &fakeConn{}
	s2 := r.hub.Open(c2, Options{})
	t.Cleanup(s2.Close)
	s2.Message([]byte(`{"type":"mouse_mode","on":true}`))
	if n := len(c2.sent("cursor")); n != 1 {
		t.Fatal("no shape for the second phone")
	}
	mu.Lock()
	shape = "hand"
	mu.Unlock()
	r.clock.advance(cursorShapeEvery)
	settle(t, "both told", func() bool { return len(r.conn.sent("cursor")) == 2 && len(c2.sent("cursor")) == 2 })
	settle(t, "idle", reading)
	// Off on both: the poll stops.
	s.Message([]byte(`{"type":"mouse_mode","on":false}`))
	s2.Close()
	reads := len(r.helper.of("remote_cursor_shape"))
	r.clock.advance(time.Second)
	if n := len(r.helper.of("remote_cursor_shape")); n != reads {
		t.Fatalf("polled with no one watching: %d", n-reads)
	}
	// An older helper: five failures and it stops asking.
	a.set("remote_cursor_shape", func(*jsonx.Object) (any, error) { return nil, &HelperError{Code: "failed", Message: "unknown cmd"} })
	s.Message([]byte(`{"type":"mouse_mode","on":true}`))
	for i := 0; i < 8; i++ {
		settle(t, "idle", reading)
		r.clock.advance(cursorShapeEvery)
	}
	settle(t, "idle", reading)
	if n := len(r.helper.of("remote_cursor_shape")) - reads; n != cursorShapeMaxFailures {
		t.Fatalf("reads after failing: %d", n)
	}
}
