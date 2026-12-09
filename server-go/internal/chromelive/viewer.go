package chromelive

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// inputTypes is INPUT_TYPES: what the page answers (or not) in time.
var inputTypes = map[string]bool{"tap": true, "double_tap": true, "scroll": true, "text": true, "key": true}

// shownURL is shownUrl: a blank tab reads as a new tab (an empty address).
func shownURL(u string) string {
	if u == "about:blank" {
		return ""
	}
	return u
}

// jsNum is the viewer's num(): a finite number, else 0.
func jsNum(v any) float64 {
	if f, ok := v.(float64); ok && !math.IsNaN(f) && !math.IsInf(f, 0) {
		return f
	}
	return 0
}

// jsNumber is Number(o[k]) (absent: undefined, NaN).
func jsNumber(o *jsonx.Object, k string) float64 {
	if o == nil {
		return math.NaN()
	}
	v, ok := o.Get(k)
	if !ok {
		return math.NaN()
	}
	return jsonx.ToNumber(v)
}

func isSafeInteger(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0) && f == math.Trunc(f) && math.Abs(f) <= 1<<53-1
}

// jsNumString is String(n) for a tab id.
func jsNumString(f float64) string {
	if isSafeInteger(f) {
		return strconv.FormatInt(int64(f), 10)
	}
	return jsonx.ToString(f)
}

type pageState struct {
	url, title string
	loading    bool
}

// viewerFrame is ViewerFrame: a frame and the last of the viewer's scrolls it shows.
type viewerFrame struct {
	frame
	scrolled float64
}

type ackEntry struct{ seq, bytes int }

// job is one message waiting its turn (a scroll's fields still grow while it waits).
type job struct {
	msg   *jsonx.Object // nil: not an object (an array)
	typ   string
	entry *scrollEntry
}

// viewer is one /ws/chrome socket (attachChromeLiveSocket). Every field is
// guarded by Service.mu.
type viewer struct {
	s     *Service
	c     *client
	ack   bool
	audio bool

	closed     bool
	tab        int64
	seq        int
	viewportW  int
	viewportH  int
	lastSentAt int64
	pending    *viewerFrame
	flushTimer *time.Timer
	unsub      func()
	unsubAudio func()
	pendingURL *string
	page       pageState
	tabsKey    string
	size       *viewSize

	unacked      []ackEntry
	unackedBytes int
	lastAckAt    int64

	scrolls        scrollLedger
	taggedW        int
	taggedH        int
	idleTimer      *time.Timer
	extentY        float64
	extentTimer    *time.Timer
	lastCastAt     int64
	repaintTimer   *time.Timer
	repainting     bool
	jobs           []*job
	waitingScroll  *job
	wake           *sync.Cond
	stopPoll       chan struct{}
	offNavigated   func()
	offLoaded      func()
	offWithinPage  func()
	workerFinished chan struct{}
}

// after is setTimeout into a timer slot (s.mu held): fn runs with s.mu
// held, unless the slot was cleared or given another timer since.
func (s *Service) after(d time.Duration, slot **time.Timer, fn func()) {
	if d < 0 {
		d = 0
	}
	var t *time.Timer
	t = time.AfterFunc(d, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if *slot != t {
			return
		}
		*slot = nil
		fn()
	})
	*slot = t
}

// stopTimer is clearTimeout on a slot (s.mu held).
func stopTimer(slot **time.Timer) {
	if *slot != nil {
		(*slot).Stop()
		*slot = nil
	}
}

