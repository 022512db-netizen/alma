package screenlive

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ---- WindowFits (screen-window-fit.test.ts) ----

func d1At(x, y, w, h float64) WindowFrame { return WindowFrame{X: x, Y: y, Width: w, Height: h} }

type d1Mac struct {
	mu     sync.Mutex
	frames map[int64]WindowFrame
	calls  []string
}

func newD1Mac() *d1Mac {
	return &d1Mac{frames: map[int64]WindowFrame{7: d1At(100, 100, 1200, 800)}}
}

func (m *d1Mac) frame(id int64) WindowFrame  { m.mu.Lock(); defer m.mu.Unlock(); return m.frames[id] }
func (m *d1Mac) set(id int64, f WindowFrame) { m.mu.Lock(); defer m.mu.Unlock(); m.frames[id] = f }
func (m *d1Mac) callList() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.calls...)
}

func (m *d1Mac) ops() WindowFitOps {
	return WindowFitOps{
		Fit: func(_ context.Context, id int64, w, h float64) (WindowFrame, WindowFrame, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.calls = append(m.calls, "fit "+fmtInt(float64(id))+" "+fmtInt(w)+"x"+fmtInt(h))
			before, ok := m.frames[id]
			if !ok {
				return WindowFrame{}, WindowFrame{}, errors.New("window_closed")
			}
			frame := d1At(before.X, before.Y, w, h)
			m.frames[id] = frame
			return before, frame, nil
		},
		Place: func(_ context.Context, id int64, frame, expect WindowFrame) (bool, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.calls = append(m.calls, "place "+fmtInt(float64(id)))
			now, ok := m.frames[id]
			if !ok || now != expect {
				return false, nil
			}
			m.frames[id] = frame
			return true, nil
		},
	}
}

func (m *d1Mac) placed(n int) func() bool {
	return func() bool {
		c := 0
		for _, s := range m.callList() {
			if strings.HasPrefix(s, "place ") {
				c++
			}
		}
		return c >= n
	}
}

func TestG201d1WindowFitPutsBack(t *testing.T) {
	mac, clock := newD1Mac(), newFakeClock()
	var logs []string
	var lmu sync.Mutex
	fits := NewWindowFits(mac.ops(), WindowFitRelease, clock.AfterFunc, func(f string, a ...any) {
		lmu.Lock()
		defer lmu.Unlock()
		logs = append(logs, fmt.Sprintf(f, a...))
	})
	if got := fits.Fit("a", 7, 402.4, 760); got == nil || *got != d1At(100, 100, 402, 760) {
		t.Fatalf("fit: %+v", got)
	}
	fits.Release("a", nil)
	clock.advance(3999 * time.Millisecond)
	if mac.frame(7) != d1At(100, 100, 402, 760) {
		t.Fatalf("back too soon: %+v", mac.frame(7))
	}
	clock.advance(time.Millisecond)
	settle(t, "put back", mac.placed(1))
	settle(t, "logged", func() bool { lmu.Lock(); defer lmu.Unlock(); return len(logs) == 2 })
	if mac.frame(7) != d1At(100, 100, 1200, 800) {
		t.Fatalf("not back: %+v", mac.frame(7))
	}
	want := []string{
		"[screen-live] window 7 fitted to the phone: 1200×800 at 100,100 → 402×760 at 100,100 (asked 402×760)",
		"[screen-live] window 7 back at 1200×800 at 100,100",
	}
	if !reflect.DeepEqual(logs, want) {
		t.Fatalf("logs %q", logs)
	}
}

