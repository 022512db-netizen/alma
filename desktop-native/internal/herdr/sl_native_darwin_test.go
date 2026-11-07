//go:build darwin

package herdr

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/pion/webrtc/v4"
)

// slTestPixbuf is a w×h 420v CVPixelBuffer of one colour (video-range
// Y, Cb, Cr), as ScreenCaptureKit hands them over.
func slTestPixbuf(t *testing.T, w, h int, y, cb, cr byte) *slFrame {
	t.Helper()
	cv, err := purego.Dlopen("/System/Library/Frameworks/CoreVideo.framework/CoreVideo", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatal(err)
	}
	var create func(alloc uintptr, w, h uintptr, fmt uint32, attrs uintptr, out *uintptr) int32
	var lock, unlock func(pb uintptr, flags uint64) int32
	var base, row func(pb, plane uintptr) uintptr
	purego.RegisterLibFunc(&create, cv, "CVPixelBufferCreate")
	purego.RegisterLibFunc(&lock, cv, "CVPixelBufferLockBaseAddress")
	purego.RegisterLibFunc(&unlock, cv, "CVPixelBufferUnlockBaseAddress")
	purego.RegisterLibFunc(&base, cv, "CVPixelBufferGetBaseAddressOfPlane")
	purego.RegisterLibFunc(&row, cv, "CVPixelBufferGetBytesPerRowOfPlane")
	if err := slLoadSCK(); err != nil {
		t.Fatal(err)
	}
	var pb uintptr
	if st := create(0, uintptr(w), uintptr(h), slPix420v, 0, &pb); st != 0 || pb == 0 {
		t.Fatalf("CVPixelBufferCreate: %d", st)
	}
	lock(pb, 0)
	yp := unsafe.Slice((*byte)(rtcCPtr(base(pb, 0))), int(row(pb, 0))*h)
	for i := range yp {
		yp[i] = y
	}
	uv := unsafe.Slice((*byte)(rtcCPtr(base(pb, 1))), int(row(pb, 1))*(h/2))
	for i := 0; i+1 < len(uv); i += 2 {
		uv[i], uv[i+1] = cb, cr
	}
	unlock(pb, 0)
	f := &slFrame{pb: pb, w: w, h: h}
	f.refs.Store(1)
	return f
}

// TestSlNativeFramesAndAudio sends captured-style pixel buffers through
// the RTC sender as they are (no RGBA round trip) with the sound track on:
// the offer carries stereo Opus, the pictures decode with their colour at
// their size, and the frames are released once replaced.
func TestSlNativeFramesAndAudio(t *testing.T) {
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
	var mu sync.Mutex
	var lives []Z4RTCLive
	s, err := Z4NewRTCSendWith([]any{}, false, Z4RTCOptions{MaxBitrate: 12_000_000, StartBitrate: 4_000_000, MinBitrate: 1_000_000, MaxW: 2560, MaxH: 2560, Audio: true}, Z4RTCHandlers{
		Offer: func(sdp string) { toRecv <- map[string]any{"sdp": sdp} },
		ICE:   func(c webrtc.ICECandidateInit) { toRecv <- map[string]any{"type": "rtc_ice", "candidate": jsonOf(c)} },
		Stats: func(l Z4RTCLive) { mu.Lock(); lives = append(lives, l); mu.Unlock() },
		State: func(st string) { t.Log("state " + st) },
		Log:   func(m string) { t.Log(m) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !s.HasAudio() {
		t.Fatal("no audio track")
	}
	sdp := (<-toRecv)["sdp"].(string)
	if !strings.Contains(sdp, "m=audio") || !strings.Contains(strings.ToLower(sdp), "opus/48000/2") {
		t.Fatalf("offer has no stereo Opus:\n%s", sdp)
	}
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
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(15 * time.Second); !ok(); time.Sleep(30 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("timed out waiting for %s (%d decoded)", what, r.Frames())
			}
		}
	}
	red := slTestPixbuf(t, 1280, 720, 81, 90, 240)
	s.FrameNative(red)
	red.Release() // the sender holds its own reference
	wait("red", func() bool {
		img := r.Latest()
		if img == nil || img.Rect.Dx() != 1280 || img.Rect.Dy() != 720 {
			return false
		}
		c := img.RGBAAt(640, 360)
		return int(c.R) > int(c.G)+120 && int(c.R) > int(c.B)+120
	})
	// Sound goes out once connected (the receiver here declines audio, so
	// this only shows it does not get in the way).
	for i := 0; i < 5; i++ {
		s.SendAudio([]byte{0xfc, 0xff, 0xfe}, 20*time.Millisecond)
	}
	blue := slTestPixbuf(t, 960, 540, 41, 240, 110)
	s.FrameNative(blue)
	blue.Release()
	wait("blue 960x540", func() bool {
		img := r.Latest()
		if img == nil || img.Rect.Dx() != 960 || img.Rect.Dy() != 540 {
			return false
		}
		c := img.RGBAAt(480, 270)
		return int(c.B) > int(c.R)+120 && int(c.B) > int(c.G)+80
	})
	if n := red.refs.Load(); n != 0 {
		t.Errorf("replaced frame still has %d references", n)
	}
	wait("stats", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(lives) > 0 && lives[len(lives)-1].Width == 960
	})
	mu.Lock()
	l := lives[len(lives)-1]
	mu.Unlock()
	if l.Encoder != "VideoToolbox" || l.Codec != "H264" || l.Height != 540 || l.TargetKbps < 1000 || l.TargetKbps > 12000 {
		t.Errorf("stats %+v", l)
	}
	t.Logf("stats %+v", l)
}