// ServeHTTP is /ws/chrome?tab=<id>[&ack=1][&audio=1]. Revoked and IsPhone
// answer for the request; q is the URL's query as URLSearchParams reads it.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request, q map[string][]string, revoked, phone bool) {
	s.init()
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	conn.SetReadLimit(100 << 20)
	c := newClient(conn)
	if revoked {
		c.closeAfterQueued(4403, "device_revoked")
		c.wait()
		return
	}
	first := func(k string) (string, bool) {
		if v := q[k]; len(v) > 0 {
			return v[0], true
		}
		return "", false
	}
	tab := 0.0 // Number(null)
	if v, ok := first("tab"); ok {
		tab = jsonx.StringToNumber(v)
	}
	if !isSafeInteger(tab) || tab <= 0 {
		c.closeAfterQueued(4400, "bad chrome tab")
		c.wait()
		return
	}
	ackV, _ := first("ack")
	audioV, _ := first("audio")
	if phone {
		s.mu.Lock()
		s.phones[c] = true
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			delete(s.phones, c)
			s.mu.Unlock()
		}()
	}
	s.Attach(c, int64(tab), ackV == "1", audioV == "1")
}

// ClosePhones closes every phone's socket here (a paired phone was removed).
func (s *Service) ClosePhones(code int, reason string) {
	s.init()
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.phones {
		c.closeAfterQueued(websocket.StatusCode(code), reason)
	}
}

// Attach runs a viewer on c until its socket closes.
func (s *Service) Attach(c *client, firstTab int64, ack, audio bool) {
	s.init()
	v := &viewer{s: s, c: c, ack: ack, audio: audio, tab: firstTab, extentY: -1, stopPoll: make(chan struct{}), workerFinished: make(chan struct{})}
	v.wake = sync.NewCond(&s.mu)
	s.mu.Lock()
	v.lastAckAt = s.ms()
	s.addRemote(firstTab)
	s.mu.Unlock()

	v.offNavigated = s.Relay.OnCDPEvent("Page.frameNavigated", v.onNavigated)
	v.offLoaded = s.Relay.OnCDPEvent("Page.loadEventFired", v.onLoaded)
	v.offWithinPage = s.Relay.OnCDPEvent("Page.navigatedWithinDocument", v.onLoaded)
	go v.poll()
	go v.worker()
	go func() {
		if err := v.bind(firstTab); err != nil {
			s.mu.Lock()
			v.fail(err)
			s.mu.Unlock()
		}
	}()

	for {
		_, data, err := c.conn.Read(context.Background())
		if err != nil {
			break
		}
		v.onMessage(data)
	}
	c.closeAfterQueued(websocket.StatusNormalClosure, "")

	s.mu.Lock()
	v.closed = true
	close(v.stopPoll)
	stopTimer(&v.flushTimer)
	stopTimer(&v.repaintTimer)
	stopTimer(&v.idleTimer)
	stopTimer(&v.extentTimer)
	v.offNavigated()
	v.offLoaded()
	v.offWithinPage()
	v.unbind()
	v.wake.Broadcast()
	s.mu.Unlock()
	c.wait()
}

// send is ws.send(JSON.stringify(msg)) while open (s.mu held).
func (v *viewer) send(kv ...any) {
	if v.closed || !v.c.open() {
		return
	}
	v.c.send(jsonx.Marshal(obj(kv...)))
}

func (v *viewer) fail(err error) { v.send("type", "error", "message", err.Error()) }

// ---- frames (s.mu held) ----------------------------------------------------

func (v *viewer) windowFull() bool {
	return v.ack && (len(v.unacked) >= ackWindowFrames || v.unackedBytes >= ackWindowBytes)
}

func (v *viewer) sendFrame(f viewerFrame) {
	if v.closed {
		return
	}
	s := v.s
	if f.width != v.viewportW || f.height != v.viewportH {
		v.viewportW, v.viewportH = f.width, f.height
		v.send("type", "viewport", "width", float64(f.width), "height", float64(f.height))
	}
	if v.c.bufferedAmount() > maxBufferedBytes {
		v.pending = &f
		if v.flushTimer == nil {
			s.after(50*time.Millisecond, &v.flushTimer, v.flush)
		}
		return
	}
	if v.windowFull() {
		waited := s.ms() - v.lastAckAt
		if stall := s.T.AckStall.Milliseconds(); waited < stall {
			// Sent when an ack makes room (or the stall timer gives up waiting).
			v.pending = &f
			if v.flushTimer == nil {
				s.after(time.Duration(stall-waited)*time.Millisecond, &v.flushTimer, v.flush)
			}
			return
		}
		// Nothing acknowledged for a while: one frame, then wait again.
		v.lastAckAt = s.ms()
	}
	v.lastSentAt = s.ms()
	v.pending = nil
	v.seq++
	if v.ack {
		if len(v.unacked) == 0 {
			v.lastAckAt = v.lastSentAt
		}
		v.unacked = append(v.unacked, ackEntry{v.seq, len(f.data)})
		v.unackedBytes += len(f.data)
	}
	kv := []any{"type", "frame", "data", f.data, "width", float64(f.width), "height", float64(f.height), "seq", float64(v.seq), "scrolled", f.scrolled}
	if f.sy != nil && f.scale != nil && *f.scale != 0 && !math.IsNaN(*f.scale) {
		kv = append(kv, "sy", jsRound(*f.sy**f.scale*100)/100)
	}
	v.send(kv...)
}