func TestG201d1WindowFitReconnect(t *testing.T) {
	mac, clock := newD1Mac(), newFakeClock()
	fits := NewWindowFits(mac.ops(), WindowFitRelease, clock.AfterFunc, nil)
	fits.Fit("a", 7, 402, 760)
	fits.Release("a", nil)
	clock.advance(time.Second)
	fits.Fit("b", 7, 760, 402) // the phone turned on its side meanwhile
	clock.advance(10 * time.Second)
	if c := mac.callList(); !reflect.DeepEqual(c, []string{"fit 7 402x760", "fit 7 760x402"}) {
		t.Fatalf("calls %q", c)
	}
	fits.Release("b", nil)
	clock.advance(WindowFitRelease)
	settle(t, "put back", mac.placed(1))
	if mac.frame(7) != d1At(100, 100, 1200, 800) {
		t.Fatalf("first frame lost: %+v", mac.frame(7))
	}
}

func TestG201d1WindowFitMovedAtComputer(t *testing.T) {
	mac, clock := newD1Mac(), newFakeClock()
	fits := NewWindowFits(mac.ops(), WindowFitRelease, clock.AfterFunc, nil)
	fits.Fit("a", 7, 402, 760)
	mac.set(7, d1At(300, 50, 500, 700))
	fits.Release("a", nil)
	clock.advance(WindowFitRelease)
	settle(t, "asked", mac.placed(1))
	if mac.frame(7) != d1At(300, 50, 500, 700) {
		t.Fatalf("moved: %+v", mac.frame(7))
	}
}

func TestG201d1WindowFitFailsAndOneWindow(t *testing.T) {
	mac, clock := newD1Mac(), newFakeClock()
	fits := NewWindowFits(mac.ops(), WindowFitRelease, clock.AfterFunc, nil)
	if got := fits.Fit("a", 9, 402, 760); got != nil || fits.Holds("a", 9) {
		t.Fatalf("failed fit held: %+v", got)
	}
	mac.set(8, d1At(0, 0, 900, 600))
	fits.Fit("a", 7, 402, 760)
	fits.Fit("a", 8, 402, 760)
	eight := int64(8)
	fits.Release("a", &eight)
	clock.advance(WindowFitRelease)
	settle(t, "8 back", mac.placed(1))
	if mac.frame(8) != d1At(0, 0, 900, 600) || mac.frame(7) != d1At(100, 100, 402, 760) || !fits.Holds("a", 7) {
		t.Fatalf("frames %+v %+v", mac.frame(8), mac.frame(7))
	}
}

func TestG201d1Interval(t *testing.T) {
	clock := newFakeClock()
	var n int
	var mu sync.Mutex
	tm := startEvery(clock.AfterFunc, time.Second, func() { mu.Lock(); n++; mu.Unlock() })
	clock.advance(3500 * time.Millisecond)
	tm.cancel()
	clock.advance(5 * time.Second)
	if n != 3 {
		t.Fatalf("ticks %d", n)
	}
}

// ---- MacChromeControl (screen-mac-chrome.test.ts) ----

type d1Chrome struct {
	mu                     sync.Mutex
	menuHidden, dockHidden bool
	scripts                []string
}

func (m *d1Chrome) run(_ context.Context, s string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scripts = append(m.scripts, s)
	if strings.Contains(s, "set autohide menu bar to true") {
		m.menuHidden = true
	}
	if strings.Contains(s, "set autohide menu bar to false") {
		m.menuHidden = false
	}
	if strings.Contains(s, "set autohide to true") {
		m.dockHidden = true
	}
	if strings.Contains(s, "set autohide to false") {
		m.dockHidden = false
	}
	return "", nil
}

func (m *d1Chrome) read(context.Context) *MacChrome {
	m.mu.Lock()
	defer m.mu.Unlock()
	return &MacChrome{MenuBar: !m.menuHidden, Dock: !m.dockHidden}
}

func bp(b bool) *bool { return &b }

