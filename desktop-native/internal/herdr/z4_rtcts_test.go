package herdr

import (
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// TestZ4TrackStampsWhenSent: each access unit's RTP time is when it went
// (90 kHz), so a picture after a still second is a second after the one
// before it, not one frame (pion's TrackLocalStaticSample stamped every
// sample with the previous one's duration), and every packet carries the
// playout-delay cap the phone's jitter buffer keeps to.
func TestZ4TrackStampsWhenSent(t *testing.T) {
	api := func() *webrtc.API {
		me := &webrtc.MediaEngine{}
		if err := me.RegisterCodec(webrtc.RTPCodecParameters{
			RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f"},
			PayloadType:        102,
		}, webrtc.RTPCodecTypeVideo); err != nil {
			t.Fatal(err)
		}
		if err := me.RegisterHeaderExtension(webrtc.RTPHeaderExtensionCapability{URI: z4PlayoutDelayURI}, webrtc.RTPCodecTypeVideo); err != nil {
			t.Fatal(err)
		}
		return webrtc.NewAPI(webrtc.WithMediaEngine(me))
	}
	snd, err := api().NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer snd.Close()
	rcv, err := api().NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer rcv.Close()
	inner, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000}, "video", "iab")
	if err != nil {
		t.Fatal(err)
	}
	tr := &z4BoundTrack{TrackLocalStaticRTP: inner}
	if _, err := snd.AddTrack(tr); err != nil {
		t.Fatal(err)
	}
	got := make(chan *rtp.Packet, 64)
	var extID uint8
	rcv.OnTrack(func(remote *webrtc.TrackRemote, r *webrtc.RTPReceiver) {
		for _, e := range r.GetParameters().HeaderExtensions {
			if e.URI == z4PlayoutDelayURI {
				extID = uint8(e.ID) //nolint:gosec
			}
		}
		for {
			p, _, err := remote.ReadRTP()
			if err != nil {
				return
			}
			got <- p
		}
	})
	for _, pc := range []*webrtc.PeerConnection{snd, rcv} {
		other := rcv
		if pc == rcv {
			other = snd
		}
		pc.OnICECandidate(func(c *webrtc.ICECandidate) {
			if c != nil {
				_ = other.AddICECandidate(c.ToJSON())
			}
		})
	}
	offer, err := snd.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = snd.SetLocalDescription(offer)
	_ = rcv.SetRemoteDescription(offer)
	answer, err := rcv.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = rcv.SetLocalDescription(answer)
	_ = snd.SetRemoteDescription(answer)

	// A small IDR-shaped AU (SPS, PPS, IDR slice) the payloader can cut.
	au := []byte{0, 0, 0, 1, 0x67, 0x42, 0xe0, 0x1f, 0, 0, 0, 1, 0x68, 0xce, 0x3c, 0x80, 0, 0, 0, 1, 0x65, 0x88, 0x84, 0x00}
	// Until the connection is up AUs are lost: a warm-up one goes every
	// 50 ms until one arrives, then the channel is drained.
	deadline := time.Now().Add(10 * time.Second)
	warm := false
	for !warm && time.Now().Before(deadline) {
		if err := tr.writeAU(au, time.Now()); err != nil {
			t.Fatal(err)
		}
		select {
		case <-got:
			warm = true
		case <-time.After(50 * time.Millisecond):
		}
	}
	if !warm {
		t.Fatal("no packet arrived")
	}
	time.Sleep(200 * time.Millisecond)
	for len(got) > 0 {
		<-got
	}
	t0 := time.Now()
	sends := []time.Duration{0, time.Second, time.Second + 33*time.Millisecond, time.Second + 66*time.Millisecond}
	for _, d := range sends {
		if err := tr.writeAU(au, t0.Add(d)); err != nil {
			t.Fatal(err)
		}
	}
	var ts []uint32
	timeout := time.After(3 * time.Second)
collect:
	for len(ts) < len(sends) {
		select {
		case p := <-got:
			if p.Marker {
				ts = append(ts, p.Timestamp)
			}
			if extID == 0 || p.GetExtension(extID) == nil {
				t.Fatalf("packet without the playout-delay extension (id %d)", extID)
			}
			var pd rtp.PlayoutDelayExtension
			if err := pd.Unmarshal(p.GetExtension(extID)); err != nil || pd.MinDelay != 0 || pd.MaxDelay != uint16(z4PlayoutMax/(10*time.Millisecond)) {
				t.Fatalf("playout delay %+v (%v)", pd, err)
			}
		case <-timeout:
			break collect
		}
	}
	if len(ts) != len(sends) {
		t.Fatalf("got %d of %d frames", len(ts), len(sends))
	}
	for i := 1; i < len(ts); i++ {
		want := int64((sends[i] - sends[i-1]) * 90 / time.Millisecond)
		if d := int64(ts[i] - ts[i-1]); d < want-1 || d > want+1 {
			t.Fatalf("frame %d is %d samples after the one before, want %d (stamps %v)", i, d, want, ts)
		}
	}
}
