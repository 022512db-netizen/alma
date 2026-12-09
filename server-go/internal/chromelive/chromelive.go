// Package chromelive is the Remote Browser (electron/chrome-live.ts,
// chrome-live-scroll.ts and chrome-live-audio.ts, G198): a tab of this
// computer's real Chrome, shown and driven from another device over
// /ws/chrome?tab=<chrome tab id>.
//
// The Chrome Relay extension gives the server CDP on any tab
// (chromerelay.Hub, whose socket Go owns since B37). This socket runs a Page
// screencast on one tab and turns the viewer's taps, scrolls and typing into
// CDP input on it. The wire is /ws/iab's:
//
//	mac -> viewer : {type:'status', bound, url?, title?, loading?, error?}
//	                {type:'page', url, title, loading}
//	                {type:'frame', data, width, height, seq, scrolled, sy?}
//	                {type:'scrolled', id}
//	                {type:'extent', maxY}
//	                {type:'viewport', width, height}
//	                {type:'tabs', tabs:[{id, url, title, loading, pinned, agent}], activeId}
//	                {type:'error', message}
//	                {type:'rtc', state:'unavailable'}
//	                {type:'audio', data, rate, channels, codec}  // with audio=1
//	viewer -> mac : tap, double_tap, scroll{x, y, dx, dy, id?}, text, key,
//	                navigate, back, forward, reload, tab{action:view|close|new},
//	                frame_ack{seq}, view_size{width, height, scale}
//
// While Node's chromeRelayManager mirrored a Go-owned socket it never heard
// the extension's cdp_event frames, so in Node the screencast brought no
// frames at all (only the still picture after 1.2 s) and a page's
// navigations were seen only by the 1.5 s poll. Here the events come from
// the hub itself.
//
// Kill switch ALMA_NODE_CHROME_LIVE=1: the socket stays Node's.
package chromelive

import (
	"errors"
	"math"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Path is the socket's path.
const Path = "/ws/chrome"

// Relay is what this needs of chromerelay.Hub (a fake in tests).
type Relay interface {
	Connected() bool
	Request(method string, params *jsonx.Object) (any, error)
	OnCDPEvent(method string, fn func(params any, tab float64, hasTab bool)) (off func())
}

// Timing is chrome-live.ts's timings; zero fields take the defaults.
type Timing struct {
	MinFrame     time.Duration // MIN_FRAME_INTERVAL_MS
	Poll         time.Duration // POLL_MS
	StillAfter   time.Duration // STILL_AFTER_MS
	AckStall     time.Duration // ACK_STALL_MS
	InputStall   time.Duration // INPUT_STALL_MS
	RepaintAfter time.Duration // REPAINT_AFTER_MS
	ExtentSettle time.Duration // readExtentSoon's 300 ms
}

func (t Timing) withDefaults() Timing {
	def := func(d *time.Duration, v time.Duration) {
		if *d == 0 {
			*d = v
		}
	}
	def(&t.MinFrame, 40*time.Millisecond)
	def(&t.Poll, 1500*time.Millisecond)
	def(&t.StillAfter, 1200*time.Millisecond)
	def(&t.AckStall, 5*time.Second)
	def(&t.InputStall, 1500*time.Millisecond)
	def(&t.RepaintAfter, 400*time.Millisecond)
	def(&t.ExtentSettle, 300*time.Millisecond)
	return t
}

const (
	maxBufferedBytes = 1_500_000
	ackWindowFrames  = 3
	ackWindowBytes   = 400_000
	audioRate        = 24_000
	audioChannels    = 2
	audioCodec       = "ima-adpcm"
	audioBinding     = "__almaAudioOut"
)

// screencast is SCREENCAST.
func screencast() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("format", "jpeg")
	o.Set("quality", 60.0)
	o.Set("maxWidth", 1600.0)
	o.Set("maxHeight", 1600.0)
	o.Set("everyNthFrame", 1.0)
	return o
}

// Service holds what every viewer shares: the tabs opened for remote
// viewing, one screencast and one sound capture per tab, and which viewer a
// tab is laid out for.
type Service struct {
	Relay Relay
	T     Timing
	// Now is Date.now (tests replace it).
	Now func() time.Time

	once sync.Once
	mu   sync.Mutex
	// remote is remoteTabs, in the order added (a Set's).
	remote  []int64
	opening map[int64]string // openingUrls
	casts   map[int64]*cast
	audio   map[int64]*audioCast
	sizedBy map[int64]*viewer
	phones  map[*client]bool
}

