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

// slBlankLink is a sender wired to a decoding receiver; refreshes counts
// the sender's Refresh calls.
type slBlankLink struct {
	t         *testing.T
	s         *Z4RTCSend
	r         *Z4RTCRecv
	refreshes atomic.Int32
}

func newSlBlankLink(t *testing.T) *slBlankLink {
	t.Helper()
	if !Z4RTCAvailable() || rtcNewDecoder == nil {
		t.Skip("no H.264 encoder or decoder here")
	}
	jsonOf := func(v any) map[string]any {
		b, _ := json.Marshal(v)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}
	l := &slBlankLink{t: t}
	toRecv := make(chan map[string]any, 64)
	toSend := make(chan map[string]any, 64)
	s, err := Z4NewRTCSendWith([]any{}, false, Z4RTCOptions{MaxBitrate: 12_000_000, StartBitrate: 4_000_000, MinBitrate: 1_000_000, MaxW: 2560, MaxH: 2560}, Z4RTCHandlers{
		Offer:   func(sdp string) { toRecv <- map[string]any{"sdp": sdp} },
		ICE:     func(c webrtc.ICECandidateInit) { toRecv <- map[string]any{"type": "rtc_ice", "candidate": jsonOf(c)} },
		Log:     func(m string) { t.Log(m) },
		Refresh: func() { l.refreshes.Add(1) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	sdp := (<-toRecv)["sdp"].(string)
	r, err := Z4RTCReceive(sdp, []any{}, func(m any) { toSend <- jsonOf(m) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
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
	l.s, l.r = s, r
	return l
}

func (l *slBlankLink) center() (c struct{ R, G, B uint8 }, ok bool) {
	img := l.r.Latest()
	if img == nil {
		return c, false
	}
	p := img.RGBAAt(img.Rect.Dx()/2, img.Rect.Dy()/2)
	c.R, c.G, c.B = p.R, p.G, p.B
	return c, true
}

func (l *slBlankLink) isRed() bool {
	c, ok := l.center()
	return ok && int(c.R) > int(c.G)+120
}

func (l *slBlankLink) isBlack() bool {
	c, ok := l.center()
	return ok && c.R < 30 && c.G < 30 && c.B < 30
}

// frame hands the sender a 1280×720 picture of one colour.
func (l *slBlankLink) frame(y, cb, cr byte) {
	f := slTestPixbuf(l.t, 1280, 720, y, cb, cr)
	l.s.FrameNative(f)
	f.Release()
}

func (l *slBlankLink) red()   { l.frame(81, 90, 240) }
func (l *slBlankLink) black() { l.frame(16, 128, 128) }

func (l *slBlankLink) waitFor(what string, d time.Duration, ok func() bool) {
	l.t.Helper()
	for end := time.Now().Add(d); !ok(); time.Sleep(30 * time.Millisecond) {
		if time.Now().After(end) {
			l.t.Fatalf("%s (%d decoded)", what, l.r.Frames())
		}
	}
}

// TestSlBlankAfterLitHeldBack: a black picture after a lit one is not sent
// at once (the phone keeps the lit one), the capture is asked for a new
// picture, and black that lasts past z4BlankHold is sent (Discord: Been).
func TestSlBlankAfterLitHeldBack(t *testing.T) {
	l := newSlBlankLink(t)
	l.red()
	l.waitFor("no red picture", 15*time.Second, l.isRed)
	time.Sleep(2 * time.Second) // refinement done
	l.black()
	time.Sleep(700 * time.Millisecond)
	if !l.isRed() {
		t.Fatal("a black picture after a lit one was sent at once")
	}
	if n := l.refreshes.Load(); n != 1 {
		t.Fatalf("capture asked for a new picture %d times, want 1", n)
	}
	time.Sleep(z4BlankHold)
	l.black()
	l.waitFor("black that lasted was never sent", 5*time.Second, l.isBlack)
	if n := l.refreshes.Load(); n != 1 {
		t.Fatalf("capture asked %d times, want 1", n)
	}
}

// TestSlBlankHeldGoesOutAlone: a black picture held back that no other
// replaces (a still screen hands none) goes out once the hold is over,
// instead of the phone keeping the old picture until a zoom (Discord: Been).
func TestSlBlankHeldGoesOutAlone(t *testing.T) {
	l := newSlBlankLink(t)
	l.red()
	l.waitFor("no red picture", 15*time.Second, l.isRed)
	time.Sleep(2 * time.Second)
	l.black()
	time.Sleep(700 * time.Millisecond)
	if !l.isRed() {
		t.Fatal("a black picture after a lit one was sent at once")
	}
	l.waitFor("the held black picture never went out", z4BlankHold+3*time.Second, l.isBlack)
}

// TestSlBlankSentAsksAgain: black that went out after the hold has the
// capture asked again while it is still black (z4BlankRetry), and the lit
// picture that comes replaces it; once lit, nothing more is asked. A Mac
// unlocked from the phone handed black through the lock screen's fade
// and then sat still (Discord: jym, black after the password).
func TestSlBlankSentAsksAgain(t *testing.T) {
	l := newSlBlankLink(t)
	l.red()
	l.waitFor("no red picture", 15*time.Second, l.isRed)
	time.Sleep(2 * time.Second)
	l.black()
	l.waitFor("the held black picture never went out", z4BlankHold+3*time.Second, l.isBlack)
	l.waitFor("black that went out never had the capture asked again", z4BlankRetry[0]+2*time.Second,
		func() bool { return l.refreshes.Load() >= 2 })
	l.red()
	l.waitFor("the lit picture after the retry never showed", 5*time.Second, l.isRed)
	n := l.refreshes.Load()
	time.Sleep(z4BlankRetry[len(z4BlankRetry)-1] + time.Second)
	if m := l.refreshes.Load(); m != n {
		t.Fatalf("capture asked %d more times after a lit picture came", m-n)
	}
}

// TestSlBlankFirstHeldBack: a new session whose first picture comes out
// black (ScreenCaptureKit's first frame can be) holds it back and asks the
// capture for a new one; the lit one that comes goes out and decodes,
// key frame and all (Discord: Been, black on a new connection).
func TestSlBlankFirstHeldBack(t *testing.T) {
	l := newSlBlankLink(t)
	l.black()
	l.waitFor("the capture was never asked for a new picture", 15*time.Second, func() bool { return l.refreshes.Load() > 0 })
	time.Sleep(300 * time.Millisecond)
	if l.isBlack() {
		t.Fatal("a new session's black first picture was sent at once")
	}
	l.red()
	l.waitFor("the lit picture after a black first one never showed", 5*time.Second, l.isRed)
	if n := l.refreshes.Load(); n != 1 {
		t.Fatalf("capture asked %d times, want 1", n)
	}
}

// TestSlBlankFirstAloneSent: a screen that is black (and still) still
// reaches the phone, once the hold is over.
func TestSlBlankFirstAloneSent(t *testing.T) {
	l := newSlBlankLink(t)
	l.black()
	l.waitFor("a black still screen never reached the phone", 15*time.Second+z4BlankHold, l.isBlack)
}

// TestSlInputWithoutPictureRefreshes: the phone taps and the capture hands
// nothing new: it is asked for a new picture, as a zoom would (Discord:
// Been, "every tap needs a zoom before the picture shows it"). A tap that
// a new picture follows asks nothing.
func TestSlInputWithoutPictureRefreshes(t *testing.T) {
	l := newSlBlankLink(t)
	l.red()
	l.waitFor("no red picture", 15*time.Second, l.isRed)
	time.Sleep(time.Second)
	sent := func(text string) {
		for end := time.Now().Add(5 * time.Second); !l.r.Input(text); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("input channel never opened")
			}
		}
	}
	sent(`{"type":"pointer","action":"click","x":0.5,"y":0.5}`)
	l.waitFor("a tap with no new picture asked the capture for nothing", 3*time.Second, func() bool { return l.refreshes.Load() == 1 })
	sent(`{"type":"pointer","action":"click","x":0.5,"y":0.5}`)
	time.Sleep(z4InputWatch / 4)
	l.red()
	time.Sleep(z4InputWatch * 2)
	if n := l.refreshes.Load(); n != 1 {
		t.Fatalf("capture asked %d times after a tap a new picture followed, want 1 in all", n)
	}
}