func (v *viewer) onAck(acked float64) {
	freed := false
	for len(v.unacked) > 0 && float64(v.unacked[0].seq) <= acked {
		v.unackedBytes -= v.unacked[0].bytes
		v.unacked = v.unacked[1:]
		freed = true
	}
	if !freed {
		return
	}
	v.lastAckAt = v.s.ms()
	if v.pending != nil && !v.windowFull() {
		stopTimer(&v.flushTimer)
		v.onFrame(*v.pending)
	}
}

func (v *viewer) flush() {
	if v.pending != nil {
		v.sendFrame(*v.pending)
	}
}

func (v *viewer) onFrame(f viewerFrame) {
	s := v.s
	wait := s.T.MinFrame.Milliseconds() - (s.ms() - v.lastSentAt)
	if wait <= 0 && v.flushTimer == nil {
		v.sendFrame(f)
		return
	}
	v.pending = &f
	if v.flushTimer == nil {
		s.after(time.Duration(max(wait, 10))*time.Millisecond, &v.flushTimer, v.flush)
	}
}

// tag is a frame with the last of this viewer's scrolls it shows.
func (v *viewer) tag(f frame) viewerFrame {
	// A new page size: offsets before it are no measure of the ones after.
	if f.width != v.taggedW || f.height != v.taggedH {
		if v.taggedW != 0 {
			v.scrolls.reset()
		}
		v.taggedW, v.taggedH = f.width, f.height
	}
	return viewerFrame{f, v.scrolls.onFrame(f.sy, f.scale, v.s.ms())}
}

// watchIdle: scrolls the page took without painting anything new are
// shown as they are, frame or not.
func (v *viewer) watchIdle() {
	if v.idleTimer != nil {
		return
	}
	at, ok := v.scrolls.nextIdleAt()
	if !ok {
		return
	}
	s := v.s
	s.after(time.Duration(max(at-s.ms(), 0)+5)*time.Millisecond, &v.idleTimer, func() {
		if v.closed {
			return
		}
		if v.scrolls.idle(s.ms()) {
			v.send("type", "scrolled", "id", v.scrolls.applied)
		}
		v.watchIdle()
	})
}

// readExtent sends how far the page can scroll (DIP), for the viewer to
// stop at its ends.
func (v *viewer) readExtent() {
	s := v.s
	s.mu.Lock()
	if v.unsub == nil {
		s.mu.Unlock()
		return
	}
	id := v.tab
	s.mu.Unlock()
	mv, err := s.cdp(id, "Page.getLayoutMetrics", nil)
	s.mu.Lock()
	defer s.mu.Unlock()
	m, _ := jsonx.AsObject(mv)
	if err != nil || m == nil {
		m = nil
	}
	var vp, content *jsonx.Object
	if m != nil {
		if x := m.Val("cssVisualViewport"); jsonx.Truthy(x) {
			vp, _ = jsonx.AsObject(x)
			if vp == nil {
				vp = jsonx.NewObject() // a truthy non-object: its fields are undefined
			}
		}
		if x := m.Val("cssContentSize"); jsonx.Truthy(x) {
			content, _ = jsonx.AsObject(x)
			if content == nil {
				content = jsonx.NewObject()
			}
		}
	}
	if v.closed || id != v.tab || vp == nil || content == nil {
		return
	}
	scale := 1.0
	if x := vp.Val("scale"); jsonx.Truthy(x) {
		scale = jsonx.ToNumber(x)
	}
	maxY := math.Max(0, jsRound((jsNumber(content, "height")-jsNumber(vp, "clientHeight"))*scale))
	if math.IsNaN(maxY) || math.IsInf(maxY, 0) || maxY == v.extentY {
		return
	}
	v.extentY = maxY
	v.send("type", "extent", "maxY", maxY)
}

