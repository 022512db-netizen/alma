package app

// The phone's live browser over WebRTC (iab-live.ts startRtc/stopRtc) for
// the native app. The server forwards rtc_start with the ICE servers it
// fetched (server-patches/iab-live-host.patch), rtc_answer, rtc_ice and
// rtc_stop to the host; the video is encoded here (herdr/z4_rtcsend.go,
// the OS's H.264 encoder) from the same captures the JPEG path uses, at
// their full device resolution. While the track is connected JPEG frames
// stay home (the viewport still goes out); a disconnected track or a
// stopped session sends the latest picture as a JPEG at once.

import (
	"encoding/base64"
	"encoding/json"
	"image"
	"log"
	"strings"
	"sync"

	"github.com/pion/webrtc/v4"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// z4RtcFallbackIce is iab-live.ts FALLBACK_ICE_SERVERS.
var z4RtcFallbackIce = []any{map[string]any{"urls": "stun:stun.cloudflare.com:3478"}}

type z4Rtc struct {
	mu        sync.Mutex
	sess      *herdr.Z4RTCSend
	gen       int
	connected bool
	last      image.Image // the latest capture (latestFrame)
}

var (
	z4RtcMu  sync.Mutex
	z4RtcAll = map[*k3LiveSess]*z4Rtc{}
)

// z4RtcOf is ss's video state, made on first use and dropped (its session
// closed) when ss ends.
func (ss *k3LiveSess) z4RtcOf() *z4Rtc {
	z4RtcMu.Lock()
	defer z4RtcMu.Unlock()
	r := z4RtcAll[ss]
	if r == nil {
		r = &z4Rtc{}
		z4RtcAll[ss] = r
		go func() {
			<-ss.ctx.Done()
			z4RtcMu.Lock()
			delete(z4RtcAll, ss)
			z4RtcMu.Unlock()
			r.mu.Lock()
			s := r.sess
			r.sess, r.connected = nil, false
			r.gen++
			r.mu.Unlock()
			if s != nil {
				s.Close()
			}
		}()
	}
	return r
}

// z4RtcHandle takes the rtc_* messages (k3LiveSess.handle); false for any
// other.
func (ss *k3LiveSess) z4RtcHandle(typ string, msg map[string]any) bool {
	if !strings.HasPrefix(typ, "rtc_") {
		return false
	}
	r := ss.z4RtcOf()
	r.mu.Lock()
	s := r.sess
	r.mu.Unlock()
	switch typ {
	case "rtc_start":
		ss.z4RtcStart(r, msg["relayOnly"] == true, msg["iceServers"])
	case "rtc_answer":
		if sdp, ok := msg["sdp"].(string); ok && s != nil {
			s.Answer(sdp)
		}
	case "rtc_ice":
		if c, ok := msg["candidate"].(map[string]any); ok && s != nil {
			s.AddICE(c)
		}
	case "rtc_stop":
		ss.z4RtcStop(r, "closed")
	}
	return true
}

// z4RtcStop is stopRtc: drop the peer connection and go back to JPEGs,
// re-sending the latest picture at once.
func (ss *k3LiveSess) z4RtcStop(r *z4Rtc, state string) {
	r.mu.Lock()
	s, was, last := r.sess, r.connected, r.last
	r.sess, r.connected = nil, false
	r.gen++
	r.mu.Unlock()
	if s == nil {
		return
	}
	s.Close()
	ss.send(map[string]any{"type": "rtc", "state": state})
	if was && last != nil {
		ss.z4RtcJPEG(last)
	}
}

// z4RtcJPEG sends img down the JPEG path now (sendFrame(latestFrame)).
func (ss *k3LiveSess) z4RtcJPEG(img image.Image) {
	jp, err := k3LiveJPEG(img)
	if err != nil {
		return
	}
	ss.mu.Lock()
	w, h := ss.vpW, ss.vpH
	if w == 0 {
		b := img.Bounds()
		w, h = float64(b.Dx()), float64(b.Dy())
	}
	ss.seq++
	seq := ss.seq
	ss.mu.Unlock()
	ss.send(map[string]any{"type": "frame", "data": base64.StdEncoding.EncodeToString(jp), "width": w, "height": h, "seq": seq})
}

// z4RtcIceTurn says whether the list has a TURN server.
func z4RtcIceTurn(list []any) bool {
	for _, it := range list {
		m, _ := it.(map[string]any)
		var urls []any
		switch u := m["urls"].(type) {
		case string:
			urls = []any{u}
		case []any:
			urls = u
		}
		for _, u := range urls {
			if s, _ := u.(string); strings.HasPrefix(s, "turn") {
				return true
			}
		}
	}
	return false
}

func (ss *k3LiveSess) z4RtcStart(r *z4Rtc, relayOnly bool, fetched any) {
	ss.z4RtcStop(r, "closed")
	if !herdr.Z4RTCAvailable() {
		ss.send(map[string]any{"type": "rtc", "state": "unavailable"})
		return
	}
	ice := z4RtcFallbackIce
	if l, _ := fetched.([]any); len(l) > 0 {
		ice = l
	}
	if relayOnly && !z4RtcIceTurn(ice) {
		ss.send(map[string]any{"type": "rtc", "state": "failed"})
		ss.send(map[string]any{"type": "error", "message": "No TURN server available for a relay-only connection"})
		return
	}
	r.mu.Lock()
	gen := r.gen
	r.mu.Unlock()
	var s *herdr.Z4RTCSend
	mine := func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.gen == gen && r.sess == s && s != nil
	}
	// The offer and candidates go out in order once the session is in place.
	q := make(chan map[string]any, 256)
	push := func(m map[string]any) {
		select {
		case q <- m:
		default:
		}
	}
	s, err := herdr.Z4NewRTCSendWith(ice, relayOnly, herdr.Z4RTCOptions{Align16: true}, herdr.Z4RTCHandlers{
		Offer: func(sdp string) { push(map[string]any{"type": "rtc_offer", "sdp": sdp, "iceServers": ice}) },
		ICE:   func(c webrtc.ICECandidateInit) { push(map[string]any{"type": "rtc_ice", "candidate": c}) },
		State: func(state string) { ss.z4RtcState(r, s, state) },
		Input: func(text string) {
			var m map[string]any
			if json.Unmarshal([]byte(text), &m) != nil || m == nil {
				return
			}
			if t, _ := m["type"].(string); strings.HasPrefix(t, "rtc_") {
				return
			}
			select {
			case ss.inbox <- json.RawMessage(text):
			default:
			}
		},
		Log: func(m string) { log.Printf("[iab-live] rtc %s (%s)", m, ss.thread) },
	})
	if err != nil {
		ss.send(map[string]any{"type": "rtc", "state": "failed"})
		ss.send(map[string]any{"type": "error", "message": err.Error()})
		return
	}
	r.mu.Lock()
	if r.gen != gen || ss.ctx.Err() != nil {
		r.mu.Unlock()
		s.Close()
		return
	}
	r.sess = s
	last := r.last
	r.mu.Unlock()
	go func() {
		for {
			select {
			case <-ss.ctx.Done():
				return
			case m := <-q:
				if !mine() {
					return
				}
				ss.send(m)
			}
		}
	}()
	if last != nil {
		s.Frame(last)
	}
	// The next capture goes to the encoder even when the page is still.
	ss.mu.Lock()
	ss.lastPNG, ss.idle, ss.skip = nil, 0, 0
	ss.mu.Unlock()
}