func (s *Service) init() {
	s.once.Do(func() {
		s.T = s.T.withDefaults()
		if s.Now == nil {
			s.Now = time.Now
		}
		s.opening = map[int64]string{}
		s.casts = map[int64]*cast{}
		s.audio = map[int64]*audioCast{}
		s.sizedBy = map[int64]*viewer{}
		s.phones = map[*client]bool{}
	})
}

func (s *Service) ms() int64 { return s.Now().UnixMilli() }

// ---- the remote tabs (s.mu held) -------------------------------------------

func (s *Service) addRemote(id int64) {
	for _, t := range s.remote {
		if t == id {
			return
		}
	}
	s.remote = append(s.remote, id)
}

func (s *Service) dropRemote(id int64) {
	for i, t := range s.remote {
		if t == id {
			s.remote = append(s.remote[:i:i], s.remote[i+1:]...)
			return
		}
	}
}

func (s *Service) isRemote(id int64) bool {
	for _, t := range s.remote {
		if t == id {
			return true
		}
	}
	return false
}

// RememberTab is rememberRemoteTab: a tab shown in the viewers' strip.
func (s *Service) RememberTab(id int64) {
	s.init()
	s.mu.Lock()
	s.addRemote(id)
	s.mu.Unlock()
}

// ---- CDP -------------------------------------------------------------------

// cdp is relay.sendCDP(tab, method, params).
func (s *Service) cdp(tab int64, method string, params *jsonx.Object) (any, error) {
	if params == nil {
		params = jsonx.NewObject()
	}
	p := jsonx.NewObject()
	p.Set("tabId", float64(tab))
	p.Set("method", method)
	p.Set("params", params)
	return s.Relay.Request("cdp.send", p)
}

