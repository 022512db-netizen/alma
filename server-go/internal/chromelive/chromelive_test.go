package chromelive

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G198: the Remote Browser on Go. Chrome is a fake relay: no test reaches
// a real Chrome, the extension, or a browser.
type fakeRelay struct {
	mu        sync.Mutex
	connected bool
	calls     []string
	tabs      string            // tabs.list's answer (JSON)
	answers   map[string]string // a CDP method's answer (JSON)
	hold      map[string]chan struct{}
	subs      map[string]map[int]func(any, float64, bool)
	n         int
	created   float64
}

func newRelay() *fakeRelay {
	return &fakeRelay{connected: true, tabs: `[]`, answers: map[string]string{}, hold: map[string]chan struct{}{}, subs: map[string]map[int]func(any, float64, bool){}}
}

func (f *fakeRelay) Connected() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.connected
}

func (f *fakeRelay) Request(method string, p *jsonx.Object) (any, error) {
	f.mu.Lock()
	var key, call string
	if method == "cdp.send" {
		key = jsonx.ToString(p.Val("method"))
		call = fmt.Sprintf("%v %s %s", p.Val("tabId"), key, jsonx.MarshalString(p.Val("params")))
	} else {
		key = method
		call = method + " " + jsonx.MarshalString(p)
	}
	f.calls = append(f.calls, call)
	hold := f.hold[key]
	answer, ok := f.answers[key]
	switch method {
	case "tabs.list":
		answer, ok = f.tabs, true
	case "tabs.create":
		if f.created == 0 {
			f.mu.Unlock()
			return jsonx.NewObject(), nil
		}
		answer, ok = fmt.Sprintf(`{"id":%v}`, f.created), true
	}
	f.mu.Unlock()
	if hold != nil {
		<-hold
	}
	if !ok {
		return jsonx.NewObject(), nil
	}
	if strings.HasPrefix(answer, "error:") {
		return nil, errors.New(strings.TrimPrefix(answer, "error:"))
	}
	return jsonx.Parse([]byte(answer))
}

func (f *fakeRelay) OnCDPEvent(method string, fn func(any, float64, bool)) func() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	id := f.n
	if f.subs[method] == nil {
		f.subs[method] = map[int]func(any, float64, bool){}
	}
	f.subs[method][id] = fn
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.subs[method], id)
	}
}

func (f *fakeRelay) emit(method, params string, tab float64) {
	f.mu.Lock()
	var fns []func(any, float64, bool)
	for _, fn := range f.subs[method] {
		fns = append(fns, fn)
	}
	f.mu.Unlock()
	p, _ := jsonx.Parse([]byte(params))
	for _, fn := range fns {
		fn(p, tab, true)
	}
}

func (f *fakeRelay) listeners() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, m := range f.subs {
		n += len(m)
	}
	return n
}

func (f *fakeRelay) set(fn func()) {
	f.mu.Lock()
	fn()
	f.mu.Unlock()
}

func (f *fakeRelay) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeRelay) count(sub string) int {
	n := 0
	for _, c := range f.callList() {
		if strings.Contains(c, sub) {
			n++
		}
	}
	return n
}

func (f *fakeRelay) waitCall(t *testing.T, sub string, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for f.count(sub) < n {
		if time.Now().After(deadline) {
			t.Fatalf("no call %q (x%d) in %q", sub, n, f.callList())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// quick is every timing short and the slow ones (poll, still, stall) out of the way.
var quick = Timing{MinFrame: time.Millisecond, Poll: time.Hour, StillAfter: time.Hour, AckStall: time.Hour, InputStall: time.Hour, RepaintAfter: time.Hour, ExtentSettle: time.Hour}

type harness struct {
	srv     *httptest.Server
	svc     *Service
	revoked bool
	phone   bool
}

func newHarness(t *testing.T, r *fakeRelay, tm Timing) *harness {
	h := &harness{svc: &Service{Relay: r, T: tm}}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		h.svc.ServeHTTP(w, req, req.URL.Query(), h.revoked, h.phone)
	}))
	t.Cleanup(h.srv.Close)
	return h
}

