package screenlive

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/iabhost"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ---- a fake phone-display bridge (never the native app's) ----

type phoneBridge struct {
	mu         sync.Mutex
	avail      bool
	calls      []string
	gate       chan struct{}
	fail       string
	moved      []int64
	shown      *VirtualDisplayInfo
	gone, back func()
}

func (b *phoneBridge) bridge() PhoneDisplayBridge {
	return PhoneDisplayBridge{
		Available: func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.avail },
		Make: func(_ context.Context, key string, w, h float64) (*VirtualDisplayInfo, error) {
			b.mu.Lock()
			b.calls = append(b.calls, key+" "+fmtInt(w)+"x"+fmtInt(h))
			gate, fail := b.gate, b.fail
			b.mu.Unlock()
			if gate != nil {
				<-gate
			}
			b.mu.Lock()
			defer b.mu.Unlock()
			if w == 0 {
				b.shown = nil
				return nil, nil
			}
			if fail != "" {
				return nil, errors.New(fail)
			}
			b.shown = &VirtualDisplayInfo{ID: 42, X: 1512, Width: 2 * w, Height: 2 * h, Scale: 2}
			return b.shown, nil
		},
		MoveWindowOnto: func(_ context.Context, key string, wid int64) (bool, error) {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.moved = append(b.moved, wid)
			return true, nil
		},
		OnVirtualDisplays: func(gone, back func()) func() {
			b.gone, b.back = gone, back
			return func() {}
		},
	}
}

func (b *phoneBridge) list() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.calls...)
}

// displays: the Mac's, the phone's among them while it stands.
func (b *phoneBridge) displays() []Display {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := append([]Display(nil), twoDisplays...)
	if b.shown != nil {
		out = append(out, Display{ID: b.shown.ID, HasID: true, Label: PhoneDisplayName, Width: b.shown.Width, Height: b.shown.Height, Scale: 2})
	}
	return out
}

func phoneRig(t *testing.T) (*rig, *phoneBridge) {
	t.Helper()
	r := newRig(t, twoDisplays)
	r.helper.answer = shotAnswer(jpegA, 1512, 982)
	pb := &phoneBridge{avail: true}
	r.hub.d.PhoneDisplays = NewPhoneDisplays(pb.bridge(), r.clock.AfterFunc, nil)
	r.hub.d.Displays = pb.displays
	return r, pb
}

func lastStatus(c *fakeConn) *jsonx.Object {
	st := c.sent("status")
	if len(st) == 0 {
		return nil
	}
	return st[len(st)-1]
}

func statusWith(c *fakeConn, key string, want any) func() bool {
	return func() bool {
		o := lastStatus(c)
		return o != nil && o.Val(key) == want
	}
}

func phoneMsg(w, h int) []byte {
	return []byte(`{"type":"phone_display","size":{"w":` + fmtInt(float64(w)) + `,"h":` + fmtInt(float64(h)) + `}}`)
}

