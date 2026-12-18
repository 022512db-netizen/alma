//go:build !js

package herdr

// A stand-in for a host's side of the WebRTC video, for tests (unit and
// e2e): it answers rtc_start with an H.264 offer and an 'input' data
// channel, as electron/iab-rtc-bridge.ts does, and once connected sends
// keyframes of flat colours made by a tiny encoder (I_PCM macroblocks:
// raw samples, so the colour is exact). Nothing in the app uses it; the
// linker leaves it out of the binary.

import (
	"encoding/json"
	"math/bits"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// RTCFakeVideo is the host's side of one screen's video.
type RTCFakeVideo struct {
	// Send sends a message on the screen's socket.
	Send func(msg map[string]any)
	// W×H keyframes (multiples of 16) alternate between Colors (YCbCr).
	W, H   int
	Colors [][3]byte
	// NoVideo connects but never sends a frame; Fail reports the first
	// connection failed ({type:'rtc', state:'failed'}). FailStart answers
	// that many rtc_starts with StartState (default "failed") before any
	// offer: a host whose encoder or video bridge isn't there yet.
	NoVideo, Fail bool
	FailStart     int
	StartState    string
	// OnError is told what went wrong on this side.
	OnError func(error)

	mu      sync.Mutex
	pc      *webrtc.PeerConnection
	all     []*webrtc.PeerConnection
	channel []map[string]any
}

// RTCFakeRed and RTCFakeBlue are limited-range YCbCr red and blue.
var (
	RTCFakeRed  = [3]byte{81, 90, 240}
	RTCFakeBlue = [3]byte{41, 240, 110}
)

func (v *RTCFakeVideo) fail(err error) {
	if err != nil && v.OnError != nil {
		v.OnError(err)
	}
}

// Handle takes a message from the screen's socket; false for one that is
// not about video.
func (v *RTCFakeVideo) Handle(msg map[string]any) bool {
	v.mu.Lock()
	pc := v.pc
	v.mu.Unlock()
	switch msg["type"] {
	case "rtc_start":
		v.mu.Lock()
		refuse := v.FailStart > 0
		if refuse {
			v.FailStart--
		}
		state := v.StartState
		v.mu.Unlock()
		if refuse {
			if state == "" {
				state = "failed"
			}
			v.Send(map[string]any{"type": "rtc", "state": state})
			return true
		}
		v.offer()
	case "rtc_answer":
		if sdp, _ := msg["sdp"].(string); pc != nil {
			v.fail(pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: sdp}))
		}
	case "rtc_ice":
		if pc != nil {
			b, _ := json.Marshal(msg["candidate"])
			var c webrtc.ICECandidateInit
			if json.Unmarshal(b, &c) == nil {
				_ = pc.AddICECandidate(c)
			}
		}
	case "rtc_stop":
		v.mu.Lock()
		v.pc = nil
		v.mu.Unlock()
		if pc != nil {
			pc.Close()
		}
	default:
		return false
	}
	return true
}

// Input is what came over the data channel.
func (v *RTCFakeVideo) Input() []map[string]any {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]map[string]any(nil), v.channel...)
}

// Close closes every connection made.
func (v *RTCFakeVideo) Close() {
	v.mu.Lock()
	all := v.all
	v.all, v.pc = nil, nil
	v.mu.Unlock()
	for _, pc := range all {
		pc.Close()
	}
}

func (v *RTCFakeVideo) offer() {
	me := &webrtc.MediaEngine{}
	if err := me.RegisterDefaultCodecs(); err != nil {
		v.fail(err)
		return
	}
	pc, err := webrtc.NewAPI(webrtc.WithMediaEngine(me)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		v.fail(err)
		return
	}
	v.mu.Lock()
	if v.pc != nil {
		v.pc.Close()
	}
	v.pc = pc
	v.all = append(v.all, pc)
	v.mu.Unlock()
	track, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{
		MimeType: webrtc.MimeTypeH264, ClockRate: 90000,
		SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
	}, "video", "screen")
	if err == nil {
		_, err = pc.AddTrack(track)
	}
	ordered := true
	var dc *webrtc.DataChannel
	if err == nil {
		dc, err = pc.CreateDataChannel("input", &webrtc.DataChannelInit{Ordered: &ordered})
	}
	if err != nil {
		v.fail(err)
		return
	}
	dc.OnMessage(func(m webrtc.DataChannelMessage) {
		var msg map[string]any
		if json.Unmarshal(m.Data, &msg) == nil {
			v.mu.Lock()
			v.channel = append(v.channel, msg)
			v.mu.Unlock()
		}
	})
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			v.Send(map[string]any{"type": "rtc_ice", "candidate": c.ToJSON()})
		}
	})
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s != webrtc.PeerConnectionStateConnected {
			return
		}
		v.mu.Lock()
		failNow := v.Fail
		v.Fail = false
		v.mu.Unlock()
		if failNow {
			v.Send(map[string]any{"type": "rtc", "state": "failed"})
			return
		}
		if !v.NoVideo {
			go v.stream(pc, track)
		}
	})
	offer, err := pc.CreateOffer(nil)
	if err == nil {
		err = pc.SetLocalDescription(offer)
	}
	if err != nil {
		v.fail(err)
		return
	}
	v.Send(map[string]any{"type": "rtc_offer", "sdp": offer.SDP, "iceServers": []any{map[string]any{"urls": []any{"stun:127.0.0.1:9"}}}})
}

