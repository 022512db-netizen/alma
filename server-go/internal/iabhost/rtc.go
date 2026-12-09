package iabhost

import (
	"crypto/rand"
	"encoding/hex"
	"errors"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G199: iab-rtc-bridge.ts on the native app's bridge, for the sessions Go
// makes (the simulator's live view). The host says it can bridge with
// {type:"rtc_bridge", m:{t:"ready"}}; a session is {t:"create", id, …}
// down the host socket, and the bridge answers about it by id. Frames for
// an id Go did not make (Node's sessions) still go up to Node, and so does
// ready, so both can make sessions on the one bridge.

// maxBridgeBufferedBytes is MAX_BRIDGE_BUFFERED_BYTES: frames still queued
// on the host socket past this are stale, newer ones replace them.
const maxBridgeBufferedBytes = 6_000_000

// RTCHandlers is RtcSessionHandlers (what the simulator's socket uses).
// Each runs on the host socket's reader, never under the hub's lock.
type RTCHandlers struct {
	Offer func(sdp string)
	Ice   func(candidate any)
	State func(state string)
	Input func(msg string)
	// Stats is the bridge's live numbers for a connected session.
	Stats func(live *jsonx.Object)
}

// RTCOptions is createSession's options: zero numbers are left out.
type RTCOptions struct {
	IceServers                           []any
	RelayOnly                            bool
	Width, Height                        int
	MaxBitrate, StartBitrate, MinBitrate int
}

// RTCSession is one session on the native app's bridge.
type RTCSession struct {
	h        *Hub
	id       string
	host     *client
	handlers RTCHandlers
	closed   bool // under h.mu
}

// errNoBridge is createSession's "not available".
var errNoBridge = errors.New("WebRTC bridge is not available")

// rtcState is the hub's half of IabRtcBridgeHost (native only: Go has no
// hidden bridge window). Under h.mu.
type rtcState struct {
	host     *client // the host socket once it said ready
	codecs   []string
	motion   bool
	sessions map[string]*RTCSession
}

// rtcReadyLocked is attachNativeHost's {t:"ready"}.
func (h *Hub) rtcReadyLocked(c *client, m *jsonx.Object) []*RTCSession {
	var failed []*RTCSession
	if h.rtc.host != nil && h.rtc.host != c {
		failed = h.rtcDropLocked()
	}
	h.rtc.host = c
	h.rtc.codecs = []string{}
	if list, ok := m.Val("codecs").([]any); ok {
		for _, v := range list {
			if s, ok := v.(string); ok {
				h.rtc.codecs = append(h.rtc.codecs, s)
			}
		}
	}
	h.rtc.motion = m.Val("motion") == true
	return failed
}

// rtcDropLocked takes every Go session off the bridge; the caller tells
// each its state is "failed" once the lock is let go (failSessions).
func (h *Hub) rtcDropLocked() []*RTCSession {
	var out []*RTCSession
	for id, s := range h.rtc.sessions {
		s.closed = true
		delete(h.rtc.sessions, id)
		out = append(out, s)
	}
	return out
}

// rtcHostGone is the host socket's close: the bridge went with it.
func (h *Hub) rtcHostGone(c *client) {
	h.mu.Lock()
	var failed []*RTCSession
	if h.rtc.host == c {
		h.rtc.host = nil
		failed = h.rtcDropLocked()
	}
	h.mu.Unlock()
	failSessions(failed)
}

func failSessions(list []*RTCSession) {
	for _, s := range list {
		if s.handlers.State != nil {
			safeCall(func() { s.handlers.State("failed") })
		}
	}
}

func safeCall(fn func()) {
	defer func() { _ = recover() }()
	fn()
}

// rtcFrame is a bridge → main frame from the host; false when it is not
// about a Go session (Node's, then).
func (h *Hub) rtcFrame(c *client, m *jsonx.Object) bool {
	id, _ := m.Val("id").(string)
	h.mu.Lock()
	s := h.rtc.sessions[id]
	if s == nil || s.host != c || s.closed {
		h.mu.Unlock()
		return false
	}
	h.mu.Unlock()
	hd := s.handlers
	switch m.Val("t") {
	case "log":
		h.cfg.Logf("[iab-rtc] bridge %s: %s", id, jsonx.ToString(m.Val("message")))
	case "stats":
		if live, ok := jsonx.AsObject(m.Val("live")); ok {
			if hd.Stats != nil {
				safeCall(func() { hd.Stats(live) })
			}
		} else {
			h.cfg.Logf("[iab-rtc] session %s: %s", id, jsonx.ToString(m.Val("message")))
		}
	case "offer":
		if sdp, ok := m.Val("sdp").(string); ok && hd.Offer != nil {
			safeCall(func() { hd.Offer(sdp) })
		}
	case "ice":
		if hd.Ice != nil {
			cand := m.Val("candidate")
			safeCall(func() { hd.Ice(cand) })
		}
	case "state":
		if st, ok := m.Val("state").(string); ok && hd.State != nil {
			safeCall(func() { hd.State(st) })
		}
	case "input":
		if msg, ok := m.Val("msg").(string); ok && hd.Input != nil {
			safeCall(func() { hd.Input(msg) })
		}
	}
	return true
}

// RTCAvailable is iabRtcBridge.available headless: the native app's bridge
// is up.
func (h *Hub) RTCAvailable() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rtc.host != nil && h.rtc.host.open()
}

