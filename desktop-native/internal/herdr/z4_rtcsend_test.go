package herdr

import (
	"encoding/json"
	"image"
	"image/color"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// TestZ4RTCSendLoop connects the sender to rtc_peer.go's receiver over
// loopback: the offer leads with the best profile the encoder makes, the
// pictures arrive and decode with their colours, a resized picture still
// comes through, and text on the 'input' channel reaches the sender.
func TestZ4RTCSendLoop(t *testing.T) {
	if !Z4RTCAvailable() || rtcNewDecoder == nil {
		t.Skip("no H.264 encoder or decoder here")
	}
	var mu sync.Mutex
	var states, inputs []string
	var over atomic.Bool // no logging once the test is over
	toRecv := make(chan map[string]any, 64)
	toSend := make(chan map[string]any, 64)
	jsonOf := func(v any) map[string]any {
		b, _ := json.Marshal(v)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}
	s, err := Z4NewRTCSend([]any{}, false, Z4RTCHandlers{
		Offer: func(sdp string) { toRecv <- map[string]any{"type": "rtc_offer", "sdp": sdp} },
		ICE:   func(c webrtc.ICECandidateInit) { toRecv <- map[string]any{"type": "rtc_ice", "candidate": jsonOf(c)} },
		State: func(st string) { mu.Lock(); states = append(states, st); mu.Unlock() },
		Input: func(text string) { mu.Lock(); inputs = append(inputs, text); mu.Unlock() },
		Log: func(m string) {
			if !over.Load() {
				t.Log(m)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	defer over.Store(true)
	offer := <-toRecv
	sdp := offer["sdp"].(string)
	want := map[string]string{"high": "640c1f", "main": "4d001f", "baseline": "42e01f"}[z4Profs[0]]
	if !strings.Contains(sdp, "profile-level-id="+want) || !strings.Contains(sdp, "transport-cc") {
		t.Fatalf("offer lacks %s or transport-cc:\n%s", want, sdp)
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
	flat := func(w, h int, c color.RGBA) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for p := 0; p < len(img.Pix); p += 4 {
			img.Pix[p], img.Pix[p+1], img.Pix[p+2], img.Pix[p+3] = c.R, c.G, c.B, 255
		}
		return img
	}
	near := func(a, b color.RGBA) bool {
		d := func(x, y uint8) int { return max(int(x)-int(y), int(y)-int(x)) }
		return d(a.R, b.R) < 28 && d(a.G, b.G) < 28 && d(a.B, b.B) < 28
	}
	red, blue := color.RGBA{220, 30, 30, 255}, color.RGBA{30, 30, 220, 255}
	// Before the connection is up: the picture waits for it.
	s.Frame(flat(640, 480, red))
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				mu.Lock()
				var got any
				if img := r.Latest(); img != nil {
					got = []any{img.Rect, img.RGBAAt(img.Rect.Dx()/2, img.Rect.Dy()/2)}
				}
				t.Fatalf("timed out waiting for %s (states %v, %d decoded, latest %v)", what, states, r.Frames(), got)
			}
			time.Sleep(30 * time.Millisecond)
		}
	}
	wait("red", func() bool {
		img := r.Latest()
		return img != nil && img.Rect.Dx() == 640 && near(img.RGBAAt(320, 240), red)
	})
	mu.Lock()
	if len(states) == 0 || states[len(states)-1] != "connected" {
		t.Errorf("states %v", states)
	}
	mu.Unlock()
	if f := s.track.bound(); !strings.Contains(f, want) {
		t.Errorf("bound %q, want %s", f, want)
	}
	// A new size (the panel resized) restarts the encoder. One picture
	// shows: the receiver lets a frame out on its marker.
	s.Frame(flat(800, 600, blue))
	wait("blue 800x600", func() bool {
		img := r.Latest()
		return img != nil && img.Rect.Dx() == 800 && img.Rect.Dy() == 600 && near(img.RGBAAt(400, 300), blue)
	})
	wait("data channel", func() bool { return r.Input(`{"type":"tap","x":1,"y":2}`) })
	wait("input", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(inputs) > 0
	})
	mu.Lock()
	if inputs[0] != `{"type":"tap","x":1,"y":2}` {
		t.Errorf("input %q", inputs[0])
	}
	mu.Unlock()
	// A picture far past the cap is scaled to fit it.
	s.Frame(flat(3840, 2160, red))
	wait("capped red", func() bool {
		img := r.Latest()
		return img != nil && img.Rect.Dx() <= z4RTCMaxW && img.Rect.Dy() <= z4RTCMaxH && near(img.RGBAAt(img.Rect.Dx()/2, img.Rect.Dy()/2), red)
	})
	// A detailed key frame is a probe cluster (at 6x the start rate, as
	// libwebrtc's first probes): over loopback it gets through, and the
	// estimate jumps rather than growing 8% a second from 300 kbit/s.
	// A key frame that comes while the last one's cluster still awaits its
	// feedback is no probe, so a few go, each a key frame. Twice the start
	// is the probe's doing (GCC's own increase gets nowhere near it in the
	// time); a slow machine's loopback measures under the 6x sent.
	probed := func() bool { return s.bwe.GetTargetBitrate() > z4RTCStartBitrate*2 }
	for k := 0; k < 8 && !probed(); k++ {
		noise := flat(1280, 720, red)
		for i := range noise.Pix {
			if i%4 != 3 {
				noise.Pix[i] = byte((i + k) * 2654435761 >> 13)
			}
		}
		s.mu.Lock()
		s.key = true
		s.mu.Unlock()
		s.Frame(noise)
		for end := time.Now().Add(1500 * time.Millisecond); time.Now().Before(end) && !probed(); {
			time.Sleep(30 * time.Millisecond)
		}
	}
	wait("probe", probed)
	// A picture that holds still is encoded again (Airhand's refine) —
	// at most z4RefineFrames more times, and a flat one stops as soon as
	// a pass adds next to nothing.
	// Settled: no picture or pass left to encode, and none came out for
	// a while (the encoder's rate control may skip passes for most of a
	// second after a big picture, and those go again).
	frames := func() (int, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.frames, !s.dirty && s.refineLeft <= 0
	}
	settle := func() int {
		n, _ := frames()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
			time.Sleep(400 * time.Millisecond)
			m, idle := frames()
			if m == n && idle {
				return n
			}
			n = m
		}
		return n
	}
	before := settle()
	detail := flat(1280, 720, blue)
	for i := range detail.Pix {
		if i%4 != 3 {
			detail.Pix[i] = byte(i * 2246822519 >> 11)
		}
	}
	// A sharper key frame (the estimate grew past z4RTCRefreshGrow, as
	// once a probe follows on to the preset) is the picture again, and is
	// refined over.
	refreshes := func() int { s.mu.Lock(); defer s.mu.Unlock(); return s.refreshes }
	k := refreshes()
	s.Frame(detail)
	if got, most := settle()-before, (1+refreshes()-k)*(1+z4RefineFrames); got < 2 || got > most {
		t.Errorf("a still detailed picture went %d times, want 2..%d", got, most)
	}
	before, k = settle(), refreshes()
	s.Frame(flat(1280, 720, red))
	if got, most := settle()-before, 3*(1+refreshes()-k); got < 1 || got > most {
		t.Errorf("a still flat picture went %d times, want 1..%d", got, most)
	}
	t.Logf("profile %s, %d frames decoded, estimate %d, %d refreshes", z4ProfileOf(s.track.bound()), r.Frames(), s.bwe.GetTargetBitrate(), refreshes())
}