func (r *rig) logged(sub string) bool {
	r.logMu.Lock()
	defer r.logMu.Unlock()
	for _, l := range *r.logs {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

// ---- tests ----

func TestG201d2cPhoneDisplayShowAndLeave(t *testing.T) {
	r, pb := phoneRig(t)
	s := r.hub.Open(r.conn, Options{})
	t.Cleanup(s.Close)
	r.clock.advance(0)
	settle(t, "first status", func() bool { return lastStatus(r.conn) != nil })
	if o := lastStatus(r.conn); o.Val("phoneDisplay") != false || o.Val("displayId") != float64(1) {
		t.Fatalf("first %v", o)
	}
	s.Message(phoneMsg(390, 844))
	settle(t, "phone shown", statusWith(r.conn, "phoneDisplay", true))
	o := lastStatus(r.conn)
	if o.Val("displayId") != float64(42) || o.Val("width") != float64(780) || o.Val("height") != float64(1688) || o.Val("scale") != float64(2) {
		t.Fatalf("shown %v", o)
	}
	// The phone's display is not one to pick.
	for _, d := range o.Val("displays").([]any) {
		if dd, _ := jsonx.AsObject(d); dd.Val("id") == float64(42) {
			t.Fatalf("picker lists the phone's display: %v", o)
		}
	}
	if !r.logged("phone display 42: 780×1688 for a 390×844 phone") {
		t.Fatal(*r.logs)
	}
	// An app from the dock comes onto the phone's display, raised again there.
	s.Message([]byte(`{"type":"focus_window","id":5}`))
	settle(t, "raised twice", func() bool { return len(r.helper.of("focus_window")) == 2 })
	pb.mu.Lock()
	moved := append([]int64(nil), pb.moved...)
	pb.mu.Unlock()
	if len(moved) != 1 || moved[0] != 5 {
		t.Fatalf("moved %v", moved)
	}
	s.Message([]byte(`{"type":"phone_display","size":null}`))
	settle(t, "back on the Mac's", statusWith(r.conn, "phoneDisplay", false))
	if o := lastStatus(r.conn); o.Val("displayId") != float64(1) || o.Has("phoneDisplayError") {
		t.Fatalf("back %v", o)
	}
	settle(t, "taken away", func() bool { return len(pb.list()) == 2 })
	if c := pb.list(); c[0] != "screen-1 390x844" || c[1] != "screen-1 0x0" {
		t.Fatal(c)
	}
}

func TestG201d2cShowFails(t *testing.T) {
	r, pb := phoneRig(t)
	pb.fail = "no room for another display"
	s := r.hub.Open(r.conn, Options{})
	t.Cleanup(s.Close)
	s.Message(phoneMsg(390, 844))
	settle(t, "why", statusWith(r.conn, "phoneDisplayError", "no room for another display"))
	if o := lastStatus(r.conn); o.Val("phoneDisplay") != false || o.Val("displayId") != float64(1) {
		t.Fatalf("status %v", o)
	}
}

func TestG201d2cFitFirst(t *testing.T) {
	r, pb := phoneRig(t)
	gate := make(chan struct{})
	pb.gate = gate
	fit := Size{W: 390, H: 844}
	s := r.hub.Open(r.conn, Options{Fit: &fit})
	t.Cleanup(s.Close)
	r.clock.advance(0)
	settle(t, "asked", func() bool { return len(pb.list()) == 1 })
	// The first status (and picture) is of the phone's display.
	if n := len(r.conn.sent("status")); n != 0 {
		t.Fatalf("%d statuses before the display was made", n)
	}
	close(gate)
	settle(t, "first status", func() bool { return lastStatus(r.conn) != nil })
	if st := r.conn.sent("status"); st[0].Val("displayId") != float64(42) || st[0].Val("phoneDisplay") != true {
		t.Fatalf("first %v", st[0])
	}
	s.mu.Lock()
	ready := s.fitReady
	s.mu.Unlock()
	select {
	case <-ready:
	default:
		t.Fatal("fitReady still open")
	}
}

func TestG201d2cFitFirstWaitsNoLonger(t *testing.T) {
	r, pb := phoneRig(t)
	gate := make(chan struct{})
	pb.gate = gate
	fit := Size{W: 390, H: 844}
	s := r.hub.Open(r.conn, Options{Fit: &fit})
	t.Cleanup(s.Close)
	settle(t, "asked", func() bool { return len(pb.list()) == 1 })
	r.clock.advance(FitFirstWait)
	settle(t, "the Mac's own first", func() bool { return lastStatus(r.conn) != nil })
	if o := lastStatus(r.conn); o.Val("displayId") != float64(1) || o.Val("phoneDisplay") != false {
		t.Fatalf("first %v", o)
	}
	close(gate)
	settle(t, "then the phone's", statusWith(r.conn, "displayId", float64(42)))
}

func TestG201d2cHandover(t *testing.T) {
	r, pb := phoneRig(t)
	s1 := r.hub.Open(r.conn, Options{})
	t.Cleanup(s1.Close)
	c2 := &fakeConn{}
	s2 := r.hub.Open(c2, Options{})
	t.Cleanup(s2.Close)
	s1.Message(phoneMsg(390, 844))
	settle(t, "first phone's", statusWith(r.conn, "phoneDisplay", true))
	s2.Message(phoneMsg(430, 932))
	settle(t, "second phone's", statusWith(c2, "phoneDisplay", true))
	settle(t, "first back", statusWith(r.conn, "phoneDisplayError", "Another phone is showing its own display"))
	if o := lastStatus(r.conn); o.Val("phoneDisplay") != false || o.Val("displayId") != float64(1) {
		t.Fatalf("first %v", o)
	}
	if c := pb.list(); len(c) != 2 || c[1] != "screen-2 430x932" {
		t.Fatal(c)
	}
}

func TestG201d2cGoneAndRegain(t *testing.T) {
	r, pb := phoneRig(t)
	s := r.hub.Open(r.conn, Options{})
	t.Cleanup(s.Close)
	s.Message(phoneMsg(390, 844))
	settle(t, "shown", statusWith(r.conn, "phoneDisplay", true))
	pb.mu.Lock()
	pb.avail = false
	pb.shown = nil
	gone, back := pb.gone, pb.back
	pb.mu.Unlock()
	gone()
	settle(t, "gone", statusWith(r.conn, "phoneDisplayError", PhoneDisplayGone))
	if o := lastStatus(r.conn); o.Val("phoneDisplay") != false || o.Val("displayId") != float64(1) {
		t.Fatalf("gone %v", o)
	}
	pb.mu.Lock()
	pb.avail = true
	pb.mu.Unlock()
	back()
	settle(t, "asked again", statusWith(r.conn, "phoneDisplay", true))
	if !r.logged("the Mac's app is back, asking again for a 390×844 phone") {
		t.Fatal(*r.logs)
	}
	if o := lastStatus(r.conn); o.Has("phoneDisplayError") {
		t.Fatalf("still says why %v", o)
	}
}

func TestG201d2cWindowFits(t *testing.T) {
	r, pb := phoneRig(t)
	m := newD1Mac()
	r.hub.d.WindowFits = NewWindowFits(m.ops(), WindowFitRelease, r.clock.AfterFunc, nil)
	r.helper.answer = func(lane, cmd string, args *jsonx.Object) (any, error) {
		switch cmd {
		case "shot_window":
			return obj("data", jpegA, "path", "x", "width", 640.0, "height", 400.0,
				"window", obj("app", "Notes", "title", "Groceries", "width", 640.0, "height", 400.0, "displayId", 1.0)), nil
		case "shot_display":
			return obj("data", jpegB, "width", 1512.0, "height", 982.0, "shows_cursor", false), nil
		}
		return obj("ok", true), nil
	}
	wid := int64(7)
	s := r.hub.Open(r.conn, Options{WindowID: &wid})
	t.Cleanup(s.Close)
	s.Message(phoneMsg(390, 844))
	settle(t, "fitted", func() bool {
		c := m.callList()
		return len(c) == 1 && c[0] == "fit 7 390x844"
	})
	if c := pb.list(); len(c) != 0 {
		t.Fatalf("a display was made for a window: %v", c)
	}
	// The window goes: it's put back, and the phone gets its display.
	s.mu.Lock()
	s.windowGoneLocked()
	s.mu.Unlock()
	settle(t, "display made", statusWith(r.conn, "phoneDisplay", true))
	r.clock.advance(WindowFitRelease)
	settle(t, "put back", func() bool {
		c := m.callList()
		return len(c) == 2 && c[1] == "place 7"
	})
	if f := m.frame(7); f != d1At(100, 100, 1200, 800) {
		t.Fatalf("frame %+v", f)
	}
}

func TestG201d2cMacChrome(t *testing.T) {
	r := newRig(t, twoDisplays)
	r.helper.answer = shotAnswer(jpegA, 1512, 982)
	var mu sync.Mutex
	var scripts []string
	fail := false
	run := func(_ context.Context, script string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			return "", errors.New("osascript said no")
		}
		scripts = append(scripts, script)
		return "", nil
	}
	ran := func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), scripts...) }
	r.hub.d.MacChrome = NewMacChromeControl(run, func(context.Context) *MacChrome { return &MacChrome{MenuBar: true, Dock: true} })
	s := r.hub.Open(r.conn, Options{})
	settle(t, "read", func() bool { o := lastStatus(r.conn); return o != nil && o.Has("macChrome") })
	no := false
	s.Message([]byte(`{"type":"mac_chrome","dock":false}`))
	settle(t, "dock hidden", func() bool {
		o := lastStatus(r.conn)
		c, _ := jsonx.AsObject(o.Val("macChrome"))
		return c != nil && c.Val("dock") == false && c.Val("menuBar") == true
	})
	if sc := ran(); len(sc) != 1 || sc[0] != ChromeScript(MacChromeWant{Dock: &no}) {
		t.Fatal(sc)
	}
	mu.Lock()
	fail = true
	mu.Unlock()
	s.Message([]byte(`{"type":"mac_chrome","menuBar":false}`))
	settle(t, "error", func() bool {
		e := r.conn.sent("error")
		return len(e) == 1 && e[0].Val("message") == "osascript said no"
	})
	mu.Lock()
	fail = false
	mu.Unlock()
	// The last phone leaves: the Mac's own settings come back a while later,
	// unless a phone is back first.
	s.Close()
	r.clock.advance(10 * time.Second)
	s2 := r.hub.Open(&fakeConn{}, Options{})
	r.clock.advance(30 * time.Second)
	if sc := ran(); len(sc) != 1 {
		t.Fatalf("restored with a phone on: %v", sc)
	}
	s2.Close()
	r.clock.advance(macChromeRestoreAfter - time.Second)
	if sc := ran(); len(sc) != 1 {
		t.Fatalf("restored early: %v", sc)
	}
	r.clock.advance(time.Second)
	settle(t, "restored", func() bool { return len(ran()) == 2 })
	yes := true
	if sc := ran(); sc[1] != ChromeScript(MacChromeWant{MenuBar: &yes, Dock: &yes}) {
		t.Fatal(sc[1])
	}
	if r.hub.d.MacChrome.Changed() {
		t.Fatal("still changed")
	}
}