// readExtentSoon reads again once a scroll has settled (s.mu held): a page
// that loads more as it is scrolled grows.
func (v *viewer) readExtentSoon() {
	stopTimer(&v.extentTimer)
	v.s.after(v.s.T.ExtentSettle, &v.extentTimer, func() { go v.readExtent() })
}

// onAudio: small and late is no use; dropped, not queued, when the road is full.
func (v *viewer) onAudio(data string) {
	if v.c.bufferedAmount() > maxBufferedBytes {
		return
	}
	v.send("type", "audio", "data", data, "rate", float64(audioRate), "channels", float64(audioChannels), "codec", audioCodec)
}

// applySize lays the tab out at this viewer's size (nothing until it has sent one).
func (v *viewer) applySize(id int64) error {
	s := v.s
	s.mu.Lock()
	if v.size == nil {
		s.mu.Unlock()
		return nil
	}
	s.sizedBy[id] = v
	vs := *v.size
	s.mu.Unlock()
	_, err := s.cdp(id, "Emulation.setDeviceMetricsOverride", obj(
		"width", float64(vs.width),
		"height", float64(vs.height),
		"deviceScaleFactor", vs.scale,
		"mobile", true,
		"screenWidth", float64(vs.width),
		"screenHeight", float64(vs.height),
	))
	return err
}

// releaseSize puts the tab back at its window's size, unless another
// viewer has sized it since (s.mu held).
func (v *viewer) releaseSize(id int64) {
	if v.s.sizedBy[id] != v {
		return
	}
	delete(v.s.sizedBy, id)
	go func() { _, _ = v.s.cdp(id, "Emulation.clearDeviceMetricsOverride", nil) }()
}

// unbind (s.mu held).
func (v *viewer) unbind() {
	v.releaseSize(v.tab)
	if v.unsub != nil {
		v.unsub()
		v.unsub = nil
	}
	if v.unsubAudio != nil {
		v.unsubAudio()
		v.unsubAudio = nil
	}
}

// sendPage (s.mu held).
func (v *viewer) sendPage(next pageState) {
	if v.pendingURL != nil {
		next = pageState{url: *v.pendingURL, loading: true}
	} else if u, ok := v.s.opening[v.tab]; next.url == "" && ok {
		// Opened a moment ago and still blank: the link it is opening, not an empty address.
		next = pageState{url: u, loading: true}
	}
	if next == v.page {
		return
	}
	v.page = next
	v.send("type", "page", "url", next.url, "title", next.title, "loading", next.loading)
}

// str is `x || ”` for a string field.
func str(o *jsonx.Object, k string) string {
	if x := o.Val(k); jsonx.Truthy(x) {
		return jsonx.ToString(x)
	}
	return ""
}