// After a picture far over a frame's budget the encoder's rate control
// skips pictures for most of a second; refinement passes it skips go again
// rather than being spent, so the picture still sharpens (a bounded number
// of times).
func TestZ4RTCRefineSkipGoesAgain(t *testing.T) {
	s := &Z4RTCSend{wake: make(chan struct{}, 1), refining: true, refineLeft: 3}
	passes := 0
	for s.refineLeft > 0 && passes < 100 {
		s.refineLeft-- // the loop spends a pass, and the encoder skips it
		passes++
		s.out(nil, false)
		if passes == 1 && time.Until(s.refineAt) <= 0 {
			t.Fatal("the pass that goes again is not timed")
		}
	}
	if passes != z4RefineSkips+3 || s.refineSkip != z4RefineSkips {
		t.Fatalf("%d passes, %d went again; want %d, %d", passes, s.refineSkip, z4RefineSkips+3, z4RefineSkips)
	}
}

// The sidebar browser's page comes at any width; some Android phones'
// hardware decoders stripe a width that is not a multiple of 16 (Discord:
// tangcuyu), so that session encodes at multiples of 16.
func TestZ4Align16(t *testing.T) {
	for _, c := range [][2]int{{486, 480}, {1024, 1024}, {1022, 1008}, {766, 752}, {14, 16}, {2, 16}} {
		if got := z4Align16(c[0]); got != c[1] {
			t.Errorf("z4Align16(%d) = %d, want %d", c[0], got, c[1])
		}
	}
}

func TestZ4ShrinkToSteps(t *testing.T) {
	for _, c := range [][2]int{{3840, 1920}, {2048, 1920}, {1920, 1280}, {1600, 1280}, {1280, 0}, {720, 0}} {
		if got := z4ShrinkTo(c[0]); got != c[1] {
			t.Errorf("z4ShrinkTo(%d) = %d, want %d", c[0], got, c[1])
		}
	}
}
