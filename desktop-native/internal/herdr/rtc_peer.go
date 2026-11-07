package herdr

// The answering side of a host's WebRTC video (origin screenLive.ts /
// simulatorLive.ts answer()): the host offers H.264 first
// (electron/iab-rtc-bridge.ts setCodecPreferences); this side accepts
// only H.264, which it can decode, depacketizes the RTP into access units
// and decodes them into frames. The host's data channel carries input.

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
)

// rtcH264 are the H.264 formats answered, packetization-mode 1 first.
var rtcH264 = []struct {
	pt   webrtc.PayloadType
	fmtp string
}{
	{102, "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f"},
	{104, "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42001f"},
	{106, "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=4d001f"},
	{108, "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=640c1f"},
	{110, "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=64001f"},
	{112, "level-asymmetry-allowed=1;packetization-mode=0;profile-level-id=42e01f"},
}

// rtcPLIEvery asks again for a keyframe while none has decoded.
var rtcPLIEvery = time.Second

type rtcPeer struct {
	pc     *webrtc.PeerConnection
	frames *rtcFrames
	// first is told when the first frame shows (videoPlaying); lost when
	// the connection failed or closed.
	first func()
	lost  func()
	shown func()

	mu      sync.Mutex
	channel *webrtc.DataChannel
	closed  bool
}

// rtcIceServers reads the offer's iceServers (RTCIceServer[]).
func rtcIceServers(v any) []webrtc.ICEServer {
	list, _ := v.([]any)
	var out []webrtc.ICEServer
	for _, it := range list {
		m, _ := it.(map[string]any)
		if m == nil {
			continue
		}
		var s webrtc.ICEServer
		switch u := m["urls"].(type) {
		case string:
			s.URLs = []string{u}
		case []any:
			for _, x := range u {
				if xs, ok := x.(string); ok {
					s.URLs = append(s.URLs, xs)
				}
			}
		}
		if len(s.URLs) == 0 {
			continue
		}
		s.Username, _ = m["username"].(string)
		if c, ok := m["credential"].(string); ok {
			s.Credential = c
		}
		out = append(out, s)
	}
	return out
}

// rtcAnswer answers offer, sending the answer and the candidates with
// send. It returns once the answer is sent.
func rtcAnswer(offer string, iceServers []webrtc.ICEServer, frames *rtcFrames, send func(any), first, lost, shown func()) (*rtcPeer, error) {
	me := &webrtc.MediaEngine{}
	fb := []webrtc.RTCPFeedback{{Type: "goog-remb"}, {Type: "ccm", Parameter: "fir"}, {Type: "nack"}, {Type: "nack", Parameter: "pli"}}
	for _, c := range rtcH264 {
		if err := me.RegisterCodec(webrtc.RTPCodecParameters{
			RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: c.fmtp, RTCPFeedback: fb},
			PayloadType:        c.pt,
		}, webrtc.RTPCodecTypeVideo); err != nil {
			return nil, err
		}
	}
	ir := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(me, ir); err != nil {
		return nil, err
	}
	api := webrtc.NewAPI(webrtc.WithMediaEngine(me), webrtc.WithInterceptorRegistry(ir))
	pc, err := api.NewPeerConnection(webrtc.Configuration{ICEServers: iceServers})
	if err != nil {
		return nil, err
	}
	p := &rtcPeer{pc: pc, frames: frames, first: first, lost: lost, shown: shown}
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil || p.isClosed() {
			return
		}
		send(map[string]any{"type": "rtc_ice", "candidate": c.ToJSON()})
	})
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		p.mu.Lock()
		p.channel = dc
		p.mu.Unlock()
	})
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if (s == webrtc.PeerConnectionStateFailed || s == webrtc.PeerConnectionStateClosed) && !p.isClosed() {
			go p.lost()
		}
	})
	pc.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		if !strings.EqualFold(tr.Codec().MimeType, webrtc.MimeTypeH264) {
			return
		}
		go p.play(tr)
	})
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err != nil {
		pc.Close()
		return nil, err
	}
	answer, err := pc.CreateAnswer(nil)
	if err == nil {
		err = pc.SetLocalDescription(answer)
	}
	if err != nil {
		pc.Close()
		return nil, err
	}
	sdp := answer.SDP
	if ld := pc.LocalDescription(); ld != nil {
		sdp = ld.SDP
	}
	send(map[string]any{"type": "rtc_answer", "sdp": sdp})
	return p, nil
}

func (p *rtcPeer) isClosed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

// addICE adds a candidate the host sent (RTCIceCandidateInit).
func (p *rtcPeer) addICE(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	var c webrtc.ICECandidateInit
	if json.Unmarshal(b, &c) != nil || c.Candidate == "" {
		return
	}
	_ = p.pc.AddICECandidate(c)
}

// play reads the track until it ends, decoding each access unit.
func (p *rtcPeer) play(tr *webrtc.TrackRemote) {
	dec, err := rtcNewDecoder()
	if err != nil {
		return
	}
	defer dec.Close()
	ssrc := uint32(tr.SSRC())
	pli := func() {
		_ = p.pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: ssrc}})
	}
	pli()
	lastPLI := time.Now()
	var asm z4AU // a frame as soon as its last packet is in
	shown := false
	for {
		pkt, _, err := tr.ReadRTP()
		if err != nil {
			return
		}
		aus, lost := asm.push(pkt)
		if lost && time.Since(lastPLI) >= rtcPLIEvery {
			pli()
			lastPLI = time.Now()
		}
		for _, au := range aus {
			if p.isClosed() {
				return
			}
			before := p.frames.count()
			err := dec.Decode(au, p.frames)
			if err != nil && time.Since(lastPLI) >= rtcPLIEvery {
				pli()
				lastPLI = time.Now()
			}
			if !shown && p.frames.count() > 0 {
				shown = true
				p.first()
			} else if p.frames.count() != before {
				p.shown()
			}
		}
	}
}

// input sends data on the data channel, false when it isn't open.
func (p *rtcPeer) input(data []byte) bool {
	p.mu.Lock()
	dc := p.channel
	p.mu.Unlock()
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return false
	}
	return dc.SendText(string(data)) == nil
}

func (p *rtcPeer) close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	p.mu.Unlock()
	// The track's reader ends with the connection, and closes its decoder.
	_ = p.pc.Close()

}