func TestG201d1MacChrome(t *testing.T) {
	if got := ParseChrome("true, false"); got == nil || *got != (MacChrome{MenuBar: false, Dock: true}) {
		t.Fatalf("parse %+v", got)
	}
	if got := ParseChrome("false, true"); got == nil || *got != (MacChrome{MenuBar: true, Dock: false}) {
		t.Fatalf("parse %+v", got)
	}
	if ParseChrome("nope") != nil {
		t.Fatal("nope parsed")
	}
	if s := ChromeScript(MacChromeWant{Dock: bp(false)}); !strings.Contains(s, "set autohide to true") || strings.Contains(s, "menu bar") {
		t.Fatalf("dock script %q", s)
	}
	if s := ChromeScript(MacChromeWant{MenuBar: bp(true)}); !strings.Contains(s, "set autohide menu bar to false") {
		t.Fatalf("menu script %q", s)
	}
	if ChromeScript(MacChromeWant{}) != "" {
		t.Fatal("empty want made a script")
	}

	mac := &d1Chrome{menuHidden: false, dockHidden: true}
	c := NewMacChromeControl(mac.run, mac.read)
	if got, err := c.Set(MacChromeWant{MenuBar: bp(false)}); err != nil || *got != (MacChrome{MenuBar: false, Dock: false}) {
		t.Fatalf("set menu %+v %v", got, err)
	}
	if got, _ := c.Set(MacChromeWant{Dock: bp(true)}); *got != (MacChrome{MenuBar: false, Dock: true}) {
		t.Fatalf("set dock %+v", got)
	}
	if !c.Changed() {
		t.Fatal("not changed")
	}
	if err := c.Restore(); err != nil {
		t.Fatal(err)
	}
	if mac.menuHidden || !mac.dockHidden || c.Changed() {
		t.Fatalf("not restored: %+v", mac)
	}
	n := len(mac.scripts)
	c.Restore()
	if len(mac.scripts) != n {
		t.Fatal("restored twice")
	}

	// Keeps going after a failed call.
	fail := true
	mac2 := &d1Chrome{}
	c2 := NewMacChromeControl(func(ctx context.Context, s string) (string, error) {
		if fail {
			fail = false
			return "", errors.New("not allowed")
		}
		return mac2.run(ctx, s)
	}, mac2.read)
	if _, err := c2.Set(MacChromeWant{Dock: bp(false)}); err == nil || err.Error() != "not allowed" {
		t.Fatalf("err %v", err)
	}
	if got, err := c2.Set(MacChromeWant{Dock: bp(false)}); err != nil || *got != (MacChrome{MenuBar: true, Dock: false}) {
		t.Fatalf("after failure %+v %v", got, err)
	}
}

// ---- PrivacyScreen (screen-privacy.test.ts) ----

type d1Call struct {
	on  bool
	ttl time.Duration
}

type d1App struct {
	mu          sync.Mutex
	calls       []d1Call
	state       string
	lifted      bool
	unsupported bool
	gate        chan struct{}
}

func newD1App() *d1App { return &d1App{state: "off"} }

func (a *d1App) post(_ context.Context, on bool, ttl time.Duration) (PrivacyReply, error) {
	a.mu.Lock()
	gate := a.gate
	a.mu.Unlock()
	if on && gate != nil {
		<-gate
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls = append(a.calls, d1Call{on, ttl})
	if !on {
		a.state, a.lifted = "off", false
		return PrivacyReply{State: "off"}, nil
	}
	if a.unsupported {
		return PrivacyReply{State: "unsupported", Error: "seen by the capture"}, nil
	}
	if a.lifted {
		a.state = "dismissed"
		return PrivacyReply{State: "dismissed"}, nil
	}
	a.state = "on"
	return PrivacyReply{State: "on", Windows: []float64{7}}, nil
}

func (a *d1App) list() []d1Call {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]d1Call(nil), a.calls...)
}

func (a *d1App) ons() int {
	n := 0
	for _, c := range a.list() {
		if c.on {
			n++
		}
	}
	return n
}