func TestG201d2cPrivacy(t *testing.T) {
	r := newRig(t, twoDisplays)
	r.helper.answer = shotAnswer(jpegA, 1512, 982)
	var mu sync.Mutex
	var posts []bool
	post := func(_ context.Context, on bool, _ time.Duration) (PrivacyReply, error) {
		mu.Lock()
		defer mu.Unlock()
		posts = append(posts, on)
		if on {
			return PrivacyReply{State: "on", Windows: []float64{3}}, nil
		}
		return PrivacyReply{State: "off"}, nil
	}
	posted := func() []bool { mu.Lock(); defer mu.Unlock(); return append([]bool(nil), posts...) }
	p := NewPrivacyScreen(post, time.Hour, time.Hour, r.clock.AfterFunc, nil)
	r.hub.d.Privacy = p
	s := r.hub.Open(r.conn, Options{})
	settle(t, "first", statusWith(r.conn, "privacyScreen", "off"))
	c2 := &fakeConn{}
	s2 := r.hub.Open(c2, Options{})
	t.Cleanup(s2.Close)
	settle(t, "second", statusWith(c2, "privacyScreen", "off"))
	s.Message([]byte(`{"type":"privacy_screen","on":true}`))
	settle(t, "on", statusWith(r.conn, "privacyScreen", "on"))
	settle(t, "posted", func() bool { b := posted(); return len(b) > 0 && b[0] })
	// The other phone asked nothing: its state is still off.
	if o := lastStatus(c2); o.Val("privacyScreen") != "off" {
		t.Fatalf("second %v", o)
	}
	s.Close()
	// Dropped without a leave (another monitor picked): held a while for
	// the phone's new socket (Discord: Axel Burks), then lifted.
	time.Sleep(20 * time.Millisecond)
	if b := posted(); !b[len(b)-1] {
		t.Fatal("lifted at the drop")
	}
	settle(t, "lifted", func() bool {
		r.clock.advance(PrivacyDropHold)
		b := posted()
		return len(b) > 1 && !b[len(b)-1]
	})
	p.mu.Lock()
	n := len(p.listeners)
	p.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d listeners after one socket left", n)
	}
}

