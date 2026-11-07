package herdr

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func TestZ4AnswerTakesOpus(t *testing.T) {
	for sdp, want := range map[string]bool{
		"m=video 9 X 96\r\na=rtpmap:96 H264/90000\r\nm=audio 9 X 111\r\na=rtpmap:111 opus/48000/2\r\n": true,
		"m=audio 9 X 111\na=rtpmap:111 OPUS/48000/2\n":                                                 true,
		"m=video 9 X 96\r\na=rtpmap:96 H264/90000\r\nm=audio 0 X 0\r\n":                                false,
		"m=audio 0 X 111\r\na=rtpmap:111 opus/48000/2\r\n":                                             false,
		"m=video 9 X 96\r\na=rtpmap:96 H264/90000\r\n":                                                 false,
	} {
		if got := z4AnswerTakesOpus(sdp); got != want {
			t.Errorf("%q: %v", sdp, got)
		}
	}
}

// TestZ4RTCSendAudio: a phone that takes Opus (pion's default codecs, as
// a browser's) gets the stereo track, the answer applied is the munged one
// (stereo, 128 kbit/s), and packets written once connected arrive.
func TestZ4RTCSendAudio(t *testing.T) {
	if !Z4RTCAvailable() {
		t.Skip("no H.264 encoder here")
	}
	offers := make(chan string, 1)
	sendICE := make(chan webrtc.ICECandidateInit, 64)
	var up atomic.Bool
	s, err := Z4NewRTCSendWith([]any{}, false, Z4RTCOptions{Audio: true}, Z4RTCHandlers{
		Offer: func(sdp string) { offers <- sdp },
		ICE:   func(c webrtc.ICECandidateInit) { sendICE <- c },
		State: func(st string) { up.Store(st == "connected") },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	me := &webrtc.MediaEngine{}
	if err := me.RegisterDefaultCodecs(); err != nil {
		t.Fatal(err)
	}
	phone, err := webrtc.NewAPI(webrtc.WithMediaEngine(me)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	var packets atomic.Int64
	var channels atomic.Uint32
	phone.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		if tr.Kind() != webrtc.RTPCodecTypeAudio {
			return
		}
		channels.Store(uint32(tr.Codec().Channels))
		for {
			if _, _, err := tr.ReadRTP(); err != nil {
				return
			}
			packets.Add(1)
		}
	})
	if err := phone.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: <-offers}); err != nil {
		t.Fatal(err)
	}
	answer, err := phone.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gathered := webrtc.GatheringCompletePromise(phone)
	if err := phone.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	<-gathered
	s.Answer(phone.LocalDescription().SDP)
	go func() {
		for c := range sendICE {
			_ = phone.AddICECandidate(c)
		}
	}()
	defer close(sendICE)
	if rd := s.pc.RemoteDescription(); rd == nil || !strings.Contains(rd.SDP, "stereo=1;sprop-stereo=1;maxaveragebitrate=128000") {
		t.Fatalf("answer not munged: %v", rd)
	}
	for end := time.Now().Add(15 * time.Second); packets.Load() < 10; {
		if time.Now().After(end) {
			t.Fatalf("%d audio packets (connected %v)", packets.Load(), up.Load())
		}
		s.SendAudio([]byte{0xfc, 0xff, 0xfe}, 20*time.Millisecond)
		time.Sleep(20 * time.Millisecond)
	}
	if channels.Load() != 2 {
		t.Errorf("channels %d", channels.Load())
	}
}
