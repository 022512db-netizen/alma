package herdr

// ScreenLive and SimulatorLive against a fake host that speaks origin's
// signalling (electron/iab-rtc-bridge.ts): rtc_start → an H.264 offer
// with an 'input' data channel, trickled candidates, rtc_answer, then
// keyframes; rtc_stop ends it.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type rtcFakeHost struct {
	t      *testing.T
	srv    *httptest.Server
	status map[string]any
	video  *RTCFakeVideo

	mu  sync.Mutex
	got []map[string]any // socket messages from the client
	ws  *websocket.Conn
}

func newRTCFakeHost(t *testing.T, path string, status map[string]any) *rtcFakeHost {
	h := &rtcFakeHost{t: t, status: status}
	h.video = &RTCFakeVideo{
		Send:    func(msg map[string]any) { h.send(context.Background(), msg) },
		OnError: func(err error) { t.Errorf("host: %v", err) },
	}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		h.serve(r.Context(), ws)
	}))
	t.Cleanup(func() {
		h.video.Close()
		h.srv.Close()
	})
	return h
}

func (h *rtcFakeHost) backend() *Backend {
	return &Backend{HostID: LocalHostID, Base: h.srv.URL, HTTP: http.DefaultClient}
}

func (h *rtcFakeHost) send(ctx context.Context, msg map[string]any) {
	b, _ := json.Marshal(msg)
	h.mu.Lock()
	ws := h.ws
	h.mu.Unlock()
	if ws != nil {
		_ = ws.Write(ctx, websocket.MessageText, b)
	}
}

func (h *rtcFakeHost) serve(ctx context.Context, ws *websocket.Conn) {
	h.mu.Lock()
	h.ws = ws
	h.mu.Unlock()
	h.send(ctx, h.status)
	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var msg map[string]any
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		h.mu.Lock()
		h.got = append(h.got, msg)
		h.mu.Unlock()
		if msg["type"] == "input_ping" {
			h.send(ctx, map[string]any{"type": "input_ack", "seq": msg["seq"]})
		}
		if !h.video.Handle(msg) && msg["type"] == "frame" {
			h.send(ctx, map[string]any{"type": "frame", "data": base64.StdEncoding.EncodeToString([]byte("still"))})
		}
	}
}

func (h *rtcFakeHost) count(typ string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, m := range h.got {
		if m["type"] == typ {
			n++
		}
	}
	return n
}

func (h *rtcFakeHost) channelCount(typ string) int {
	n := 0
	for _, m := range h.video.Input() {
		if m["type"] == typ {
			n++
		}
	}
	return n
}