// z4RtcState is the session's onState.
func (ss *k3LiveSess) z4RtcState(r *z4Rtc, s *herdr.Z4RTCSend, state string) {
	r.mu.Lock()
	if r.sess != s || s == nil {
		r.mu.Unlock()
		return
	}
	log.Printf("[iab-live] rtc %s (%s)", state, ss.thread)
	switch state {
	case "connected":
		r.connected = true
		last := r.last
		r.mu.Unlock()
		ss.send(map[string]any{"type": "rtc", "state": state})
		// Static pages paint nothing new: the encoder already holds the
		// latest picture and sends it as a key frame on connect.
		if last != nil {
			s.Frame(last)
		}
		return
	case "failed", "closed":
		r.mu.Unlock()
		ss.z4RtcStop(r, state)
		return
	}
	// connecting / disconnected: keep the session, but a disconnected
	// track shows nothing, so JPEGs take over.
	r.connected = false
	last := r.last
	r.mu.Unlock()
	ss.send(map[string]any{"type": "rtc", "state": state})
	if state == "disconnected" && last != nil {
		ss.z4RtcJPEG(last)
	}
}

// z4RtcForget drops the page before's picture from the video session when
// the phone turns to another page (k3LiveSess.sync): its refine passes and
// key frames kept the old page coming down the track after the switch,
// and the phone's new video surface took one of them for the new page's
// first frame (Discord: EC).
func (ss *k3LiveSess) z4RtcForget() {
	z4RtcMu.Lock()
	r := z4RtcAll[ss]
	z4RtcMu.Unlock()
	if r == nil {
		return
	}
	r.mu.Lock()
	r.last = nil
	s := r.sess
	r.mu.Unlock()
	if s != nil {
		s.Forget()
	}
}

// z4RtcFrame hands a new capture to the video session (k3LiveSess.frame,
// after decoding); true when the track carries it and no JPEG should go.
func (ss *k3LiveSess) z4RtcFrame(img image.Image) bool {
	z4RtcMu.Lock()
	r := z4RtcAll[ss]
	z4RtcMu.Unlock()
	if r == nil {
		return false
	}
	r.mu.Lock()
	r.last = img
	s, on := r.sess, r.connected
	r.mu.Unlock()
	if s != nil {
		s.Frame(img)
	}
	return on
}