// obj builds a params object from key, value pairs.
func obj(kv ...any) *jsonx.Object {
	o := jsonx.NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

// Open is openChromeTab: url in a new tab of this computer's Chrome, for a
// viewer elsewhere (herdr's open-url too).
func (s *Service) Open(url string) (int64, error) {
	s.init()
	r, err := s.Relay.Request("tabs.create", obj("url", url, "active", true))
	if err != nil {
		return 0, err
	}
	o, _ := jsonx.AsObject(r)
	var id float64
	ok := false
	if o != nil {
		id, ok = o.Val("id").(float64)
	}
	if !ok {
		return 0, errors.New("Chrome did not open a tab")
	}
	tab := int64(id)
	s.mu.Lock()
	s.addRemote(tab)
	if url != "about:blank" {
		s.opening[tab] = url
	}
	s.mu.Unlock()
	return tab, nil
}

// ---- frames ----------------------------------------------------------------

// frame is ChromeFrame.
type frame struct {
	data          string
	width, height int
	sy, scale     *float64
}

// jsRound is Math.round.
func jsRound(x float64) float64 { return math.Floor(x + 0.5) }

// num is a number field as it is, absent or not a number: nil.
func num(o *jsonx.Object, k string) *float64 {
	if o == nil {
		return nil
	}
	if f, ok := o.Val(k).(float64); ok {
		return &f
	}
	return nil
}

// orZero is Math.round's argument `x || 0` for a number field; a value
// that is no number counts as none.
func orZero(o *jsonx.Object, k string) float64 {
	if o == nil {
		return 0
	}
	v := o.Val(k)
	if !jsonx.Truthy(v) {
		return 0
	}
	if f := jsonx.ToNumber(v); !math.IsNaN(f) && !math.IsInf(f, 0) {
		return f
	}
	return 0
}

// cast is one screencast per tab, shared by everyone watching it: a second
// startScreencast would steal the first's, and stopping it for one viewer
// would freeze the others.
type cast struct {
	subs []castSub
	last *frame
	stop func() // s.mu held
}

type castSub struct {
	v  *viewer
	fn func(frame) // s.mu held
}

// deliver hands f to c's watchers (s.mu held).
func (c *cast) deliver(f frame) {
	for _, sub := range append([]castSub(nil), c.subs...) {
		sub.fn(f)
	}
}

// subscribeCast is subscribeCast (s.mu held): the returned stop is too.
func (s *Service) subscribeCast(v *viewer, tab int64, onFrame func(frame), onError func(error)) func() {
	c := s.casts[tab]
	if c == nil {
		c = &cast{}
		ft := float64(tab)
		off := s.Relay.OnCDPEvent("Page.screencastFrame", func(params any, from float64, hasTab bool) {
			p, ok := jsonx.AsObject(params)
			if !hasTab || from != ft || !ok {
				return
			}
			ack := jsonx.NewObject()
			if id, ok := p.Get("sessionId"); ok {
				ack.Set("sessionId", id)
			}
			go func() { _, _ = s.cdp(tab, "Page.screencastFrameAck", ack) }()
			m, _ := jsonx.AsObject(p.Val("metadata"))
			f := frame{
				width:  int(jsRound(orZero(m, "deviceWidth"))),
				height: int(jsRound(orZero(m, "deviceHeight"))),
				sy:     num(m, "scrollOffsetY"),
				scale:  num(m, "pageScaleFactor"),
			}
			if d := p.Val("data"); jsonx.Truthy(d) {
				f.data = jsonx.ToString(d)
			}
			if f.data == "" || f.width <= 0 || f.height <= 0 {
				return
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			c.last = &f
			c.deliver(f)
		})
		// A tab Chrome is not painting sends no screencast frames at all; one
		// screenshot shows where it is until it paints again.
		still := time.AfterFunc(s.T.StillAfter, func() {
			s.mu.Lock()
			if c.last != nil || s.casts[tab] != c {
				s.mu.Unlock()
				return
			}
			s.mu.Unlock()
			f := s.stillFrame(tab)
			s.mu.Lock()
			defer s.mu.Unlock()
			if f != nil && c.last == nil {
				c.last = f
				c.deliver(*f)
			}
		})
		c.stop = func() {
			still.Stop()
			off()
			go func() { _, _ = s.cdp(tab, "Page.stopScreencast", nil) }()
		}
		s.casts[tab] = c
		go func() {
			_, _ = s.cdp(tab, "Page.enable", nil)
			// Chrome paints only the visible tab of a window.
			_, _ = s.cdp(tab, "Page.bringToFront", nil)
			if _, err := s.cdp(tab, "Page.startScreencast", screencast()); err != nil {
				s.mu.Lock()
				defer s.mu.Unlock()
				onError(err)
			}
		}()
	} else if c.last != nil {
		onFrame(*c.last)
	}
	c.subs = append(c.subs, castSub{v, onFrame})
	return func() {
		for i, sub := range c.subs {
			if sub.v == v {
				c.subs = append(c.subs[:i:i], c.subs[i+1:]...)
				break
			}
		}
		if len(c.subs) == 0 && s.casts[tab] == c {
			delete(s.casts, tab)
			c.stop()
		}
	}
}

// stillFrame is a picture of the tab as it is (nil: none).
func (s *Service) stillFrame(tab int64) *frame {
	mv, err := s.cdp(tab, "Page.getLayoutMetrics", nil)
	if err != nil {
		return nil
	}
	m, _ := jsonx.AsObject(mv)
	var vp *jsonx.Object
	for _, k := range []string{"cssVisualViewport", "cssLayoutViewport", "layoutViewport"} {
		if m == nil {
			break
		}
		if v := m.Val(k); jsonx.Truthy(v) {
			vp, _ = jsonx.AsObject(v)
			break
		}
	}
	shotV, err := s.cdp(tab, "Page.captureScreenshot", obj("format", "jpeg", "quality", 60.0))
	if err != nil {
		return nil
	}
	shot, _ := jsonx.AsObject(shotV)
	f := frame{
		width:  int(jsRound(orZero(vp, "clientWidth"))),
		height: int(jsRound(orZero(vp, "clientHeight"))),
		sy:     num(vp, "pageY"),
		scale:  num(vp, "scale"),
	}
	if shot == nil || !jsonx.Truthy(shot.Val("data")) || f.width <= 0 || f.height <= 0 {
		return nil
	}
	f.data = jsonx.ToString(shot.Val("data"))
	return &f
}

// viewSize is ViewSize.
type viewSize struct {
	width, height int
	scale         float64
}

// sendResized is a picture of the tab at the size it was just given, to
// everyone watching it: a still page paints nothing after a resize.
func (s *Service) sendResized(tab int64, size viewSize) {
	s.mu.Lock()
	c := s.casts[tab]
	s.mu.Unlock()
	if c == nil {
		return
	}
	shotV, err := s.cdp(tab, "Page.captureScreenshot", obj("format", "jpeg", "quality", 60.0))
	shot, _ := jsonx.AsObject(shotV)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil || shot == nil || !jsonx.Truthy(shot.Val("data")) || s.casts[tab] != c {
		return
	}
	// Its own frame may have come first: then the screencast is painting the new shape already.
	if c.last != nil && c.last.width == size.width && c.last.height == size.height {
		return
	}
	f := frame{data: jsonx.ToString(shot.Val("data")), width: size.width, height: size.height}
	c.last = &f
	c.deliver(f)
}

// viewSizeOf is viewSizeOf: a viewer's view_size, or nil when it is not
// one worth laying a page out at.
func viewSizeOf(msg *jsonx.Object) *viewSize {
	number := func(k string) float64 {
		v, ok := msg.Get(k)
		if !ok {
			return math.NaN() // Number(undefined)
		}
		return jsonx.ToNumber(v)
	}
	w := jsRound(number("width"))
	h := jsRound(number("height"))
	scale := number("scale")
	if !(w >= 240 && w <= 2400 && h >= 240 && h <= 2400) {
		return nil
	}
	sc := 2.0
	if !math.IsNaN(scale) && !math.IsInf(scale, 0) {
		sc = math.Min(math.Max(scale, 1), 3)
	}
	return &viewSize{width: int(w), height: int(h), scale: sc}
}

// ---- sound -----------------------------------------------------------------

// audioCast is one capture per tab, shared by everyone listening to it.
type audioCast struct {
	subs []audioSub
	stop func() // s.mu held
}

type audioSub struct {
	v  *viewer
	fn func(chunk string) // s.mu held
}

// subscribeAudio is chrome-live-audio.ts subscribeAudio (s.mu held, the
// returned stop too): the tab's sound, base64 ADPCM chunks.
func (s *Service) subscribeAudio(v *viewer, tab int64, onChunk func(string)) func() {
	c := s.audio[tab]
	if c == nil {
		c = &audioCast{}
		ft := float64(tab)
		var scriptID string
		stopped := false
		off := s.Relay.OnCDPEvent("Runtime.bindingCalled", func(params any, from float64, hasTab bool) {
			p, ok := jsonx.AsObject(params)
			if !hasTab || from != ft || !ok || p.Val("name") != audioBinding {
				return
			}
			payload, ok := p.Val("payload").(string)
			if !ok {
				return
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			for _, sub := range append([]audioSub(nil), c.subs...) {
				sub.fn(payload)
			}
		})
		c.stop = func() {
			stopped = true
			off()
			id := scriptID
			go func() {
				_, _ = s.cdp(tab, "Runtime.evaluate", obj("expression", "window.__almaAudio && window.__almaAudio.off()"))
				if id != "" {
					_, _ = s.cdp(tab, "Page.removeScriptToEvaluateOnNewDocument", obj("identifier", id))
				}
				_, _ = s.cdp(tab, "Runtime.removeBinding", obj("name", audioBinding))
			}()
		}
		s.audio[tab] = c
		go func() {
			if _, err := s.cdp(tab, "Runtime.addBinding", obj("name", audioBinding)); err != nil {
				return
			}
			added, err := s.cdp(tab, "Page.addScriptToEvaluateOnNewDocument", obj("source", audioScript))
			if err != nil {
				return
			}
			s.mu.Lock()
			if a, ok := jsonx.AsObject(added); ok {
				if id, ok := a.Val("identifier").(string); ok {
					scriptID = id
					if stopped {
						go func() { _, _ = s.cdp(tab, "Page.removeScriptToEvaluateOnNewDocument", obj("identifier", id)) }()
					}
				}
			}
			done := stopped
			s.mu.Unlock()
			if !done {
				_, _ = s.cdp(tab, "Runtime.evaluate", obj("expression", audioScript))
			}
		}()
	}
	c.subs = append(c.subs, audioSub{v, onChunk})
	return func() {
		for i, sub := range c.subs {
			if sub.v == v {
				c.subs = append(c.subs[:i:i], c.subs[i+1:]...)
				break
			}
		}
		if len(c.subs) == 0 && s.audio[tab] == c {
			delete(s.audio, tab)
			c.stop()
		}
	}
}
