package simulators

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G199: simulator-live.ts attachSimulatorLiveSocket on Go: the phone's
// Simulator screen (/ws/simulator/<udid>) for an iOS simulator, its
// pictures as JPEG frames on the socket or as video through the native
// app's WebRTC bridge. Android emulators (android:<avd>) stay Node's.

// LivePrefix is the socket's path prefix.
const LivePrefix = "/ws/simulator/"

const (
	jpegMaxEdge   = 1400
	jpegQuality   = 0.7
	maxFPS        = 60
	textMaxChars  = 64 * 1024
	usageV        = 25
	usageLeftGUI  = 227
	maxBuffered   = 1_500_000
	jpegRTCQ      = 0.85
	videoMaxRate  = 8_000_000
	videoStart    = 3_000_000
	videoMinRate  = 500_000
	flushRetry    = 30 * time.Millisecond
	liveReadLimit = 16 << 20
)

// fallbackIce is FALLBACK_ICE_SERVERS.
func fallbackIce() []any {
	o := jsonx.NewObject()
	o.Set("urls", "stun:stun.cloudflare.com:3478")
	return []any{o}
}

// RTCOptions is what the socket asks of the bridge (createSession).
type RTCOptions struct {
	IceServers                           []any
	RelayOnly                            bool
	Width, Height                        int
	MaxBitrate, StartBitrate, MinBitrate int
}

// RTCEvents is RtcSessionHandlers.
type RTCEvents struct {
	Offer func(sdp string)
	Ice   func(candidate any)
	State func(state string)
	Input func(msg string)
	Stats func(live *jsonx.Object)
}

// RTCSession is RtcSession.
type RTCSession interface {
	SendFrame(data string, width, height int)
	Answer(sdp string)
	AddIce(candidate any)
	Close()
}

// RTC is iabRtcBridge (the native app's, in iabhost).
type RTC interface {
	Available() bool
	IceServers() []any
	Create(opts RTCOptions, ev RTCEvents) (RTCSession, error)
}

// Live serves the sockets.
type Live struct {
	RTC RTC
	// SimTool is resolveSimTool(): the helper's binary, "" when there is none.
	SimTool func() string
	Logf    func(format string, args ...any)
	// After is setTimeout (tests swap it).
	After func(d time.Duration, fn func()) func()

	mu     sync.Mutex
	phones map[*client]bool
}

func (l *Live) logf(format string, args ...any) {
	if l.Logf != nil {
		l.Logf(format, args...)
	}
}

func (l *Live) after(d time.Duration, fn func()) func() {
	if l.After != nil {
		return l.After(d, fn)
	}
	t := time.AfterFunc(d, fn)
	return func() { t.Stop() }
}

// Owns reports a socket Go serves: an iOS simulator's or an Android
// emulator's (path already decoded).
func Owns(id string) bool {
	return simulatorID.MatchString(id)
}

// IsAndroid reports an Android emulator's id.
func IsAndroid(id string) bool { return strings.HasPrefix(id, "android:") }

// ServeHTTP is the upgrade and attachSimulatorLiveSocket.
func (l *Live) ServeHTTP(w http.ResponseWriter, r *http.Request, id string, revoked, phone bool) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	conn.SetReadLimit(liveReadLimit)
	c := newClient(conn)
	if revoked {
		c.closeAfterQueued(4403, "device_revoked")
		c.wait()
		return
	}
	if phone {
		l.mu.Lock()
		if l.phones == nil {
			l.phones = map[*client]bool{}
		}
		l.phones[c] = true
		l.mu.Unlock()
		defer func() {
			l.mu.Lock()
			delete(l.phones, c)
			l.mu.Unlock()
		}()
	}
	s := l.attach(c, id)
	for {
		_, data, err := conn.Read(context.Background())
		if err != nil {
			break
		}
		v, err := jsonx.Parse([]byte(jsonx.DecodeUTF8(data)))
		if err != nil {
			continue
		}
		if msg, ok := jsonx.AsObject(v); ok {
			s.handleInput(msg)
		}
	}
	c.closeAfterQueued(websocket.StatusNormalClosure, "")
	s.close()
	c.wait()
}

// ClosePhones closes the phones' sockets (a paired phone was removed).
func (l *Live) ClosePhones(code int, reason string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for c := range l.phones {
		c.closeAfterQueued(websocket.StatusCode(code), reason)
	}
}

// timer is a setTimeout's handle.
type timer struct{ stop func() }

// frame is IabFrame.
type frame struct {
	data          string
	width, height int
}

// socket is one attachSimulatorLiveSocket.
type socket struct {
	l      *Live
	c      *client
	id     string
	driver driver

	mu           sync.Mutex
	closed       bool
	seq          int
	name         string
	latest       *frame
	pendingFlush *timer // nil: none
	rtc          RTCSession
	rtcConnected bool
	rtcGen       int
	lastError    string
}