func rtcWaitFor(t *testing.T, what string, d time.Duration, ok func() bool, hosts ...*rtcFakeHost) {
	t.Helper()
	end := time.Now().Add(d)
	for !ok() {
		if time.Now().After(end) {
			for _, h := range hosts {
				h.mu.Lock()
				var types []string
				for _, m := range h.got {
					if m["type"] != "rtc_ice" {
						types = append(types, m["type"].(string))
					}
				}
				h.mu.Unlock()
				t.Logf("host got %v", types)
			}
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// rtcFakeDecoder makes a 64×48 frame of each keyframe, so the signalling
// tests run where there is no real decoder.
type rtcFakeDecoder struct{}

func (rtcFakeDecoder) Decode(au []byte, frames *rtcFrames) error {
	var u rtcAU
	u.split(au)
	if !u.key {
		return errRTCNeedKey
	}
	frames.back(64, 48)
	frames.publish()
	return nil
}
func (rtcFakeDecoder) Close() {}

// rtcUseDecoder runs the test with a fake decoder unless real is set and
// there is a real one, and with short timers.
func rtcUseDecoder(t *testing.T, real bool) bool {
	prevNew, prevSup := rtcNewDecoder, rtcSupportedF
	prevW, prevR := rtcWatchdog, rtcRetryUnit
	real = real && RTCVideoSupported()
	if !real {
		rtcNewDecoder = func() (rtcDecoder, error) { return rtcFakeDecoder{}, nil }
	}
	rtcSupportedF = func() bool { return true }
	rtcWatchdog, rtcRetryUnit = 4*time.Second, 200*time.Millisecond
	t.Cleanup(func() {
		rtcNewDecoder, rtcSupportedF = prevNew, prevSup
		rtcWatchdog, rtcRetryUnit = prevW, prevR
	})
	return real
}

func TestRTCScreenVideo(t *testing.T) {
	real := rtcUseDecoder(t, true)
	rtcWatchdog = 20 * time.Second // a loaded machine connects slowly
	t.Logf("real decoder: %v", real)
	h := newRTCFakeHost(t, "/ws/screen", map[string]any{"type": "status", "bound": true, "width": 64, "height": 48})
	l := NewScreenLive(h.backend(), nil, nil)
	defer l.Close()
	rtcWaitFor(t, "video", 20*time.Second, func() bool { return l.State().Video }, h)
	if h.count("rtc_start") != 1 || h.count("rtc_answer") != 1 {
		t.Fatalf("start %d answer %d", h.count("rtc_start"), h.count("rtc_answer"))
	}
	img, seq := l.VideoFrame()
	if img == nil || seq == 0 || img.Rect.Dx() != 64 || img.Rect.Dy() != 48 {
		t.Fatalf("frame %v %d", img, seq)
	}
	if real {
		// The real decoder: the frames are the host's colours.
		o := img.PixOffset(32, 24)
		r, g, b := img.Pix[o], img.Pix[o+1], img.Pix[o+2]
		if !(r > 200 && g < 70 && b < 70) && !(b > 200 && r < 70 && g < 70) {
			t.Fatalf("pixel %d,%d,%d", r, g, b)
		}
	}
	rtcWaitFor(t, "more frames", 5*time.Second, func() bool { _, s := l.VideoFrame(); return s > seq+2 })
	// Stills are ignored while video plays.
	h.send(context.Background(), map[string]any{"type": "frame", "data": base64.StdEncoding.EncodeToString([]byte("x"))})
	time.Sleep(100 * time.Millisecond)
	if st := l.State(); st.Still != nil {
		t.Fatal("a still replaced the video")
	}
	// Input goes over the data channel.
	rtcWaitFor(t, "input channel", 5*time.Second, func() bool {
		l.Key("a")
		time.Sleep(20 * time.Millisecond)
		return h.channelCount("key") > 0
	})
	if h.count("key") != 0 {
		// Keys sent before the channel opened went over the socket.
		t.Logf("%d keys over the socket before the channel opened", h.count("key"))
	}
	l.Close()
	rtcWaitFor(t, "rtc_stop", 3*time.Second, func() bool { return h.count("rtc_stop") == 1 })
}

// The host reports a failure: stop, then try again after rtcRetryUnit.
func TestRTCScreenRetriesAfterFailure(t *testing.T) {
	rtcUseDecoder(t, false)
	rtcWatchdog = 20 * time.Second
	h := newRTCFakeHost(t, "/ws/screen", map[string]any{"type": "status", "bound": true, "width": 64, "height": 48})
	h.video.Fail = true
	l := NewScreenLive(h.backend(), nil, nil)
	defer l.Close()
	rtcWaitFor(t, "rtc_stop", 10*time.Second, func() bool { return h.count("rtc_stop") == 1 })
	rtcWaitFor(t, "second start", 5*time.Second, func() bool { return h.count("rtc_start") == 2 })
	rtcWaitFor(t, "video", 20*time.Second, func() bool { return l.State().Video }, h)
}

// A host that refuses video before any offer (no encoder or bridge yet,
// the session failed to start) is asked again, slowly once the attempts
// are spent, and video plays once it can (Discord: xiaoyumuxi, a Windows
// host stuck on stills). The stills say why meanwhile, and a pulse times
// the socket.
func TestRTCScreenRetriesWhenHostRefuses(t *testing.T) {
	rtcUseDecoder(t, false)
	prevSlow := rtcSlowRetry
	rtcSlowRetry = 300 * time.Millisecond
	t.Cleanup(func() { rtcSlowRetry = prevSlow })
	for _, state := range []string{"unavailable", "failed"} {
		t.Run(state, func(t *testing.T) {
			h := newRTCFakeHost(t, "/ws/screen", map[string]any{"type": "status", "bound": true, "width": 64, "height": 48})
			h.video.FailStart = rtcAttempts + 1 // past the fast attempts
			h.video.StartState = state
			l := NewScreenLive(h.backend(), nil, nil)
			defer l.Close()
			rtcWaitFor(t, "a refused start", 5*time.Second, func() bool { return l.Link().VideoWhy != "" })
			if why := l.Link().VideoWhy; why != state {
				t.Fatalf("why = %q, want %q", why, state)
			}
			h.send(context.Background(), map[string]any{"type": "pulse", "frames": 0})
			rtcWaitFor(t, "socket rtt", 3*time.Second, func() bool { return l.Link().SocketRTTMs > 0 })
			rtcWaitFor(t, "video after the refusals", 30*time.Second, func() bool { return l.State().Video }, h)
			if n := h.count("rtc_start"); n != rtcAttempts+2 {
				t.Fatalf("%d starts, want %d", n, rtcAttempts+2)
			}
			if why := l.Link().VideoWhy; why != "" {
				t.Fatalf("why = %q with video", why)
			}
		})
	}
}

// Video that never plays: the watchdog stops it and the stills stay,
// without another attempt.
func TestRTCSimulatorWatchdog(t *testing.T) {
	rtcUseDecoder(t, false)
	h := newRTCFakeHost(t, "/ws/simulator/SIM-1", map[string]any{"type": "status", "state": "live", "name": "iPhone"})
	h.video.NoVideo = true
	l := NewSimulatorLive(h.backend(), "SIM-1", nil)
	defer l.Close()
	rtcWaitFor(t, "answer", 10*time.Second, func() bool { return h.count("rtc_answer") == 1 })
	rtcWaitFor(t, "rtc_stop", 8*time.Second, func() bool { return h.count("rtc_stop") == 1 })
	// The simulator asks for a still; it shows.
	rtcWaitFor(t, "still", 3*time.Second, func() bool { return string(l.State().Still) == "still" })
	time.Sleep(600 * time.Millisecond)
	if n := h.count("rtc_start"); n != 1 {
		t.Fatalf("%d starts after the watchdog", n)
	}
	if l.State().Video {
		t.Fatal("video after the watchdog")
	}
	// Input falls back to the socket.
	l.Text("hi")
	rtcWaitFor(t, "text over the socket", 3*time.Second, func() bool { return h.count("text") == 1 })
}

// Without a decoder, video is never asked for.
func TestRTCNoDecoderKeepsStills(t *testing.T) {
	prev := rtcSupportedF
	rtcSupportedF = func() bool { return false }
	t.Cleanup(func() { rtcSupportedF = prev })
	h := newRTCFakeHost(t, "/ws/screen", map[string]any{"type": "status", "bound": true})
	l := NewScreenLive(h.backend(), nil, nil)
	defer l.Close()
	rtcWaitFor(t, "live", 5*time.Second, func() bool { return l.State().Phase == ScreenLivePhase })
	l.Key("a")
	rtcWaitFor(t, "key over the socket", 3*time.Second, func() bool { return h.count("key") == 1 })
	if h.count("rtc_start") != 0 {
		t.Fatal("rtc_start without a decoder")
	}
}

func TestRTCIceServers(t *testing.T) {
	got := rtcIceServers([]any{
		map[string]any{"urls": "stun:a"},
		map[string]any{"urls": []any{"turn:b", "turns:c"}, "username": "u", "credential": "p"},
		map[string]any{"urls": []any{}},
		"junk",
	})
	if len(got) != 2 || got[0].URLs[0] != "stun:a" || strings.Join(got[1].URLs, ",") != "turn:b,turns:c" || got[1].Username != "u" || got[1].Credential != "p" {
		t.Fatalf("%+v", got)
	}
}

// The mouse here is the pointer: the screen is told so once a connection
// is bound, and its answer (pointer) says whether it left its own cursor
// out of the picture; until then this computer's is hidden over it.
func TestScreenLiveMouseMode(t *testing.T) {
	prev := rtcSupportedF
	rtcSupportedF = func() bool { return false }
	t.Cleanup(func() { rtcSupportedF = prev })
	h := newRTCFakeHost(t, "/ws/screen", map[string]any{"type": "status", "bound": true})
	l := NewScreenLive(h.backend(), nil, nil)
	defer l.Close()
	rtcWaitFor(t, "mouse_mode", 5*time.Second, func() bool { return h.count("mouse_mode") == 1 })
	if l.State().LocalPointer {
		t.Fatal("local pointer before the screen said so")
	}
	h.send(context.Background(), map[string]any{"type": "pointer", "phone": true})
	rtcWaitFor(t, "pointer", 3*time.Second, func() bool { return l.State().LocalPointer })
	// Another status on the same connection doesn't ask again.
	h.send(context.Background(), map[string]any{"type": "status", "bound": true})
	time.Sleep(100 * time.Millisecond)
	if n := h.count("mouse_mode"); n != 1 {
		t.Fatalf("mouse_mode sent %d times", n)
	}
	h.send(context.Background(), map[string]any{"type": "pointer", "phone": false})
	rtcWaitFor(t, "remote pointer", 3*time.Second, func() bool { return !l.State().LocalPointer })
}

// A minimized window: the host is told nobody looks (rtc_quality
// background) once, and again when someone does (starryard).
func TestRTCScreenBackground(t *testing.T) {
	rtcUseDecoder(t, false)
	rtcWatchdog = 20 * time.Second
	h := newRTCFakeHost(t, "/ws/screen", map[string]any{"type": "status", "bound": true, "width": 64, "height": 48})
	l := NewScreenLive(h.backend(), nil, nil)
	defer l.Close()
	rtcWaitFor(t, "video", 20*time.Second, func() bool { return l.State().Video }, h)
	l.SetBackground(false)
	l.SetBackground(true)
	l.SetBackground(true)
	rtcWaitFor(t, "background", 3*time.Second, func() bool { return h.count("rtc_quality") == 1 })
	l.SetBackground(false)
	rtcWaitFor(t, "foreground", 3*time.Second, func() bool { return h.count("rtc_quality") == 2 })
	h.mu.Lock()
	var bg []any
	for _, m := range h.got {
		if m["type"] == "rtc_quality" {
			bg = append(bg, m["background"])
		}
	}
	h.mu.Unlock()
	if len(bg) != 2 || bg[0] != true || bg[1] != false {
		t.Fatalf("background messages %v", bg)
	}
}