// RTCCodecs is videoCodecs.
func (h *Hub) RTCCodecs() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rtc.host == nil {
		return []string{}
	}
	return append([]string{}, h.rtc.codecs...)
}

// RTCMotion is motion: the bridge opens the unordered 'motion' channel.
func (h *Hub) RTCMotion() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rtc.host != nil && h.rtc.motion
}

// IceServers is fetchTurnIceServers().
func (h *Hub) IceServers() []any { return h.iceServers() }

func newSessionID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// CreateRTC is createSession on the native bridge.
func (h *Hub) CreateRTC(opts RTCOptions, handlers RTCHandlers) (*RTCSession, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	host := h.rtc.host
	if host == nil || !host.open() {
		return nil, errNoBridge
	}
	s := &RTCSession{h: h, id: newSessionID(), host: host, handlers: handlers}
	if h.rtc.sessions == nil {
		h.rtc.sessions = map[string]*RTCSession{}
	}
	h.rtc.sessions[s.id] = s
	m := s.msg("create")
	ice := opts.IceServers
	if ice == nil {
		ice = []any{}
	}
	m.Set("iceServers", ice)
	m.Set("relayOnly", opts.RelayOnly)
	if opts.Width > 0 {
		m.Set("width", opts.Width)
	}
	if opts.Height > 0 {
		m.Set("height", opts.Height)
	}
	m.Set("audio", false)
	for _, kv := range []struct {
		k string
		v int
	}{{"maxBitrate", opts.MaxBitrate}, {"startBitrate", opts.StartBitrate}, {"minBitrate", opts.MinBitrate}} {
		if kv.v > 0 {
			m.Set(kv.k, kv.v)
		}
	}
	postBridge(host, m)
	return s, nil
}

// postBridge is postNative.
func postBridge(c *client, m *jsonx.Object) {
	o := jsonx.NewObject()
	o.Set("type", "rtc_bridge")
	o.Set("m", m)
	c.send(jsonx.Marshal(o))
}

// ID is the session's id on the bridge.
func (s *RTCSession) ID() string { return s.id }

// msg starts a message about this session: t, then id, as the object
// literals in iab-rtc-bridge.ts have them.
func (s *RTCSession) msg(t string) *jsonx.Object {
	m := jsonx.NewObject()
	m.Set("t", t)
	m.Set("id", s.id)
	return m
}

// post sends it while the session is open.
func (s *RTCSession) post(m *jsonx.Object) {
	s.h.mu.Lock()
	defer s.h.mu.Unlock()
	if !s.closed {
		postBridge(s.host, m)
	}
}

// SendFrame is sendFrame: a base64 JPEG for the bridge to encode; dropped
// while the host socket is behind.
func (s *RTCSession) SendFrame(data string, width, height int) {
	if s.host.bufferedAmount() > maxBridgeBufferedBytes {
		return
	}
	m := s.msg("frame")
	m.Set("data", data)
	m.Set("width", width)
	m.Set("height", height)
	s.post(m)
}

// Answer is answer(sdp).
func (s *RTCSession) Answer(sdp string) {
	m := s.msg("answer")
	m.Set("sdp", sdp)
	s.post(m)
}

// AddIce is addIce(candidate).
func (s *RTCSession) AddIce(candidate any) {
	m := s.msg("ice")
	m.Set("candidate", candidate)
	s.post(m)
}

// Close is closeSession: the bridge drops it.
func (s *RTCSession) Close() {
	h := s.h
	h.mu.Lock()
	defer h.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	if h.rtc.sessions[s.id] == s {
		delete(h.rtc.sessions, s.id)
	}
	if h.rtc.host != nil {
		postBridge(h.rtc.host, s.msg("close"))
	}
}