func (l *Live) attach(c *client, id string) *socket {
	s := &socket{l: l, c: c, id: id}
	if IsAndroid(id) {
		s.driver = newAndroidDriver(id, l, s)
	} else {
		s.driver = newIOSDriver(id, l, s)
	}
	s.driver.open(jpegQuality)
	return s
}

func (s *socket) sendLocked(m *jsonx.Object) {
	if s.closed {
		return
	}
	s.c.send(jsonx.Marshal(m))
}

func (s *socket) statusLocked(state string, errMsg *string) {
	m := jsonx.NewObject()
	m.Set("type", "status")
	m.Set("state", state)
	m.Set("udid", s.id)
	m.Set("name", s.name)
	mode := "jpeg"
	if s.rtcConnected {
		mode = "video"
	}
	m.Set("mode", mode)
	if errMsg != nil {
		m.Set("error", *errMsg)
	}
	s.sendLocked(m)
}

func typed(t string) *jsonx.Object {
	m := jsonx.NewObject()
	m.Set("type", t)
	return m
}

func (s *socket) frameMsgLocked() *jsonx.Object {
	s.seq++
	m := typed("frame")
	m.Set("data", s.latest.data)
	m.Set("width", s.latest.width)
	m.Set("height", s.latest.height)
	m.Set("seq", s.seq)
	return m
}

// flushLocked: the newest frame wins; a socket that is behind skips to it.
func (s *socket) flushLocked() {
	s.pendingFlush = nil
	if s.closed || s.latest == nil || s.rtcConnected {
		return
	}
	if s.c.bufferedAmount() > maxBuffered {
		t := &timer{}
		t.stop = s.l.after(flushRetry, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.pendingFlush == t {
				s.flushLocked()
			}
		})
		s.pendingFlush = t
		return
	}
	s.sendLocked(s.frameMsgLocked())
}

// ---- driver events ----

func (s *socket) onFrame(jpeg []byte, width, height int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.latest = &frame{data: base64.StdEncoding.EncodeToString(jpeg), width: width, height: height}
	if s.rtc != nil {
		s.rtc.SendFrame(s.latest.data, width, height)
	}
	if s.pendingFlush == nil {
		s.flushLocked()
	}
}

func (s *socket) onStatus(state string, errMsg *string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if state == "error" && errMsg != nil && *errMsg != "" {
		s.lastError = *errMsg
	}
	s.statusLocked(state, errMsg)
}

func (s *socket) onViewport(width, height, pixelWidth, pixelHeight float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := typed("viewport")
	m.Set("width", width)
	m.Set("height", height)
	m.Set("pixelWidth", pixelWidth)
	m.Set("pixelHeight", pixelHeight)
	s.sendLocked(m)
}

func (s *socket) onName(n string) {
	s.mu.Lock()
	s.name = n
	s.mu.Unlock()
}

func (s *socket) onError(message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if message == s.lastError {
		return
	}
	s.lastError = message
	m := typed("error")
	m.Set("message", message)
	s.sendLocked(m)
}

// ---- input ----