func TestG201d1PrivacyHeartbeat(t *testing.T) {
	app, clock := newD1App(), newFakeClock()
	p := NewPrivacyScreen(app.post, 2*time.Second, 8*time.Second, clock.AfterFunc, nil)
	phone := &struct{ n int }{}
	var heard int
	var hmu sync.Mutex
	p.Subscribe(func() { hmu.Lock(); heard++; hmu.Unlock() })
	if p.StateFor(phone) != "off" {
		t.Fatal("not off")
	}
	p.Set(phone, true)
	if p.StateFor(phone) != "on" {
		t.Fatal("not on its way")
	}
	p.Settled()
	if c := app.list(); !reflect.DeepEqual(c, []d1Call{{true, 8 * time.Second}}) {
		t.Fatalf("calls %+v", c)
	}
	if w := p.Windows(); !reflect.DeepEqual(w, []float64{7}) {
		t.Fatalf("windows %v", w)
	}
	clock.advance(2 * time.Second)
	p.Settled()
	clock.advance(2 * time.Second)
	p.Settled()
	clock.advance(100 * time.Millisecond)
	if app.ons() != 3 {
		t.Fatalf("heartbeats %d", app.ons())
	}
	p.Set(phone, true)
	p.Settled()
	if app.ons() != 3 {
		t.Fatal("asked again on a repeat")
	}
	p.Release(phone)
	p.Settled()
	c := app.list()
	if c[len(c)-1] != (d1Call{false, 8 * time.Second}) || p.Active() {
		t.Fatalf("not down: %+v", c)
	}
	n := len(c)
	clock.advance(10 * time.Second)
	if len(app.list()) != n {
		t.Fatal("heartbeat kept going")
	}
	hmu.Lock()
	defer hmu.Unlock()
	if heard == 0 {
		t.Fatal("nobody heard")
	}
}

func TestG201d1PrivacyTwoPhones(t *testing.T) {
	app := newD1App()
	p := NewPrivacyScreen(app.post, 0, 0, newFakeClock().AfterFunc, nil)
	a, b := &struct{ n int }{}, &struct{ n int }{}
	p.Set(a, true)
	p.Set(b, true)
	p.Settled()
	p.Set(a, false)
	p.Settled()
	for _, c := range app.list() {
		if !c.on {
			t.Fatal("taken down while b wants it")
		}
	}
	if p.StateFor(a) != "off" || p.StateFor(b) != "on" {
		t.Fatalf("states %s %s", p.StateFor(a), p.StateFor(b))
	}
	p.Release(b)
	p.Settled()
	if c := app.list(); c[len(c)-1].on {
		t.Fatal("not down")
	}
}

func TestG201d1PrivacyLifted(t *testing.T) {
	app, clock := newD1App(), newFakeClock()
	p := NewPrivacyScreen(app.post, 2*time.Second, 0, clock.AfterFunc, nil)
	phone := &struct{ n int }{}
	p.Set(phone, true)
	p.Settled()
	app.mu.Lock()
	app.lifted, app.state = true, "dismissed"
	app.mu.Unlock()
	clock.advance(2100 * time.Millisecond)
	p.Settled()
	if p.StateFor(phone) != "dismissed" || len(p.Windows()) != 0 {
		t.Fatalf("state %s", p.StateFor(phone))
	}
	clock.advance(2 * time.Second)
	p.Settled()
	clock.advance(2100 * time.Millisecond)
	p.Settled()
	if p.StateFor(phone) != "dismissed" {
		t.Fatal("the heartbeat put it back")
	}
	n := len(app.list())
	p.Set(phone, true)
	p.Settled()
	if c := app.list()[n:]; !reflect.DeepEqual(c, []d1Call{{false, PrivacyTTL}, {true, PrivacyTTL}}) {
		t.Fatalf("re-raise %+v", c)
	}
	if p.StateFor(phone) != "on" {
		t.Fatal("not back on")
	}
}

