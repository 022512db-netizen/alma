//go:build !js

package herdr

import (
	"encoding/json"
	"image"
	"image/color"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// TestZ4RGBAFramesThroughSender: Windows' display capture hands plain RGBA
// pictures to FrameNative (sl_wincapture_windows.go). The sender encodes
// them with whatever encoder it has, they decode with their colour at
// their size, and each is handed back once replaced.
func TestZ4RGBAFramesThroughSender(t *testing.T) {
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
	s, err := Z4NewRTCSendWith([]any{}, false, Z4RTCOptions{MaxBitrate: 8_000_000, StartBitrate: 4_000_000, MinBitrate: 1_000_000, MaxW: 1920, MaxH: 1920}, Z4RTCHandlers{
		Offer: func(sdp string) { toRecv <- map[string]any{"sdp": sdp} },
		ICE:   func(c webrtc.ICECandidateInit) { toRecv <- map[string]any{"type": "rtc_ice", "candidate": jsonOf(c)} },
		Log:   func(m string) { t.Log(m) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r, err := Z4RTCReceive((<-toRecv)["sdp"].(string), []any{}, func(m any) { toSend <- jsonOf(m) })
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
	var freed atomic.Int32
	picture := func(c color.RGBA) *Z4RGBAFrame {
		img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, 255
		}
		return NewZ4RGBAFrame(img, func(*Z4RGBAFrame) { freed.Add(1) })
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(15 * time.Second); !ok(); time.Sleep(30 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("timed out waiting for %s (%d decoded)", what, r.Frames())
			}
		}
	}
	is := func(want func(c color.RGBA) bool) func() bool {
		return func() bool {
			img := r.Latest()
			if img == nil || img.Rect.Dx() != 1280 || img.Rect.Dy() != 720 {
				return false
			}
			return want(img.RGBAAt(640, 360))
		}
	}
	red := picture(color.RGBA{R: 230, G: 20, B: 20})
	s.FrameNative(red)
	red.Release()
	wait("red", is(func(c color.RGBA) bool { return int(c.R) > int(c.G)+120 && int(c.R) > int(c.B)+120 }))
	blue := picture(color.RGBA{R: 20, G: 20, B: 230})
	s.FrameNative(blue)
	blue.Release()
	wait("blue", is(func(c color.RGBA) bool { return int(c.B) > int(c.R)+120 && int(c.B) > int(c.G)+120 }))
	wait("red handed back", func() bool { return freed.Load() >= 1 })
}