func (s *socket) handleInput(msg *jsonx.Object) {
	switch msg.Val("type") {
	case "frame":
		s.mu.Lock()
		if s.latest != nil {
			s.sendLocked(s.frameMsgLocked())
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		s.driver.requestFrame()
	case "rtc_start":
		go s.startRTC(msg.Val("relayOnly") == true)
	case "rtc_answer":
		if sdp, ok := msg.Val("sdp").(string); ok {
			s.mu.Lock()
			if s.rtc != nil {
				s.rtc.Answer(sdp)
			}
			s.mu.Unlock()
		}
	case "rtc_ice":
		cand := msg.Val("candidate")
		switch cand.(type) {
		case *jsonx.Object, []any:
			s.mu.Lock()
			if s.rtc != nil {
				s.rtc.AddIce(cand)
			}
			s.mu.Unlock()
		}
	case "rtc_stop":
		s.stopRTC("closed")
	default:
		s.driver.input(msg)
	}
}

// ---- WebRTC ----

// stopRTC is stopRtc.
func (s *socket) stopRTC(state string) {
	s.mu.Lock()
	requality := s.stopRTCLocked(state)
	s.mu.Unlock()
	if requality {
		s.driver.setQuality(jpegQuality)
	}
}

// stopRTCLocked answers whether the driver goes back to its JPEG quality
// (the caller does that once the lock is let go).
func (s *socket) stopRTCLocked(state string) bool {
	wasConnected := s.rtcConnected
	session := s.rtc
	s.rtc = nil
	s.rtcConnected = false
	s.rtcGen++
	if session != nil {
		session.Close()
		m := typed("rtc")
		m.Set("state", state)
		s.sendLocked(m)
	}
	if wasConnected && !s.closed {
		s.statusLocked("live", nil)
		s.flushLocked()
		return true
	}
	return false
}

// hasTurn: some ICE server is a TURN one.
func hasTurn(ice []any) bool {
	for _, sv := range ice {
		o, ok := jsonx.AsObject(sv)
		if !ok {
			continue
		}
		var urls []any
		switch u := o.Val("urls").(type) {
		case []any:
			urls = u
		default:
			urls = []any{u}
		}
		for _, u := range urls {
			if str, ok := u.(string); ok && strings.HasPrefix(str, "turn") {
				return true
			}
		}
	}
	return false
}

func (s *socket) rtcStateMsg(state string) *jsonx.Object {
	m := typed("rtc")
	m.Set("state", state)
	return m
}

// startRTC is startRtc.
func (s *socket) startRTC(relayOnly bool) {
	s.stopRTC("closed")
	rtc := s.l.RTC
	if rtc == nil || !rtc.Available() {
		s.mu.Lock()
		s.sendLocked(s.rtcStateMsg("unavailable"))
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	gen := s.rtcGen
	s.mu.Unlock()
	ice := fallbackIce()
	if fetched := rtc.IceServers(); len(fetched) > 0 {
		ice = fetched
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || gen != s.rtcGen {
		return
	}
	if relayOnly && !hasTurn(ice) {
		s.sendLocked(s.rtcStateMsg("failed"))
		m := typed("error")
		m.Set("message", "No TURN server available for a relay-only connection")
		s.sendLocked(m)
		return
	}
	opts := RTCOptions{IceServers: ice, RelayOnly: relayOnly, MaxBitrate: videoMaxRate, StartBitrate: videoStart, MinBitrate: videoMinRate}
	if s.latest != nil {
		opts.Width, opts.Height = s.latest.width, s.latest.height
	}
	var session RTCSession
	// The handlers take s.mu, held until s.rtc is this session: a
	// message about it can not be read as another's.
	session, err := rtc.Create(opts, RTCEvents{
		Offer: func(sdp string) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.rtc == session {
				m := typed("rtc_offer")
				m.Set("sdp", sdp)
				m.Set("iceServers", ice)
				s.sendLocked(m)
			}
		},
		Ice: func(candidate any) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.rtc == session {
				m := typed("rtc_ice")
				m.Set("candidate", candidate)
				s.sendLocked(m)
			}
		},
		Stats: func(live *jsonx.Object) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.rtc == session && s.rtcConnected {
				m := typed("rtc_stats")
				for _, k := range live.Keys() {
					m.Set(k, live.Val(k))
				}
				s.sendLocked(m)
			}
		},
		State: func(state string) { s.onRTCState(session, state) },
		Input: func(text string) {
			v, err := jsonx.Parse([]byte(text))
			if err != nil {
				return
			}
			msg, ok := jsonx.AsObject(v)
			if !ok || strings.HasPrefix(jsonx.ToString(msg.Val("type")), "rtc_") {
				return
			}
			s.handleInput(msg)
		},
	})
	if err != nil {
		s.sendLocked(s.rtcStateMsg("failed"))
		m := typed("error")
		m.Set("message", err.Error())
		s.sendLocked(m)
		return
	}
	s.rtc = session
	if s.latest != nil {
		session.SendFrame(s.latest.data, s.latest.width, s.latest.height)
	}
}

// onRTCState is the session's onState.
func (s *socket) onRTCState(session RTCSession, state string) {
	s.mu.Lock()
	if s.rtc != session || session == nil {
		s.mu.Unlock()
		return
	}
	s.l.logf("[simulator-live] rtc %s", state)
	switch state {
	case "connected":
		s.rtcConnected = true
		s.sendLocked(s.rtcStateMsg(state))
		s.statusLocked("live", nil)
		latest := s.latest
		s.mu.Unlock()
		// The picture now goes through H.264: richer JPEGs cost nothing on the wire.
		s.driver.setQuality(jpegRTCQ)
		if latest != nil {
			session.SendFrame(latest.data, latest.width, latest.height)
		}
		return
	case "failed", "closed":
		requality := s.stopRTCLocked(state)
		s.mu.Unlock()
		if requality {
			s.driver.setQuality(jpegQuality)
		}
		return
	}
	s.rtcConnected = false
	s.sendLocked(s.rtcStateMsg(state))
	if state == "disconnected" {
		s.flushLocked()
	}
	s.mu.Unlock()
}

// close is the socket's close.
func (s *socket) close() {
	s.mu.Lock()
	s.closed = true
	if s.pendingFlush != nil {
		s.pendingFlush.stop()
		s.pendingFlush = nil
	}
	s.stopRTCLocked("closed")
	s.mu.Unlock()
	s.driver.close()
}
