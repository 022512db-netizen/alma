package herdr

import (
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// TestZ4RTCSendEarlyICE: a phone's candidates that come before its answer
// (Android's do) are kept and used once the answer is set, so the two
// sides still meet on the LAN with no ICE servers at all.
func TestZ4RTCSendEarlyICE(t *testing.T) {
	mac, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer mac.Close()
	if _, err := mac.CreateDataChannel("input", nil); err != nil {
		t.Fatal(err)
	}
	s := &Z4RTCSend{pc: mac}
	connected := make(chan struct{})
	mac.OnICEConnectionStateChange(func(st webrtc.ICEConnectionState) {
		if st == webrtc.ICEConnectionStateConnected {
			select {
			case <-connected:
			default:
				close(connected)
			}
		}
	})
	offer, err := mac.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gathered := webrtc.GatheringCompletePromise(mac)
	if err := mac.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gathered

	phone, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	var early []webrtc.ICECandidateInit
	got := make(chan struct{})
	phone.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			close(got)
			return
		}
		early = append(early, c.ToJSON())
	})
	if err := phone.SetRemoteDescription(*mac.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	answer, err := phone.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := phone.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	<-got
	if len(early) == 0 {
		t.Skip("no host candidates here")
	}
	// The candidates first, then an answer that carries none of them.
	for _, c := range early {
		s.AddICE(map[string]any{"candidate": c.Candidate, "sdpMid": c.SDPMid, "sdpMLineIndex": c.SDPMLineIndex})
	}
	s.Answer(answer.SDP)
	select {
	case <-connected:
	case <-time.After(10 * time.Second):
		t.Fatal("the early candidates were lost: no connection")
	}
}
