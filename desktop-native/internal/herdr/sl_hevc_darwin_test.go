//go:build darwin

package herdr

import (
	"encoding/json"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/pion/webrtc/v4"
)

// slTestStripes is a w×h BGRA CVPixelBuffer of one-pixel red and blue
// columns, as ScreenCaptureKit hands them over for a 4:4:4 stream.
func slTestStripes(t *testing.T, w, h int) *slFrame {
	t.Helper()
	cv, err := purego.Dlopen("/System/Library/Frameworks/CoreVideo.framework/CoreVideo", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatal(err)
	}
	var create func(alloc uintptr, w, h uintptr, fmt uint32, attrs uintptr, out *uintptr) int32
	var lock, unlock func(pb uintptr, flags uint64) int32
	var base, row func(pb uintptr) uintptr
	purego.RegisterLibFunc(&create, cv, "CVPixelBufferCreate")
	purego.RegisterLibFunc(&lock, cv, "CVPixelBufferLockBaseAddress")
	purego.RegisterLibFunc(&unlock, cv, "CVPixelBufferUnlockBaseAddress")
	purego.RegisterLibFunc(&base, cv, "CVPixelBufferGetBaseAddress")
	purego.RegisterLibFunc(&row, cv, "CVPixelBufferGetBytesPerRow")
	if err := slLoadSCK(); err != nil {
		t.Fatal(err)
	}
	var pb uintptr
	if st := create(0, uintptr(w), uintptr(h), slPixBGRA, 0, &pb); st != 0 || pb == 0 {
		t.Fatalf("CVPixelBufferCreate: %d", st)
	}
	lock(pb, 0)
	stride := int(row(pb))
	px := unsafe.Slice((*byte)(rtcCPtr(base(pb))), stride*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			o := y*stride + x*4
			if x%2 == 0 {
				px[o], px[o+1], px[o+2], px[o+3] = 20, 20, 230, 255 // red
			} else {
				px[o], px[o+1], px[o+2], px[o+3] = 230, 20, 20, 255 // blue
			}
		}
	}
	unlock(pb, 0)
	f := &slFrame{pb: pb, w: w, h: h}
	f.refs.Store(1)
	return f
}

// TestSlNativeHEVC444 is a Mac-to-Mac capture: BGRA pixel buffers go out
// as H.265 4:4:4 untouched, and one-pixel colour columns come back apart.
func TestSlNativeHEVC444(t *testing.T) {
	if !Z4HEVC444Available() || !rtcHEVC444Supported() {
		t.Skip("no hardware HEVC 4:4:4 here")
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
	s, err := Z4NewRTCSendWith([]any{}, false, Z4RTCOptions{HEVC444: true, MaxBitrate: 30_000_000, StartBitrate: 20_000_000, MinBitrate: 1_000_000, MaxW: 2560, MaxH: 2560}, Z4RTCHandlers{
		Offer: func(sdp string) { toRecv <- map[string]any{"sdp": sdp} },
		ICE:   func(c webrtc.ICECandidateInit) { toRecv <- map[string]any{"type": "rtc_ice", "candidate": jsonOf(c)} },
		Stats: func(l Z4RTCLive) { mu.Lock(); lives = append(lives, l); mu.Unlock() },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sdp := (<-toRecv)["sdp"].(string)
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
	f := slTestStripes(t, 1280, 720)
	defer f.Release()
	ok := func() bool {
		img := r.Latest()
		if img == nil || img.Rect.Dx() != 1280 {
			return false
		}
		a, b := img.RGBAAt(640, 360), img.RGBAAt(641, 360)
		return int(a.R) > int(a.B)+120 && int(b.B) > int(b.R)+120
	}
	for end := time.Now().Add(15 * time.Second); !ok(); time.Sleep(100 * time.Millisecond) {
		f.refs.Add(1)
		s.FrameNative(f)
		f.Release()
		if time.Now().After(end) {
			var got any
			if img := r.Latest(); img != nil {
				got = []any{img.Rect, img.RGBAAt(640, 360), img.RGBAAt(641, 360)}
			}
			t.Fatalf("columns never came apart (%d decoded, %v)", r.Frames(), got)
		}
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		mu.Lock()
		n := len(lives)
		var l Z4RTCLive
		if n > 0 {
			l = lives[n-1]
		}
		mu.Unlock()
		if n > 0 && l.Width == 1280 {
			if l.Codec != "H265" {
				t.Errorf("stats %+v", l)
			}
			t.Logf("stats %+v", l)
			break
		}
		if time.Now().After(end) {
			t.Fatal("no stats")
		}
	}
}