func TestG201d1PrivacyUnsupported(t *testing.T) {
	app := newD1App()
	app.unsupported = true
	var logs []string
	var lmu sync.Mutex
	logf := func(f string, a ...any) { lmu.Lock(); logs = append(logs, fmt.Sprintf(f, a...)); lmu.Unlock() }
	p := NewPrivacyScreen(app.post, 0, 0, newFakeClock().AfterFunc, logf)
	phone := &struct{ n int }{}
	p.Set(phone, true)
	p.Settled()
	if p.StateFor(phone) != "unsupported" {
		t.Fatal(p.StateFor(phone))
	}
	old := NewPrivacyScreen(func(context.Context, bool, time.Duration) (PrivacyReply, error) {
		return PrivacyReply{}, errors.New("Update the Alma app on this computer to stream and control its screen")
	}, 0, 0, newFakeClock().AfterFunc, logf)
	old.Set(phone, true)
	old.Settled()
	if old.StateFor(phone) != "unsupported" {
		t.Fatal(old.StateFor(phone))
	}
	old.Release(phone)
	old.Settled()
	if old.StateFor(phone) != "off" {
		t.Fatal(old.StateFor(phone))
	}
	lmu.Lock()
	defer lmu.Unlock()
	if len(logs) != 3 || logs[0] != "[screen-live] privacy screen unsupported: seen by the capture" || logs[2] != "[screen-live] privacy screen off" {
		t.Fatalf("logs %q", logs)
	}
}

func TestG201d1PrivacyOffWhileOnInFlight(t *testing.T) {
	app := newD1App()
	app.gate = make(chan struct{})
	p := NewPrivacyScreen(app.post, 0, 0, newFakeClock().AfterFunc, nil)
	phone := &struct{ n int }{}
	p.Set(phone, true)
	p.Set(phone, false)
	close(app.gate)
	p.Settled()
	c := app.list()
	app.mu.Lock()
	defer app.mu.Unlock()
	if c[len(c)-1].on || app.state != "off" {
		t.Fatalf("still up: %+v %s", c, app.state)
	}
}

func TestG201d1PrivacyParse(t *testing.T) {
	o := func(kv ...any) *jsonx.Object {
		x := jsonx.NewObject()
		for i := 0; i < len(kv); i += 2 {
			x.Set(kv[i].(string), kv[i+1])
		}
		return x
	}
	if r := ParsePrivacyReply(o("state", "on", "windows", []any{1.0, "x", 2.0})); !reflect.DeepEqual(r, PrivacyReply{State: "on", Windows: []float64{1, 2}}) {
		t.Fatalf("%+v", r)
	}
	if r := ParsePrivacyReply(o("state", "dismissed")); !reflect.DeepEqual(r, PrivacyReply{State: "dismissed"}) {
		t.Fatalf("%+v", r)
	}
	if ParsePrivacyReply(o("state", "weird")).State != "unsupported" || ParsePrivacyReply(nil).State != "unsupported" {
		t.Fatal("not unsupported")
	}
}

// ---- PhoneDisplays (screen-phone-display.test.ts) ----

type d1Bridge struct {
	mu        sync.Mutex
	calls     []string
	fail      string
	available bool
	gate      chan struct{}
	goneFn    func()
	backFn    func()
}

func (b *d1Bridge) list() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.calls...)
}

func (b *d1Bridge) bridge(life bool) PhoneDisplayBridge {
	br := PhoneDisplayBridge{
		Available: func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.available },
		Make: func(_ context.Context, key string, w, h float64) (*VirtualDisplayInfo, error) {
			b.mu.Lock()
			b.calls = append(b.calls, key+" "+fmtInt(w)+"x"+fmtInt(h))
			gate, fail := b.gate, b.fail
			b.mu.Unlock()
			if gate != nil {
				<-gate
			}
			if w == 0 {
				return nil, nil
			}
			if fail != "" {
				return nil, errors.New(fail)
			}
			return &VirtualDisplayInfo{ID: 7, X: 1512, Y: -2 * h, Width: 2 * w, Height: 2 * h, Scale: 2}, nil
		},
	}
	if life {
		br.OnVirtualDisplays = func(gone, back func()) func() {
			b.goneFn, b.backFn = gone, back
			return func() {}
		}
	}
	return br
}