func (v *RTCFakeVideo) stream(pc *webrtc.PeerConnection, track *webrtc.TrackLocalStaticSample) {
	colors := v.Colors
	if len(colors) == 0 {
		colors = [][3]byte{RTCFakeRed, RTCFakeBlue}
	}
	w, h := v.W, v.H
	if w <= 0 || h <= 0 {
		w, h = 64, 48
	}
	for i := 0; pc.ConnectionState() == webrtc.PeerConnectionStateConnected; i++ {
		c := colors[i%len(colors)]
		if track.WriteSample(media.Sample{Data: rtcTestIDR(w, h, c[0], c[1], c[2], uint32(i%2)), Duration: 33 * time.Millisecond}) != nil {
			return
		}
		time.Sleep(33 * time.Millisecond)
	}
}

// MARK: - The encoder

type rtcBits struct {
	out []byte
	cur byte
	n   int
}

func (w *rtcBits) u(nbits int, v uint32) {
	for i := nbits - 1; i >= 0; i-- {
		w.cur = w.cur<<1 | byte(v>>uint(i)&1)
		w.n++
		if w.n == 8 {
			w.out = append(w.out, w.cur)
			w.cur, w.n = 0, 0
		}
	}
}

func (w *rtcBits) ue(v uint32) {
	k := v + 1
	n := bits.Len32(k)
	w.u(n-1, 0)
	w.u(n, k)
}

func (w *rtcBits) se(v int32) {
	if v > 0 {
		w.ue(uint32(2*v - 1))
	} else {
		w.ue(uint32(-2 * v))
	}
}

func (w *rtcBits) align() {
	for w.n != 0 {
		w.u(1, 0)
	}
}

func (w *rtcBits) trailing() []byte {
	w.u(1, 1)
	w.align()
	return w.out
}

// rtcNAL is a NAL unit with its start code, header and emulation
// prevention.
func rtcNAL(header byte, rbsp []byte) []byte {
	out := []byte{0, 0, 0, 1, header}
	zeros := 0
	for _, b := range rbsp {
		if zeros >= 2 && b <= 3 {
			out = append(out, 3)
			zeros = 0
		}
		out = append(out, b)
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

// rtcTestIDR is a w×h keyframe (multiples of 16) of one YCbCr colour,
// with its SPS and PPS, in Annex B.
func rtcTestIDR(w, h int, y, cb, cr byte, idr uint32) []byte {
	var sps rtcBits
	sps.u(8, 66)   // baseline
	sps.u(8, 0xc0) // constraint_set0/1
	sps.u(8, 30)   // level 3.0
	sps.ue(0)      // sps id
	sps.ue(0)      // log2_max_frame_num_minus4
	sps.ue(2)      // pic_order_cnt_type
	sps.ue(1)      // max_num_ref_frames
	sps.u(1, 0)    // gaps
	sps.ue(uint32(w/16 - 1))
	sps.ue(uint32(h/16 - 1))
	sps.u(1, 1) // frame_mbs_only
	sps.u(1, 1) // direct_8x8_inference
	sps.u(1, 0) // cropping
	sps.u(1, 0) // vui
	var pps rtcBits
	pps.ue(0)   // pps id
	pps.ue(0)   // sps id
	pps.u(1, 0) // CAVLC
	pps.u(1, 0) // bottom_field_pic_order
	pps.ue(0)   // slice groups
	pps.ue(0)
	pps.ue(0)
	pps.u(1, 0) // weighted_pred
	pps.u(2, 0) // weighted_bipred
	pps.se(0)
	pps.se(0)
	pps.se(0)
	pps.u(1, 1) // deblocking_filter_control_present
	pps.u(1, 0) // constrained_intra_pred
	pps.u(1, 0) // redundant_pic_cnt
	var sl rtcBits
	sl.ue(0)   // first_mb_in_slice
	sl.ue(7)   // I, every slice
	sl.ue(0)   // pps id
	sl.u(4, 0) // frame_num
	sl.ue(idr) // idr_pic_id
	sl.u(1, 0) // no_output_of_prior_pics
	sl.u(1, 0) // long_term_reference
	sl.se(0)   // slice_qp_delta
	sl.ue(1)   // deblocking off
	for mb := 0; mb < (w/16)*(h/16); mb++ {
		sl.ue(25) // I_PCM
		sl.align()
		for i := 0; i < 256; i++ {
			sl.u(8, uint32(y))
		}
		for i := 0; i < 64; i++ {
			sl.u(8, uint32(cb))
		}
		for i := 0; i < 64; i++ {
			sl.u(8, uint32(cr))
		}
	}
	var au []byte
	au = append(au, rtcNAL(0x67, sps.trailing())...)
	au = append(au, rtcNAL(0x68, pps.trailing())...)
	au = append(au, rtcNAL(0x65, sl.trailing())...)
	return au
}
