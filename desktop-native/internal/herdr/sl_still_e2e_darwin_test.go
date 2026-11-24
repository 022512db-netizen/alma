//go:build darwin

package herdr

import (
	"encoding/json"
	"fmt"
	"image"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func slMeanLuma(img *image.RGBA) float64 {
	if img == nil {
		return -1
	}
	b := img.Rect
	var sum, n float64
	for y := b.Min.Y; y < b.Max.Y; y += 8 {
		for x := b.Min.X; x < b.Max.X; x += 8 {
			c := img.RGBAAt(x, y)
			sum += 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
			n++
		}
	}
	return sum / n
}

// TestSlStillScreenE2E: a real display capture, held still, through the
// RTC sender to a decoder: the picture must not go black (Discord: Been).
func TestSlStillScreenE2E(t *testing.T) {
	if os.Getenv("ALMA_SL_E2E") == "" {
		t.Skip("set ALMA_SL_E2E=1 (needs Screen Recording)")
	}
	want := os.Getenv("ALMA_SL_WIN")
	srcs, err := SlListSources(want == "", want != "")
	if err != nil || len(srcs) == 0 {
		t.Skipf("no capture: %v", err)
	}
	src := srcs[0]
	for _, x := range srcs {
		if want != "" && strings.Contains(x.Name, want) {
			src = x
			break
		}
	}
	t.Logf("source %+v", src)
	disp, win, _ := SlParseSource(src.ID)
	jsonOf := func(v any) map[string]any {
		b, _ := json.Marshal(v)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}
	toRecv := make(chan map[string]any, 64)
	toSend := make(chan map[string]any, 64)
	s, err := Z4NewRTCSendWith([]any{}, false, Z4RTCOptions{MaxBitrate: 12_000_000, StartBitrate: 4_000_000, MinBitrate: 1_000_000, MaxW: 2560, MaxH: 2560}, Z4RTCHandlers{
		Offer: func(sdp string) { toRecv <- map[string]any{"sdp": sdp} },
		ICE:   func(c webrtc.ICECandidateInit) { toRecv <- map[string]any{"type": "rtc_ice", "candidate": jsonOf(c)} },
		Log: func(m string) {
			if !strings.Contains(m, "stats") {
				t.Log(m)
			}
		},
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
	var frames int
	freeze := time.Duration(slEnvInt("ALMA_SL_FREEZE", 1<<30)) * time.Second
	t0 := time.Now()
	c, err := SlStartCapture(SlCaptureOptions{
		DisplayID: disp, WindowID: win, MaxW: 1280, MaxH: 1280, FPS: 30, HideCursor: true,
		Video: func(f Z4NativeFrame) {
			if time.Since(t0) > freeze && time.Since(t0) < freeze+3*time.Second {
				return
			}
			frames++
			s.FrameNative(f)
		},
	})
	if err != nil {
		t.Skipf("capture refused: %v", err)
	}
	defer c.Stop()
	start := time.Now()
	if rf := slEnvInt("ALMA_SL_REFRESH", 0); rf > 0 {
		go func() {
			for i := 1; i <= 2; i++ {
				time.Sleep(time.Duration(rf) * time.Second)
				err := c.(SlRefresher).Refresh()
				w, h := c.Size()
				t.Logf("refresh at %.1fs: %v (size %dx%d)", time.Since(start).Seconds(), err, w, h)
			}
		}()
	}
	if pli := slEnvInt("ALMA_SL_PLI", 0); pli > 0 {
		go func() {
			for i := 1; i <= 3; i++ {
				time.Sleep(time.Duration(pli) * time.Second)
				t.Logf("PLI at %.1fs", time.Since(start).Seconds())
				s.mu.Lock()
				s.key = true
				s.dirty = s.has()
				s.mu.Unlock()
				s.poke()
			}
		}()
	}
	minL, maxL := 999.0, -1.0
	for time.Since(start) < time.Duration(slEnvInt("ALMA_SL_SECS", 12))*time.Second {
		time.Sleep(250 * time.Millisecond)
		l := slMeanLuma(r.Latest())
		sz := ""
		if img := r.Latest(); img != nil {
			sz = fmt.Sprintf(" %dx%d", img.Rect.Dx(), img.Rect.Dy())
		}
		t.Logf("t=%.2fs captured=%d decoded=%d luma=%.1f%s", time.Since(start).Seconds(), frames, r.Frames(), l, sz)
		if time.Since(start) > 3*time.Second {
			if l < minL {
				minL = l
			}
			if l > maxL {
				maxL = l
			}
		}
	}
	if maxL < 0 {
		t.Fatal("nothing decoded")
	}
	if minL < maxL*0.3 {
		t.Fatalf("picture went dark while still: luma %.1f..%.1f", minL, maxL)
	}
}

func slEnvInt(k string, d int) int {
	var n int
	if _, err := fmt.Sscan(os.Getenv(k), &n); err != nil || n <= 0 {
		return d
	}
	return n
}