type viewerConn struct {
	t    *testing.T
	conn *websocket.Conn
	msgs chan *jsonx.Object
	err  chan error
}

func (h *harness) dial(t *testing.T, query string) *viewerConn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.srv.URL, "http")+Path+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadLimit(1 << 20)
	v := &viewerConn{t: t, conn: c, msgs: make(chan *jsonx.Object, 256), err: make(chan error, 1)}
	go func() {
		for {
			_, b, err := c.Read(context.Background())
			if err != nil {
				v.err <- err
				close(v.msgs)
				return
			}
			o, _ := jsonx.Parse(b)
			m, _ := jsonx.AsObject(o)
			v.msgs <- m
		}
	}()
	t.Cleanup(func() { _ = c.CloseNow() })
	return v
}

func (v *viewerConn) send(s string) {
	v.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := v.conn.Write(ctx, websocket.MessageText, []byte(s)); err != nil {
		v.t.Fatal(err)
	}
}

// next is the next message of type typ (others before it are skipped).
func (v *viewerConn) next(typ string) *jsonx.Object {
	v.t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case m, ok := <-v.msgs:
			if !ok {
				v.t.Fatalf("closed waiting for %s: %v", typ, <-v.err)
			}
			if m != nil && m.Val("type") == typ {
				return m
			}
		case <-timeout:
			v.t.Fatalf("no %s message", typ)
		}
	}
}

// none: no message of type typ for a while.
func (v *viewerConn) none(typ string, d time.Duration) {
	v.t.Helper()
	timeout := time.After(d)
	for {
		select {
		case m, ok := <-v.msgs:
			if ok && m != nil && m.Val("type") == typ {
				v.t.Fatalf("unexpected %s", jsonx.MarshalString(m))
			}
		case <-timeout:
			return
		}
	}
}

func (v *viewerConn) closed() websocket.StatusCode {
	v.t.Helper()
	select {
	case err := <-v.err:
		return websocket.CloseStatus(err)
	case <-time.After(5 * time.Second):
		v.t.Fatal("not closed")
	}
	return 0
}

func js(m *jsonx.Object) string { return jsonx.MarshalString(m) }

func frameParams(data string, w, h int, sy float64) string {
	return fmt.Sprintf(`{"data":%q,"sessionId":1,"metadata":{"deviceWidth":%d,"deviceHeight":%d,"scrollOffsetY":%v,"pageScaleFactor":1}}`, data, w, h, sy)
}

