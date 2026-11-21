package herdr

import (
	"encoding/json"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func TestZ4HEVCHelpers(t *testing.T) {
	if got := z4ProfileOf(z4HEVC444Fmtp); got != z4ProfHEVC444 {
		t.Errorf("profile of %q = %q", z4HEVC444Fmtp, got)
	}
	for _, c := range z4RTCCodecs {
		if got := z4ProfileOf(c.fmtp); got != c.profile {
			t.Errorf("profile of %q = %q, want %q", c.fmtp, got, c.profile)
		}
	}
	// VPS, SPS, PPS, an IDR_W_RADL slice: one key access unit.
	au := []byte{0, 0, 0, 1, 32 << 1, 1, 0xaa, 0, 0, 0, 1, 33 << 1, 1, 0xbb, 0, 0, 1, 34 << 1, 1, 0xcc, 0, 0, 1, 19 << 1, 1, 0xdd, 0xee}
	if !z4HEVCIsIRAP(au) || !z4HEVCHasSPS(au) {
		t.Fatal("IDR access unit not seen as key with parameter sets")
	}
	var u rtcAU
	u.splitHEVC(au)
	if u.vps == nil || u.sps == nil || u.pps == nil || !u.key || len(u.avcc) != 4+4 {
		t.Fatalf("split: vps %x sps %x pps %x key %v avcc %x", u.vps, u.sps, u.pps, u.key, u.avcc)
	}
	trail := []byte{0, 0, 0, 1, 1 << 1, 1, 0x11}
	if z4HEVCIsIRAP(trail) || z4HEVCHasSPS(trail) {
		t.Fatal("a trailing picture taken for a key one")
	}
}

// TestZ4RTCSendHEVC444 is the Mac-to-Mac stream end to end over loopback:
// the sender offers H.265 4:4:4 when asked, the receiver answers it and
// decodes it, and one-pixel colour stripes survive (4:2:0 would blend
// them into one colour).
func TestZ4RTCSendHEVC444(t *testing.T) {
	if !Z4HEVC444Available() || !rtcHEVC444Supported() {
		t.Skip("no hardware HEVC 4:4:4 here")
	}
	toRecv := make(chan map[string]any, 64)
	toSend := make(chan map[string]any, 64)
	jsonOf := func(v any) map[string]any {
		b, _ := json.Marshal(v)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}
	s, err := Z4NewRTCSendWith([]any{}, false, Z4RTCOptions{HEVC444: true, StartBitrate: 20_000_000, MaxBitrate: 30_000_000}, Z4RTCHandlers{
		Offer: func(sdp string) { toRecv <- map[string]any{"type": "rtc_offer", "sdp": sdp} },
		ICE:   func(c webrtc.ICECandidateInit) { toRecv <- map[string]any{"type": "rtc_ice", "candidate": jsonOf(c)} },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	offer := <-toRecv
	sdp := offer["sdp"].(string)
	if !strings.Contains(sdp, "H265/90000") || !strings.Contains(sdp, "profile-id=4") {
		t.Fatalf("offer lacks H.265 4:4:4:\n%s", sdp)
	}
	r, err := Z4RTCReceiveWith(sdp, []any{}, true, func(m any) { toSend <- jsonOf(m) })
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case m := <-toRecv:
				if m["type"] == "rtc_ice" {
					r.AddICE(m["candidate"])
				}
			case m := <-toSend:
				switch m["type"] {
				case "rtc_answer":
					s.Answer(m["sdp"].(string))
				case "rtc_ice":
					s.AddICE(m["candidate"])
				}
			}
		}
	}()
	red, blue := color.RGBA{230, 20, 20, 255}, color.RGBA{20, 20, 230, 255}
	img := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			c := red
			if x%2 == 1 {
				c = blue
			}
			img.SetRGBA(x, y, c)
		}
	}
	near := func(a, b color.RGBA) bool {
		d := func(x, y uint8) int { return max(int(x)-int(y), int(y)-int(x)) }
		return d(a.R, b.R) < 70 && d(a.B, b.B) < 70
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		s.Frame(img)
		if l := r.Latest(); l != nil && l.Rect.Dx() == 640 && near(l.RGBAAt(320, 240), red) && near(l.RGBAAt(321, 240), blue) {
			t.Logf("decoded %d, stripes %v %v", r.Frames(), l.RGBAAt(320, 240), l.RGBAAt(321, 240))
			break
		}
		if time.Now().After(deadline) {
			var got any
			if l := r.Latest(); l != nil {
				got = []any{l.Rect, l.RGBAAt(320, 240), l.RGBAAt(321, 240)}
			}
			t.Fatalf("stripes never came through (%d decoded, latest %v)", r.Frames(), got)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if f := s.track.bound(); !strings.Contains(f, "profile-id=4") {
		t.Errorf("bound %q", f)
	}
	if !r.p.isHEVC() {
		t.Error("receiver did not play H.265")
	}
}