type d1Holder struct {
	mu      sync.Mutex
	lost    []string
	regains int
	order   *[]string
}

func (h *d1Holder) Lost(why string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lost = append(h.lost, why)
	if h.order != nil {
		*h.order = append(*h.order, "first left")
	}
	return nil
}

func (h *d1Holder) Regain() { h.mu.Lock(); h.regains++; h.mu.Unlock() }

func (h *d1Holder) counts() (int, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.lost), h.regains
}

func TestG201d1PhoneDisplayShowReshapeHide(t *testing.T) {
	b := &d1Bridge{available: true}
	d := NewPhoneDisplays(b.bridge(false), newFakeClock().AfterFunc, nil)
	h := &d1Holder{}
	info, err := d.Show("a", h, 393, 852)
	if err != nil || info.ID != 7 || info.Width != 786 || !d.IsPhoneDisplay(&info.ID) {
		t.Fatalf("show %+v %v", info, err)
	}
	d.Show("a", h, 393, 520)
	if d.Current().Height != 1040 {
		t.Fatal("not reshaped")
	}
	d.Hide("b") // someone else's removal is not this one's to do
	if d.Current() == nil {
		t.Fatal("removed by b")
	}
	d.Hide("a")
	seven := int64(7)
	if d.Current() != nil || d.IsPhoneDisplay(&seven) || !d.WasPhoneDisplay(7, "") || !d.WasPhoneDisplay(3, PhoneDisplayName) {
		t.Fatal("still there")
	}
	if c := b.list(); !reflect.DeepEqual(c, []string{"a 393x852", "a 393x520", "a 0x0"}) {
		t.Fatalf("calls %q", c)
	}
	if n, _ := h.counts(); n != 0 {
		t.Fatal("lost")
	}
}

func TestG201d1PhoneDisplayFails(t *testing.T) {
	b := &d1Bridge{available: true, fail: "headless: no monitor"}
	d := NewPhoneDisplays(b.bridge(false), nil, nil)
	if _, err := d.Show("a", &d1Holder{}, 393, 852); err == nil || err.Error() != "headless: no monitor" || d.Current() != nil {
		t.Fatalf("err %v", err)
	}
	off := NewPhoneDisplays((&d1Bridge{}).bridge(false), nil, nil)
	if _, err := off.Show("a", &d1Holder{}, 393, 852); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("err %v", err)
	}
}

func TestG201d1PhoneDisplayHandover(t *testing.T) {
	b := &d1Bridge{available: true}
	d := NewPhoneDisplays(b.bridge(false), nil, nil)
	var order []string
	first := &d1Holder{order: &order}
	d.Show("a", first, 393, 852)
	d.Show("b", &d1Holder{}, 400, 1100)
	order = append(order, b.list()[1:]...)
	if n, _ := first.counts(); n != 1 || !reflect.DeepEqual(order, []string{"first left", "b 400x1100"}) {
		t.Fatalf("order %q", order)
	}
	d.Hide("a")
	if d.Current() == nil {
		t.Fatal("the first's late removal took the second's")
	}
}