func TestG201d2cVideoFollows(t *testing.T) {
	r, b, s := videoRig(t, Options{})
	pb := &phoneBridge{avail: true}
	r.hub.d.PhoneDisplays = NewPhoneDisplays(pb.bridge(), r.clock.AfterFunc, nil)
	s.Message([]byte(`{"type":"rtc_start"}`))
	settle(t, "session", func() bool { return b.n() == 1 })
	v := b.last()
	v.h.Source(iabhost.RTCSource{Kind: "display"})
	v.h.State("connected")
	s.Message(phoneMsg(390, 844))
	settle(t, "moved onto the phone's", func() bool { _, n := v.lastUpdate(); return n == 1 })
	if l, _ := v.lastUpdate(); l.Display == nil || *l.Display != 42 || l.MaxWidth == nil {
		t.Fatalf("update %+v", l)
	}
	s.Message([]byte(`{"type":"phone_display","size":null}`))
	settle(t, "back", func() bool { _, n := v.lastUpdate(); return n == 2 })
	if l, _ := v.lastUpdate(); l.Display == nil || *l.Display != 7 {
		t.Fatalf("update %+v", l)
	}
	if v.isClosed() || b.n() != 1 {
		t.Fatal("the video started over instead of moving")
	}
}

// The phone's own lines about its picture reach this log, plain and capped.
func TestViewerLogReachesTheComputersLog(t *testing.T) {
	r := newRig(t, nil)
	s := r.hub.Open(r.conn, Options{})
	t.Cleanup(s.Close)
	s.Message([]byte(`{"type":"viewer_log","line":"picture frozen 6.0s (quiet, video); reconnecting\nx"}`))
	if !r.logged("[screen-live] phone: picture frozen 6.0s (quiet, video); reconnecting x") {
		t.Fatal("line not logged")
	}
	s.Message([]byte(`{"type":"viewer_log","line":"` + strings.Repeat("y", 300) + `"}`))
	if !r.logged("phone: "+strings.Repeat("y", 240)) || r.logged(strings.Repeat("y", 241)) {
		t.Fatal("long line not cut at 240")
	}
	for i := 0; i < 30; i++ {
		s.Message([]byte(`{"type":"viewer_log","line":"spam ` + fmtInt(float64(i)) + `"}`))
	}
	if !r.logged("spam 17") || r.logged("spam 18") {
		t.Fatal("not 20 a minute")
	}
	r.clock.advance(time.Minute)
	s.Message([]byte(`{"type":"viewer_log","line":"next minute"}`))
	if !r.logged("phone: next minute") {
		t.Fatal("next minute dropped")
	}
	// Not input: never acked, never moves the pointer.
	if len(r.conn.sent("input_ack")) != 0 {
		t.Fatal("acked")
	}
}
