//go:build darwin

package herdr

import (
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func TestSlFrameBlank(t *testing.T) {
	for _, c := range []struct {
		name      string
		y, cb, cr byte
		want      bool
	}{
		{"video black", 16, 128, 128, true},
		{"zeroed", 0, 0, 0, true},
		{"dark grey", 40, 128, 128, false},
		{"red", 81, 90, 240, false},
	} {
		f := slTestPixbuf(t, 1280, 720, c.y, c.cb, c.cr)
		if got := f.Blank(); got != c.want {
			t.Errorf("%s: Blank() = %v, want %v", c.name, got, c.want)
		}
		f.Release()
	}
}

// TestSlBlankAfterLitHeldBack: a black picture after a lit one is not sent
// at once (the phone keeps the lit one), the capture is asked for a new
// picture, and black that lasts past z4BlankHold is sent (Discord: Been).
func TestSlBlankAfterLitHeldBack(t *testing.T) {
	if !Z4RTCAvailable() || rtcNewDecoder == nil {
		t.Skip("no H.264 encoder or decoder here")
	}
	jsonOf := func(v any) map[string]any {
		b, _ := json.Marshal(v)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}
	toRecv := make(chan map[string]any, 64)
	toSend := make(chan map[string]any, 64)
	var blanks atomic.Int32
	s, err := Z4NewRTCSendWith([]any{}, false, Z4RTCOptions{MaxBitrate: 12_000_000, StartBitrate: 4_000_000, MinBitrate: 1_000_000, MaxW: 2560, MaxH: 2560}, Z4RTCHandlers{
		Offer: func(sdp string) { toRecv <- map[string]any{"sdp": sdp} },
		ICE:   func(c webrtc.ICECandidateInit) { toRecv <- map[string]any{"type": "rtc_ice", "candidate": jsonOf(c)} },
		Log:   func(m string) { t.Log(m) },
		Blank: func() { blanks.Add(1) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sdp := (<-toRecv)["sdp"].(string)
	r, err := Z4RTCReceive(sdp, []any{}, func(m any) { toSend <- jsonOf(m) })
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
	isRed := func() bool {
		img := r.Latest()
		if img == nil {
			return false
		}
		c := img.RGBAAt(640, 360)
		return int(c.R) > int(c.G)+120
	}
	isBlack := func() bool {
		img := r.Latest()
		if img == nil {
			return false
		}
		c := img.RGBAAt(640, 360)
		return c.R < 30 && c.G < 30 && c.B < 30
	}
	red := slTestPixbuf(t, 1280, 720, 81, 90, 240)
	s.FrameNative(red)
	red.Release()
	for end := time.Now().Add(15 * time.Second); !isRed(); time.Sleep(30 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no red picture (%d decoded)", r.Frames())
		}
	}
	time.Sleep(2 * time.Second) // refinement done
	black := slTestPixbuf(t, 1280, 720, 16, 128, 128)
	s.FrameNative(black)
	time.Sleep(700 * time.Millisecond)
	if !isRed() {
		t.Fatal("a black picture after a lit one was sent at once")
	}
	if n := blanks.Load(); n != 1 {
		t.Fatalf("capture asked for a new picture %d times, want 1", n)
	}
	time.Sleep(z4BlankHold)
	s.FrameNative(black)
	black.Release()
	for end := time.Now().Add(5 * time.Second); !isBlack(); time.Sleep(30 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("black that lasted was never sent")
		}
	}
	if n := blanks.Load(); n != 1 {
		t.Fatalf("capture asked %d times, want 1", n)
	}
}