func TestG201d1PhoneDisplayInOrder(t *testing.T) {
	b := &d1Bridge{available: true, gate: make(chan struct{})}
	d := NewPhoneDisplays(b.bridge(false), nil, nil)
	h := &d1Holder{}
	tail := func() chan struct{} { d.chain.mu.Lock(); defer d.chain.mu.Unlock(); return d.chain.tail }
	var wg sync.WaitGroup
	start := func(f func()) {
		was := tail()
		wg.Add(1)
		go func() { defer wg.Done(); f() }()
		settle(t, "queued", func() bool { return tail() != was })
	}
	start(func() { d.Show("a", h, 393, 852) })
	start(func() { d.Hide("a") })
	start(func() { d.Show("a", h, 393, 600) })
	close(b.gate)
	wg.Wait()
	if c := b.list(); !reflect.DeepEqual(c, []string{"a 393x852", "a 0x0", "a 393x600"}) {
		t.Fatalf("calls %q", c)
	}
	if d.Current().Height != 1200 {
		t.Fatal("not the last shape")
	}
}

func TestG201d1PhoneDisplayAppGone(t *testing.T) {
	b := &d1Bridge{available: true}
	d := NewPhoneDisplays(b.bridge(true), nil, nil)
	h := &d1Holder{}
	d.Show("a", h, 669, 707)
	b.mu.Lock()
	b.available = false
	b.mu.Unlock()
	b.goneFn()
	settle(t, "told", func() bool { n, _ := h.counts(); return n == 1 })
	d.Hide("nobody")
	seven := int64(7)
	if h.lost[0] != PhoneDisplayGone || d.Current() != nil || d.IsPhoneDisplay(&seven) {
		t.Fatalf("lost %q", h.lost)
	}
	if c := b.list(); !reflect.DeepEqual(c, []string{"a 669x707"}) {
		t.Fatalf("a removal went to an app that is gone: %q", c)
	}
	b.mu.Lock()
	b.available = true
	b.mu.Unlock()
	b.backFn()
	b.backFn()
	if _, r := h.counts(); r != 1 {
		t.Fatalf("regains %d", r)
	}

	// Asked while the app was away: asked again once it is back.
	b2 := &d1Bridge{}
	d2 := NewPhoneDisplays(b2.bridge(true), nil, nil)
	h2 := &d1Holder{}
	if _, err := d2.Show("a", h2, 669, 494); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("err %v", err)
	}
	b2.backFn()
	if _, r := h2.counts(); r != 1 {
		t.Fatal("not asked again")
	}

	// Turned off, or left: not asked again.
	b3 := &d1Bridge{available: true}
	d3 := NewPhoneDisplays(b3.bridge(true), nil, nil)
	h3 := &d1Holder{}
	d3.Show("a", h3, 669, 707)
	b3.goneFn()
	settle(t, "told", func() bool { n, _ := h3.counts(); return n == 1 })
	d3.Hide("a")
	b3.backFn()
	if _, r := h3.counts(); r != 0 {
		t.Fatal("asked again after leaving")
	}
}

func TestG201d1PhoneDisplayReleaseWarm(t *testing.T) {
	b := &d1Bridge{available: true}
	clock := newFakeClock()
	d := NewPhoneDisplays(b.bridge(false), clock.AfterFunc, nil)
	h := &d1Holder{}
	d.Show("a", h, 393, 852)
	d.Release("a", PhoneDisplayRelease)
	clock.advance(PhoneDisplayRelease - time.Millisecond)
	// The reconnect reuses it: no removal.
	d.Show("a", h, 393, 852)
	clock.advance(time.Minute)
	if c := b.list(); !reflect.DeepEqual(c, []string{"a 393x852", "a 393x852"}) {
		t.Fatalf("calls %q", c)
	}
	d.Release("a", PhoneDisplayRelease)
	clock.advance(PhoneDisplayRelease)
	settle(t, "removed", func() bool { return d.Current() == nil })
	settle(t, "asked", func() bool { return len(b.list()) == 3 })
	if b.list()[2] != "a 0x0" {
		t.Fatalf("calls %q", b.list())
	}
}