// refresh re-reads the strip and the viewed tab from Chrome; false when the tab is gone.
func (v *viewer) refresh() bool {
	s := v.s
	r, err := s.Relay.Request("tabs.list", nil)
	if err != nil {
		return true
	}
	list, ok := r.([]any)
	if !ok {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if v.closed {
		return true
	}
	type tabRow struct {
		id float64
		o  *jsonx.Object
	}
	var all []tabRow
	open := map[int64]bool{}
	for _, t := range list {
		o, ok := jsonx.AsObject(t)
		if !ok {
			continue
		}
		id, ok := o.Val("id").(float64)
		if !ok {
			continue
		}
		all = append(all, tabRow{id, o})
		if isSafeInteger(id) {
			open[int64(id)] = true
		}
	}
	for _, id := range append([]int64(nil), s.remote...) {
		if !open[id] {
			s.dropRemote(id)
		}
	}
	cur := float64(v.tab)
	tabs := []any{}
	for _, t := range all {
		if !(isSafeInteger(t.id) && s.isRemote(int64(t.id))) && t.id != cur {
			continue
		}
		tabs = append(tabs, obj(
			"id", jsNumString(t.id),
			"url", shownURL(str(t.o, "url")),
			"title", str(t.o, "title"),
			"loading", t.o.Val("status") == "loading",
			"pinned", jsonx.Truthy(t.o.Val("pinned")),
			"agent", false,
		))
	}
	key := jsonx.MarshalString([]any{tabs, cur})
	if key != v.tabsKey {
		v.tabsKey = key
		v.send("type", "tabs", "tabs", tabs, "activeId", jsNumString(cur))
	}
	for id := range s.opening {
		if !open[id] {
			delete(s.opening, id)
		}
	}
	for _, t := range all {
		if t.id != cur {
			continue
		}
		u := shownURL(str(t.o, "url"))
		if u != "" {
			delete(s.opening, v.tab)
		}
		v.sendPage(pageState{url: u, title: str(t.o, "title"), loading: t.o.Val("status") == "loading"})
		return true
	}
	return false
}

func (v *viewer) bind(id int64) error {
	s := v.s
	s.mu.Lock()
	v.unbind()
	v.tab = id
	v.viewportW, v.viewportH = 0, 0
	v.pending = nil
	v.extentY = -1
	if _, ok := v.scrolls.nextIdleAt(); v.scrolls.applied != 0 || ok {
		v.scrolls.reset()
		v.send("type", "scrolled", "id", v.scrolls.applied)
	}
	v.taggedW, v.taggedH = 0, 0
	// The last tab's frames still on their way are acknowledged as they arrive; none are waited for.
	v.unacked = nil
	v.unackedBytes = 0
	v.page = pageState{}
	if !s.Relay.Connected() {
		v.send("type", "status", "bound", false, "error", "Chrome Relay is not connected")
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	alive := v.refresh()
	s.mu.Lock()
	if v.closed || v.tab != id {
		s.mu.Unlock()
		return nil
	}
	if !alive {
		v.send("type", "status", "bound", false, "error", "The tab was closed")
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	// Sized before the cast starts, so the first frame is already the viewer's shape.
	_ = v.applySize(id)
	s.mu.Lock()
	if v.closed || v.tab != id {
		s.mu.Unlock()
		return nil
	}
	v.unsub = s.subscribeCast(v, id, func(f frame) {
		v.lastCastAt = s.ms()
		v.onFrame(v.tag(f))
	}, v.fail)
	if v.audio {
		v.unsubAudio = s.subscribeAudio(v, id, v.onAudio)
	}
	v.send("type", "status", "bound", true, "url", v.page.url, "title", v.page.title, "loading", v.page.loading)
	s.mu.Unlock()
	v.readExtent()
	return nil
}

func (v *viewer) onNavigated(params any, from float64, hasTab bool) {
	s := v.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if !hasTab || from != float64(v.tab) {
		return
	}
	p, _ := jsonx.AsObject(params)
	var fr *jsonx.Object
	if p != nil {
		fr, _ = jsonx.AsObject(p.Val("frame"))
	}
	if fr != nil && jsonx.Truthy(fr.Val("parentId")) {
		return
	}
	v.pendingURL = nil
	delete(s.opening, v.tab)
	u := v.page.url
	if fr != nil && jsonx.Truthy(fr.Val("url")) {
		u = jsonx.ToString(fr.Val("url"))
	}
	v.sendPage(pageState{url: u, title: v.page.title, loading: true})
}

func (v *viewer) onLoaded(_ any, from float64, hasTab bool) {
	s := v.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if !hasTab || from != float64(v.tab) {
		return
	}
	v.pendingURL = nil
	go v.refresh()
}

// poll is the 1.5 s re-read of the strip and the page.
func (v *viewer) poll() {
	t := time.NewTicker(v.s.T.Poll)
	defer t.Stop()
	for {
		select {
		case <-v.stopPoll:
			return
		case <-t.C:
		}
		if !v.s.Relay.Connected() {
			continue
		}
		go func() {
			alive := v.refresh()
			s := v.s
			s.mu.Lock()
			if !alive && v.unsub != nil {
				v.unbind()
				v.send("type", "status", "bound", false, "error", "The tab was closed")
				s.mu.Unlock()
				return
			}
			s.mu.Unlock()
			v.readExtent()
		}()
	}
}

// ---- input -----------------------------------------------------------------

// cdp sends to the tab being viewed.
func (v *viewer) cdp(method string, params *jsonx.Object) (any, error) {
	v.s.mu.Lock()
	id := v.tab
	v.s.mu.Unlock()
	return v.s.cdp(id, method, params)
}

// repaintAfterInput (s.mu held): after input, a picture of the tab when the
// screencast brought none; Chrome stops painting a tab whose window is
// behind others or on a sleeping display.
func (v *viewer) repaintAfterInput() {
	if v.repaintTimer != nil || v.repainting {
		return
	}
	s := v.s
	since := s.ms()
	s.after(s.T.RepaintAfter, &v.repaintTimer, func() {
		if v.closed || v.unsub == nil || v.lastCastAt >= since {
			return
		}
		id := v.tab
		v.repainting = true
		go func() {
			got := make(chan *frame, 1)
			go func() {
				// The tab may have been put behind another in its window since:
				// Chrome paints only the one in front.
				_, _ = s.cdp(id, "Page.bringToFront", nil)
				got <- s.stillFrame(id)
			}()
			var f *frame
			select {
			case f = <-got:
			case <-time.After(s.T.InputStall):
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if f != nil && !v.closed && v.tab == id && v.lastCastAt < since {
				v.onFrame(v.tag(*f))
			}
			v.repainting = false
		}()
	})
}

func (v *viewer) click(x, y float64, count int) error {
	if _, err := v.cdp("Input.dispatchMouseEvent", obj("type", "mouseMoved", "x", x, "y", y)); err != nil {
		return err
	}
	for n := 1; n <= count; n++ {
		if _, err := v.cdp("Input.dispatchMouseEvent", obj("type", "mousePressed", "x", x, "y", y, "button", "left", "buttons", 1.0, "clickCount", float64(n))); err != nil {
			return err
		}
		if _, err := v.cdp("Input.dispatchMouseEvent", obj("type", "mouseReleased", "x", x, "y", y, "button", "left", "buttons", 0.0, "clickCount", float64(n))); err != nil {
			return err
		}
	}
	return nil
}

func (v *viewer) historyStep(by float64) error {
	hv, err := v.cdp("Page.getNavigationHistory", nil)
	if err != nil {
		return err
	}
	h, _ := jsonx.AsObject(hv)
	if h == nil {
		return nil
	}
	entries, _ := h.Val("entries").([]any)
	i := jsNum(h.Val("currentIndex")) + by
	if i < 0 || i != math.Trunc(i) || int(i) >= len(entries) {
		return nil
	}
	e := entries[int(i)]
	if !jsonx.Truthy(e) {
		return nil
	}
	p := jsonx.NewObject() // { entryId: entry.id }, undefined left out
	if eo, ok := jsonx.AsObject(e); ok {
		if id, ok := eo.Get("id"); ok {
			p.Set("entryId", id)
		}
	}
	_, err = v.cdp("Page.navigateToHistoryEntry", p)
	return err
}

func (v *viewer) handle(j *job) error {
	msg := j.msg
	s := v.s
	switch j.typ {
	case "tap":
		return v.click(jsNum(msg.Val("x")), jsNum(msg.Val("y")), 1)
	case "double_tap":
		return v.click(jsNum(msg.Val("x")), jsNum(msg.Val("y")), 2)
	case "scroll":
		s.mu.Lock()
		p := obj("type", "mouseWheel", "x", jsNum(msg.Val("x")), "y", jsNum(msg.Val("y")), "deltaX", jsNum(msg.Val("dx")), "deltaY", jsNum(msg.Val("dy")))
		s.mu.Unlock()
		_, err := v.cdp("Input.dispatchMouseEvent", p)
		return err
	case "text":
		if t, ok := msg.Val("text").(string); ok && t != "" {
			_, err := v.cdp("Input.insertText", obj("text", t))
			return err
		}
		return nil
	case "key":
		k, ok := msg.Val("key").(string)
		if !ok || k == "" {
			return nil
		}
		ch := chordOf(k)
		info := keyInfo(ch.key)
		base := []any{"key", info.key, "code", info.code, "windowsVirtualKeyCode", float64(info.vk), "nativeVirtualKeyCode", float64(info.vk), "modifiers", float64(ch.modifiers)}
		// A chord types nothing: ⌘A selects, it does not insert an "a".
		text := info.text
		if ch.modifiers&^modShift != 0 {
			text = ""
		}
		typ := "rawKeyDown"
		if text != "" {
			typ = "keyDown"
		}
		down := append([]any{"type", typ}, base...)
		if text != "" {
			down = append(down, "text", text)
		}
		if len(ch.commands) > 0 {
			cmds := make([]any, len(ch.commands))
			for i, c := range ch.commands {
				cmds[i] = c
			}
			down = append(down, "commands", cmds)
		}
		if _, err := v.cdp("Input.dispatchKeyEvent", obj(down...)); err != nil {
			return err
		}
		_, err := v.cdp("Input.dispatchKeyEvent", obj(append([]any{"type", "keyUp"}, base...)...))
		return err
	case "navigate":
		raw, ok := msg.Val("url").(string)
		if !ok {
			return nil
		}
		u := resolveTypedAddress(raw)
		s.mu.Lock()
		v.pendingURL = &u
		v.send("type", "page", "url", u, "title", "", "loading", true)
		s.mu.Unlock()
		if _, err := v.cdp("Page.navigate", obj("url", u)); err != nil {
			s.mu.Lock()
			v.pendingURL = nil
			s.mu.Unlock()
			return err
		}
		return nil
	case "back":
		return v.historyStep(-1)
	case "forward":
		return v.historyStep(1)
	case "reload":
		_, err := v.cdp("Page.reload", nil)
		return err
	case "tab":
		idf := jsNumber(msg, "id")
		action := msg.Val("action")
		if action == "view" && isSafeInteger(idf) {
			return v.bind(int64(idf))
		}
		if action == "close" && isSafeInteger(idf) {
			id := int64(idf)
			s.mu.Lock()
			s.dropRemote(id)
			s.mu.Unlock()
			_, _ = s.cdp(id, "Page.close", nil)
			s.mu.Lock()
			viewing := id == v.tab
			var next int64
			has := len(s.remote) > 0
			if has {
				next = s.remote[len(s.remote)-1]
			}
			s.mu.Unlock()
			if viewing {
				if has {
					if err := v.bind(next); err != nil {
						return err
					}
				} else {
					s.mu.Lock()
					v.unbind()
					v.send("type", "status", "bound", false)
					s.mu.Unlock()
				}
			}
			v.refresh()
			return nil
		}
		if action == "new" {
			u := "about:blank"
			if raw, ok := msg.Val("url").(string); ok && jsonx.TrimJS(raw) != "" {
				u = resolveTypedAddress(raw)
			}
			id, err := s.Open(u)
			if err != nil {
				return err
			}
			return v.bind(id)
		}
		return nil
	case "view_size":
		next := viewSizeOf(msg)
		if next == nil {
			return nil
		}
		s.mu.Lock()
		same := v.size != nil && s.sizedBy[v.tab] == v && *next == *v.size
		v.size = next
		if same || v.unsub == nil {
			s.mu.Unlock()
			return nil
		}
		id := v.tab
		s.mu.Unlock()
		if err := v.applySize(id); err != nil {
			return err
		}
		s.mu.Lock()
		id = v.tab
		s.mu.Unlock()
		s.sendResized(id, *next)
		return nil
	case "rtc_start":
		s.mu.Lock()
		v.send("type", "rtc", "state", "unavailable")
		s.mu.Unlock()
		return nil
	}
	return nil
}

// onMessage is ws.on('message').
func (v *viewer) onMessage(data []byte) {
	val, err := jsonx.Parse([]byte(jsonx.DecodeUTF8(data)))
	if err != nil {
		return
	}
	s := v.s
	var msg *jsonx.Object
	switch m := val.(type) {
	case *jsonx.Object:
		msg = m
	case []any:
	default:
		return
	}
	typ := ""
	if msg != nil {
		typ, _ = msg.Val("type").(string)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Not queued behind input: the next frame should not wait for a slow CDP call.
	if typ == "frame_ack" {
		seq := jsNumber(msg, "seq")
		if math.IsNaN(seq) {
			seq = 0
		}
		v.onAck(seq)
		return
	}
	var own *job
	if typ == "scroll" {
		// A finger sends a scroll every frame it moves; the ones that arrive
		// while one waits are added to it: one wheel event for all of them.
		id := jsNum(msg.Val("id"))
		if w := v.waitingScroll; w != nil {
			w.msg.Set("dx", jsNum(w.msg.Val("dx"))+jsNum(msg.Val("dx")))
			w.msg.Set("dy", jsNum(w.msg.Val("dy"))+jsNum(msg.Val("dy")))
			w.msg.Set("x", msg.Val("x"))
			w.msg.Set("y", msg.Val("y"))
			if w.entry != nil && id > 0 {
				v.scrolls.merge(w.entry, id, jsNum(msg.Val("dy")))
			} else if id > 0 {
				w.entry = v.scrolls.add(id, jsNum(msg.Val("dy")))
			}
			return
		}
		cp := jsonx.NewObject()
		for _, k := range msg.Keys() {
			cp.Set(k, msg.Val(k))
		}
		own = &job{msg: cp, typ: typ}
		if id > 0 {
			own.entry = v.scrolls.add(id, jsNum(msg.Val("dy")))
		}
		v.waitingScroll = own
	} else {
		v.waitingScroll = nil
		own = &job{msg: msg, typ: typ}
	}
	// One at a time, in the order sent: a tap is several CDP calls, and the
	// Enter typed after it must not reach the page before them.
	v.jobs = append(v.jobs, own)
	v.wake.Signal()
}

// worker runs the queued messages one at a time (the queue promise chain),
// to the end of the queue once the socket has closed.
func (v *viewer) worker() {
	s := v.s
	defer close(v.workerFinished)
	for {
		s.mu.Lock()
		for len(v.jobs) == 0 && !v.closed {
			v.wake.Wait()
		}
		if len(v.jobs) == 0 {
			s.mu.Unlock()
			return
		}
		own := v.jobs[0]
		v.jobs = v.jobs[1:]
		if own == v.waitingScroll {
			v.waitingScroll = nil
		}
		if own.entry != nil {
			v.scrolls.markSent(own.entry)
		}
		s.mu.Unlock()

		input := inputTypes[own.typ]
		var err error
		if own.msg != nil {
			err = v.settled(own, input)
		}

		s.mu.Lock()
		if own.entry != nil {
			v.scrolls.markDone(own.entry, s.ms())
			v.watchIdle()
			v.readExtentSoon()
		}
		if input {
			v.repaintAfterInput()
		}
		if err != nil {
			v.fail(err)
		}
		s.mu.Unlock()
	}
}

// settled is handle(own), let go of after INPUT_STALL_MS when it is input:
// the next tap or scroll must not wait for it forever.
func (v *viewer) settled(own *job, input bool) error {
	if !input {
		return v.handle(own)
	}
	done := make(chan error, 1)
	go func() { done <- v.handle(own) }()
	t := time.NewTimer(v.s.T.InputStall)
	defer t.Stop()
	select {
	case err := <-done:
		return err
	case <-t.C:
		return nil
	}
}