func TestG198Viewer(t *testing.T) {
	r := newRelay()
	r.tabs = `[{"id":5,"url":"https://a.test/","title":"A","status":"complete"},{"id":6,"url":"about:blank","title":"","pinned":true}]`
	h := newHarness(t, r, quick)
	v := h.dial(t, "?tab=5&ack=1")

	if m := v.next("tabs"); js(m) != `{"type":"tabs","tabs":[{"id":"5","url":"https://a.test/","title":"A","loading":false,"pinned":false,"agent":false}],"activeId":"5"}` {
		t.Fatal(js(m))
	}
	if m := v.next("page"); js(m) != `{"type":"page","url":"https://a.test/","title":"A","loading":false}` {
		t.Fatal(js(m))
	}
	if m := v.next("status"); js(m) != `{"type":"status","bound":true,"url":"https://a.test/","title":"A","loading":false}` {
		t.Fatal(js(m))
	}
	r.waitCall(t, `5 Page.startScreencast {"format":"jpeg","quality":60,"maxWidth":1600,"maxHeight":1600,"everyNthFrame":1}`, 1)
	if c := r.callList(); !strings.Contains(strings.Join(c, "|"), "5 Page.enable {}|5 Page.bringToFront {}|5 Page.startScreencast") {
		t.Fatal(c)
	}

	// Frames: the viewport when it changes, each frame acknowledged to Chrome.
	r.emit("Page.screencastFrame", frameParams("QUJD", 390, 844, 10), 5)
	r.emit("Page.screencastFrame", frameParams("T1RIRVI=", 390, 844, 0), 9) // another tab's
	if m := v.next("viewport"); js(m) != `{"type":"viewport","width":390,"height":844}` {
		t.Fatal(js(m))
	}
	if m := v.next("frame"); js(m) != `{"type":"frame","data":"QUJD","width":390,"height":844,"seq":1,"scrolled":0,"sy":10}` {
		t.Fatal(js(m))
	}
	r.waitCall(t, `5 Page.screencastFrameAck {"sessionId":1}`, 1)
	// Three unacknowledged frames fill the window; the fourth waits for an ack.
	for i := 2; i <= 3; i++ {
		r.emit("Page.screencastFrame", frameParams(fmt.Sprint("F", i), 390, 844, 10), 5)
		if m := v.next("frame"); m.Val("seq") != float64(i) {
			t.Fatal(js(m))
		}
	}
	r.emit("Page.screencastFrame", frameParams("F4", 390, 844, 10), 5)
	v.none("frame", 80*time.Millisecond)
	v.send(`{"type":"frame_ack","seq":3}`)
	if m := v.next("frame"); m.Val("seq") != 4.0 || m.Val("data") != "F4" {
		t.Fatal(js(m))
	}
	v.send(`{"type":"frame_ack","seq":4}`)

	// Input, one message at a time, in order.
	v.send(`{"type":"tap","x":10,"y":20}`)
	v.send(`{"type":"key","key":"cmd+a"}`)
	v.send(`{"type":"key","key":"Enter"}`)
	r.waitCall(t, `5 Input.dispatchKeyEvent {"type":"keyUp","key":"Enter"`, 1)
	var input []string
	for _, c := range r.callList() {
		if strings.Contains(c, "Input.") {
			input = append(input, c)
		}
	}
	want := []string{
		`5 Input.dispatchMouseEvent {"type":"mouseMoved","x":10,"y":20}`,
		`5 Input.dispatchMouseEvent {"type":"mousePressed","x":10,"y":20,"button":"left","buttons":1,"clickCount":1}`,
		`5 Input.dispatchMouseEvent {"type":"mouseReleased","x":10,"y":20,"button":"left","buttons":0,"clickCount":1}`,
		`5 Input.dispatchKeyEvent {"type":"rawKeyDown","key":"a","code":"KeyA","windowsVirtualKeyCode":65,"nativeVirtualKeyCode":65,"modifiers":4,"commands":["selectAll"]}`,
		`5 Input.dispatchKeyEvent {"type":"keyUp","key":"a","code":"KeyA","windowsVirtualKeyCode":65,"nativeVirtualKeyCode":65,"modifiers":4}`,
		`5 Input.dispatchKeyEvent {"type":"keyDown","key":"Enter","code":"Enter","windowsVirtualKeyCode":13,"nativeVirtualKeyCode":13,"modifiers":0,"text":"\r"}`,
		`5 Input.dispatchKeyEvent {"type":"keyUp","key":"Enter","code":"Enter","windowsVirtualKeyCode":13,"nativeVirtualKeyCode":13,"modifiers":0}`,
	}
	if strings.Join(input, "\n") != strings.Join(want, "\n") {
		t.Fatal(strings.Join(input, "\n"))
	}

	// The address bar: the typed address shown at once, then the page's own.
	v.send(`{"type":"navigate","url":"example.com"}`)
	if m := v.next("page"); js(m) != `{"type":"page","url":"https://example.com","title":"","loading":true}` {
		t.Fatal(js(m))
	}
	r.waitCall(t, `5 Page.navigate {"url":"https://example.com"}`, 1)
	r.emit("Page.frameNavigated", `{"frame":{"id":"f","parentId":"p","url":"https://ad.test/"}}`, 5) // a subframe
	r.emit("Page.frameNavigated", `{"frame":{"id":"f","url":"https://example.com/x"}}`, 5)
	if m := v.next("page"); js(m) != `{"type":"page","url":"https://example.com/x","title":"A","loading":true}` {
		t.Fatal(js(m))
	}

	// The viewer's size: the tab laid out at it, and a picture at once.
	r.set(func() { r.answers["Page.captureScreenshot"] = `{"data":"U0hPVA=="}` })
	v.send(`{"type":"view_size","width":400.4,"height":800,"scale":5}`)
	if m := v.next("frame"); js(m) != `{"type":"frame","data":"U0hPVA==","width":400,"height":800,"seq":5,"scrolled":0}` {
		t.Fatal(js(m))
	}
	r.waitCall(t, `5 Emulation.setDeviceMetricsOverride {"width":400,"height":800,"deviceScaleFactor":3,"mobile":true,"screenWidth":400,"screenHeight":800}`, 1)
	v.send(`{"type":"frame_ack","seq":5}`)
	v.send(`{"type":"view_size","width":400,"height":800,"scale":3}`) // the same: nothing
	v.send(`{"type":"rtc_start"}`)
	if m := v.next("rtc"); js(m) != `{"type":"rtc","state":"unavailable"}` {
		t.Fatal(js(m))
	}
	if n := r.count("Emulation.setDeviceMetricsOverride"); n != 1 {
		t.Fatal(n)
	}

	// A new tab: opened for viewing, and the strip has both.
	r.set(func() {
		r.created = 7
		r.tabs = `[{"id":5,"url":"https://example.com/x","title":"X"},{"id":7,"url":"","title":""}]`
	})
	v.send(`{"type":"tab","action":"new","url":"b.test"}`)
	r.waitCall(t, `tabs.create {"url":"https://b.test","active":true}`, 1)
	if m := v.next("tabs"); js(m) != `{"type":"tabs","tabs":[{"id":"5","url":"https://example.com/x","title":"X","loading":false,"pinned":false,"agent":false},{"id":"7","url":"","title":"","loading":false,"pinned":false,"agent":false}],"activeId":"7"}` {
		t.Fatal(js(m))
	}
	if m := v.next("status"); js(m) != `{"type":"status","bound":true,"url":"https://b.test","title":"","loading":true}` {
		t.Fatal(js(m))
	}
	r.waitCall(t, `5 Page.stopScreencast {}`, 1)
	r.waitCall(t, `5 Emulation.clearDeviceMetricsOverride {}`, 1)
	r.waitCall(t, `7 Emulation.setDeviceMetricsOverride`, 1)
	r.waitCall(t, `7 Page.startScreencast`, 1)

	// Closing the viewed tab: the last other one is viewed.
	r.set(func() { r.tabs = `[{"id":5,"url":"https://example.com/x","title":"X"}]` })
	v.send(`{"type":"tab","action":"close","id":"7"}`)
	r.waitCall(t, `7 Page.close {}`, 1)
	if m := v.next("status"); m.Val("bound") != true || m.Val("url") != "https://example.com/x" {
		t.Fatal(js(m))
	}
	r.waitCall(t, `5 Page.startScreencast`, 2)

	// Gone: the screencast stops, the size is given back, no listener is left.
	_ = v.conn.Close(websocket.StatusNormalClosure, "")
	r.waitCall(t, `5 Page.stopScreencast {}`, 2)
	r.waitCall(t, `5 Emulation.clearDeviceMetricsOverride {}`, 2)
	deadline := time.Now().Add(5 * time.Second)
	for r.listeners() != 0 {
		if time.Now().After(deadline) {
			t.Fatal(r.listeners())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestG198Refusals(t *testing.T) {
	r := newRelay()
	h := newHarness(t, r, quick)
	for _, q := range []string{"", "?tab=0", "?tab=1.5", "?tab=abc", "?tab=9007199254740992"} {
		if code := h.dial(t, q).closed(); code != 4400 {
			t.Fatal(q, code)
		}
	}
	h.revoked = true
	if code := h.dial(t, "?tab=5").closed(); code != 4403 {
		t.Fatal(code)
	}
	h.revoked = false

	// The relay not connected: said so, nothing asked of Chrome.
	r.set(func() { r.connected = false })
	v := h.dial(t, "?tab=5")
	if m := v.next("status"); js(m) != `{"type":"status","bound":false,"error":"Chrome Relay is not connected"}` {
		t.Fatal(js(m))
	}
	// The tab is gone.
	r.set(func() { r.connected = true })
	v = h.dial(t, "?tab=5")
	if m := v.next("status"); js(m) != `{"type":"status","bound":false,"error":"The tab was closed"}` {
		t.Fatal(js(m))
	}
	if n := r.count("Page.startScreencast"); n != 0 {
		t.Fatal(n)
	}

	// A phone's socket closes when the phone is removed; another's stays.
	r.set(func() { r.tabs = `[{"id":5,"url":"https://a.test/","title":"A"}]` })
	desk := h.dial(t, "?tab=5")
	desk.next("status")
	h.phone = true
	ph := h.dial(t, "?tab=5")
	ph.next("status")
	h.svc.ClosePhones(4001, "phone removed")
	if code := ph.closed(); code != 4001 {
		t.Fatal(code)
	}
	desk.send(`{"type":"rtc_start"}`)
	desk.next("rtc")
}

// Two viewers share one screencast and one sound capture.
func TestG198SharedCastAndAudio(t *testing.T) {
	r := newRelay()
	r.tabs = `[{"id":5,"url":"https://a.test/","title":"A"}]`
	r.answers["Page.addScriptToEvaluateOnNewDocument"] = `{"identifier":"s1"}`
	h := newHarness(t, r, quick)
	a := h.dial(t, "?tab=5&audio=1")
	a.next("status")
	r.waitCall(t, "5 Page.startScreencast", 1)
	r.waitCall(t, `5 Runtime.evaluate {"expression":"(() => {`, 1)
	b := h.dial(t, "?tab=5&audio=1")
	b.next("status")
	r.emit("Page.screencastFrame", frameParams("QUJD", 390, 844, 0), 5)
	a.next("frame")
	b.next("frame")
	// A later viewer gets the last frame at once.
	c := h.dial(t, "?tab=5")
	if m := c.next("frame"); m.Val("data") != "QUJD" {
		t.Fatal(js(m))
	}
	if n := r.count("Page.startScreencast"); n != 1 {
		t.Fatal(n)
	}
	if n := r.count("Runtime.addBinding"); n != 1 {
		t.Fatal(n)
	}
	calls := strings.Join(r.callList(), "\n")
	if !strings.Contains(calls, `5 Runtime.addBinding {"name":"__almaAudioOut"}`) || !strings.Contains(calls, `const RATE = 24000;`) {
		t.Fatal(calls)
	}
	r.emit("Runtime.bindingCalled", `{"name":"__almaAudioOut","payload":"QVVE"}`, 5)
	r.emit("Runtime.bindingCalled", `{"name":"other","payload":"x"}`, 5)
	for _, v := range []*viewerConn{a, b} {
		if m := v.next("audio"); js(m) != `{"type":"audio","data":"QVVE","rate":24000,"channels":2,"codec":"ima-adpcm"}` {
			t.Fatal(js(m))
		}
	}
	c.none("audio", 50*time.Millisecond)

	_ = a.conn.Close(websocket.StatusNormalClosure, "")
	_ = c.conn.Close(websocket.StatusNormalClosure, "")
	time.Sleep(50 * time.Millisecond)
	if r.count("Page.stopScreencast") != 0 || r.count("Runtime.removeBinding") != 0 {
		t.Fatal(r.callList())
	}
	_ = b.conn.Close(websocket.StatusNormalClosure, "")
	r.waitCall(t, "5 Page.stopScreencast", 1)
	r.waitCall(t, `5 Runtime.evaluate {"expression":"window.__almaAudio && window.__almaAudio.off()"}`, 1)
	r.waitCall(t, `5 Page.removeScriptToEvaluateOnNewDocument {"identifier":"s1"}`, 1)
	r.waitCall(t, `5 Runtime.removeBinding {"name":"__almaAudioOut"}`, 1)
}

// Scrolls that arrive while one waits its turn become one wheel event, and
// the viewer hears which of them the page shows.
func TestG198Scrolls(t *testing.T) {
	r := newRelay()
	r.tabs = `[{"id":5,"url":"https://a.test/","title":"A"}]`
	tm := quick
	tm.ExtentSettle = time.Millisecond
	h := newHarness(t, r, tm)
	v := h.dial(t, "?tab=5")
	v.next("status")
	release := make(chan struct{})
	r.set(func() { r.hold["Input.dispatchMouseEvent"] = release })
	v.send(`{"type":"scroll","x":1,"y":2,"dx":0,"dy":10,"id":1}`)
	r.waitCall(t, `"deltaY":10`, 1)
	v.send(`{"type":"scroll","x":1,"y":2,"dx":0,"dy":5,"id":2}`)
	v.send(`{"type":"scroll","x":3,"y":4,"dx":1,"dy":7,"id":3}`)
	time.Sleep(20 * time.Millisecond)
	r.set(func() { delete(r.hold, "Input.dispatchMouseEvent") })
	close(release)
	r.waitCall(t, `5 Input.dispatchMouseEvent {"type":"mouseWheel","x":3,"y":4,"deltaX":1,"deltaY":12}`, 1)
	if n := r.count("mouseWheel"); n != 2 {
		t.Fatal(r.callList())
	}
	// Chrome took them without the page moving: shown as they are.
	if m := v.next("scrolled"); m.Val("id") != 3.0 {
		t.Fatal(js(m))
	}
	r.waitCall(t, "5 Page.getLayoutMetrics", 2)
	// A frame that moved by the first one shows it.
	r.emit("Page.screencastFrame", frameParams("A", 390, 844, 0), 5)
	if m := v.next("frame"); m.Val("scrolled") != 3.0 {
		t.Fatal(js(m))
	}
	v.send(`{"type":"scroll","x":1,"y":2,"dy":30,"id":4}`)
	r.waitCall(t, `"deltaY":30`, 1)
	r.emit("Page.screencastFrame", frameParams("B", 390, 844, 30), 5)
	if m := v.next("frame"); m.Val("scrolled") != 4.0 || m.Val("sy") != 30.0 {
		t.Fatal(js(m))
	}
}

func TestG198Extent(t *testing.T) {
	r := newRelay()
	r.tabs = `[{"id":5,"url":"https://a.test/","title":"A"}]`
	r.answers["Page.getLayoutMetrics"] = `{"cssVisualViewport":{"clientHeight":800,"scale":2},"cssContentSize":{"height":1000.2}}`
	h := newHarness(t, r, quick)
	v := h.dial(t, "?tab=5")
	if m := v.next("extent"); js(m) != `{"type":"extent","maxY":400}` {
		t.Fatal(js(m))
	}
}

func TestG198Open(t *testing.T) {
	r := newRelay()
	s := &Service{Relay: r}
	if _, err := s.Open("https://a.test/"); err == nil || err.Error() != "Chrome did not open a tab" {
		t.Fatal(err)
	}
	r.created = 12
	if id, err := s.Open("https://a.test/"); id != 12 || err != nil {
		t.Fatal(id, err)
	}
	if !s.isRemote(12) || s.opening[12] != "https://a.test/" {
		t.Fatal(s.remote, s.opening)
	}
	r.created = 13
	if _, err := s.Open("about:blank"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.opening[13]; ok || !s.isRemote(13) {
		t.Fatal(s.opening)
	}
}

func TestG198Keys(t *testing.T) {
	for in, want := range map[string]string{
		"cmd+shift+z":    "z 12 [redo]",
		"cmd+A":          "a 4 [selectAll]",
		"shift+A":        "A 8 []",
		"ctrl+alt+a":     "a 3 []",
		"+":              "+ 0 []",
		"cmd++":          "+ 4 []",
		"Enter":          "Enter 0 []",
		"meta+ArrowLeft": "ArrowLeft 4 [moveToBeginningOfLine]",
		"ctrl+Backspace": "Backspace 2 [deleteToBeginningOfLine]",
	} {
		c := chordOf(in)
		if got := fmt.Sprint(c.key, " ", c.modifiers, " ", c.commands); got != want {
			t.Fatalf("%q: %s", in, got)
		}
	}
	for in, want := range map[string]keyFields{
		"a":     {"a", "KeyA", 65, "a"},
		"7":     {"7", "Digit7", 55, "7"},
		"é":     {"é", "", 201, "é"},
		"Space": {" ", "Space", 32, " "},
		"F5":    {"F5", "", 0, ""},
	} {
		if got := keyInfo(in); got != want {
			t.Fatalf("%q: %+v", in, got)
		}
	}
	for in, want := range map[string]string{
		"  ":               "about:blank",
		"example.com":      "https://example.com",
		"localhost:3000/x": "localhost:3000/x", // a scheme to JS too
		"localhost/x":      "https://localhost/x",
		"10.0.0.1:8080":    "https://10.0.0.1:8080",
		"mailto:a@x.test":  "mailto:a@x.test",
		"what is go":       "https://www.google.com/search?q=what%20is%20go",
		"a.b c":            "https://www.google.com/search?q=a.b%20c",
		"中文":               "https://www.google.com/search?q=%E4%B8%AD%E6%96%87",
	} {
		if got := resolveTypedAddress(in); got != want {
			t.Fatalf("%q: %s", in, got)
		}
	}
	vs := func(s string) string {
		o, _ := jsonx.Parse([]byte(s))
		m, _ := jsonx.AsObject(o)
		if v := viewSizeOf(m); v != nil {
			return fmt.Sprint(*v)
		}
		return "nil"
	}
	for in, want := range map[string]string{
		`{"width":390.4,"height":844,"scale":3.5}`: "{390 844 3}",
		`{"width":"500","height":"600"}`:           "{500 600 2}",
		`{"width":239,"height":600,"scale":2}`:     "nil",
		`{"width":600,"height":2401}`:              "nil",
		`{"width":600,"height":600,"scale":0.5}`:   "{600 600 1}",
		`{"width":600,"height":600,"scale":null}`:  "{600 600 1}",
	} {
		if got := vs(in); got != want {
			t.Fatalf("%s: %s", in, got)
		}
	}
}

func TestG198ScrollLedger(t *testing.T) {
	var l scrollLedger
	f := func(x float64) *float64 { return &x }
	a := l.add(1, 10)
	b := l.add(2, 10)
	l.markSent(a)
	l.markSent(b)
	if got := l.onFrame(f(0), f(1), 0); got != 0 {
		t.Fatal(got)
	}
	if got := l.onFrame(f(10), f(1), 1); got != 1 { // moved by the first
		t.Fatal(got)
	}
	l.markDone(b, 5)
	if at, ok := l.nextIdleAt(); !ok || at != 65 {
		t.Fatal(at, ok)
	}
	if l.idle(64) || !l.idle(65) || l.applied != 2 {
		t.Fatal(l.applied)
	}
	c := l.add(3, 5)
	l.merge(c, 4, 5)
	l.reset()
	if l.applied != 4 || l.haveY {
		t.Fatal(l.applied)
	}
}