func TestG201d1PhoneSize(t *testing.T) {
	o := func(w, h any) *jsonx.Object { x := jsonx.NewObject(); x.Set("w", w); x.Set("h", h); return x }
	if s := ParsePhoneSize(o(393.4, 852.0)); s == nil || *s != (Size{W: 393, H: 852}) {
		t.Fatalf("%+v", s)
	}
	nan := math.NaN()
	for _, bad := range []any{nil, o(10.0, 852.0), o(393.0, 9000.0), o("393", 852.0), o(nan, 852.0)} {
		if ParsePhoneSize(bad) != nil {
			t.Fatalf("took %v", bad)
		}
	}
	if s := ParseFitParam("393x852.5"); s == nil || *s != (Size{W: 393, H: 853}) {
		t.Fatalf("%+v", s)
	}
	if ParseFitParam("393x") != nil || ParseFitParam("-1x900") != nil || ParseFitParam("50x900") != nil {
		t.Fatal("took a bad fit")
	}
}

// TestPrivacyHeldOverASocketSwap: another monitor picked on the phone opens
// a new socket; the curtain stays up across the swap (Discord: Axel Burks).
func TestPrivacyHeldOverASocketSwap(t *testing.T) {
	app, clock := newD1App(), newFakeClock()
	p := NewPrivacyScreen(app.post, time.Hour, 0, clock.AfterFunc, nil)
	old, fresh := &struct{ n int }{}, &struct{ n int }{}
	p.Set(old, true)
	p.Settled()
	p.ReleaseLater(old, PrivacyDropHold)
	clock.advance(time.Second)
	p.Set(fresh, true)
	p.Settled()
	clock.advance(PrivacyDropHold)
	p.Settled()
	for _, c := range app.list() {
		if !c.on {
			t.Fatal("taken down across the swap")
		}
	}
	// A drop nobody comes back from takes it down once the hold is over.
	p.ReleaseLater(fresh, PrivacyDropHold)
	clock.advance(PrivacyDropHold - time.Millisecond)
	p.Settled()
	if c := app.list(); !c[len(c)-1].on {
		t.Fatal("down before the hold")
	}
	clock.advance(time.Millisecond)
	p.Settled()
	if c := app.list(); c[len(c)-1].on {
		t.Fatal("not down after the hold")
	}
}

// Discord: 思维怪怪 — when Show times out waiting for the bridge (or a handover
// fails with no surviving owner), PhoneDisplays sends a compensating 0×0
// teardown and HideAll clears any remaining dirty display with wildcard "*".
func TestG201d1PhoneDisplayTimeoutAndWildcardCleanup(t *testing.T) {
	b := &d1Bridge{available: true, fail: "the virtual display did not come up in time"}
	d := NewPhoneDisplays(b.bridge(false), newFakeClock().AfterFunc, nil)
	if _, err := d.Show("s1", &d1Holder{}, 1800, 1200); err == nil {
		t.Fatal("expected timeout error")
	}
	if got := b.list(); !reflect.DeepEqual(got, []string{"s1 1800x1200", "s1 0x0"}) {
		t.Fatalf("timeout cleanup calls = %q, want [s1 1800x1200 s1 0x0]", got)
	}

	// Handover fails after previous owner was dropped: HideAll sends wildcard "*" cleanup.
	b2 := &d1Bridge{available: true}
	d2 := NewPhoneDisplays(b2.bridge(false), newFakeClock().AfterFunc, nil)
	if _, err := d2.Show("s1", &d1Holder{}, 1800, 1200); err != nil {
		t.Fatalf("initial show: %v", err)
	}
	b2.mu.Lock()
	b2.fail = "reshape rejected"
	b2.mu.Unlock()
	if _, err := d2.Show("s2", &d1Holder{}, 1200, 1800); err == nil {
		t.Fatal("expected handover error")
	}
	d2.HideAll()
	if got := b2.list(); !reflect.DeepEqual(got, []string{"s1 1800x1200", "s2 1200x1800", "* 0x0"}) {
		t.Fatalf("handover-fail HideAll calls = %q", got)
	}
}
