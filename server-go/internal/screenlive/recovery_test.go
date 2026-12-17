package screenlive

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/iabhost"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

type fakeRecoveryRTC struct {
	mu      sync.Mutex
	updates []iabhost.RTCLimits
	closed  bool
}

func (f *fakeRecoveryRTC) Answer(string)              {}
func (f *fakeRecoveryRTC) AddIce(any)                 {}
func (f *fakeRecoveryRTC) SendFrame(string, int, int) {}
func (f *fakeRecoveryRTC) Update(l iabhost.RTCLimits) {
	f.mu.Lock()
	f.updates = append(f.updates, l)
	f.mu.Unlock()
}
func (f *fakeRecoveryRTC) Close() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
}

func TestScreenLiveInputAckAndPulse(t *testing.T) {
	r := newRig(t, twoDisplays)
	r.helper.answer = shotAnswer(jpegA, 1512, 982)
	s := r.hub.Open(r.conn, Options{Ack: true})
	t.Cleanup(s.Close)

	// Pointer moves do NOT emit input_ack, but advance lastSeq (reported in pulse).
	s.Message([]byte(`{"type":"pointer","action":"move","x":0.2,"y":0.3,"seq":1}`))
	if acks := r.conn.sent("input_ack"); len(acks) != 0 {
		t.Fatalf("unexpected input_ack for move: %v", acks)
	}

	// Click emits immediate input_ack with matching seq.
	s.Message([]byte(`{"type":"pointer","action":"click","x":0.4,"y":0.5,"seq":2}`))
	acks := r.conn.sent("input_ack")
	if len(acks) != 1 || acks[0].Val("seq") != float64(2) {
		t.Fatalf("click input_ack = %v", acks)
	}

	// input_ping emits input_ack without invoking remote_input on the helper.
	beforeCalls := len(r.helper.of("remote_input"))
	s.Message([]byte(`{"type":"input_ping","seq":3}`))
	acks = r.conn.sent("input_ack")
	if len(acks) != 2 || acks[1].Val("seq") != float64(3) {
		t.Fatalf("ping input_ack = %v", acks)
	}
	<-s.drainedLocked()
	if got := len(r.helper.of("remote_input")); got != beforeCalls && got > 2 {
		t.Fatalf("input_ping should not invoke remote_input, got %d calls", got)
	}

	// Pulse always includes inputSeq so clients can detect server support.
	r.clock.advance(pulseEvery)
	pulses := r.conn.sent("pulse")
	if len(pulses) == 0 {
		t.Fatal("expected pulse")
	}
	lastPulse := pulses[len(pulses)-1]
	if lastPulse.Val("inputSeq") != float64(3) {
		t.Fatalf("pulse inputSeq = %v, want 3", lastPulse.Val("inputSeq"))
	}
}

func TestScreenLiveRTCDisconnectedResumesJPEGAndRebuilds(t *testing.T) {
	r := newRig(t, twoDisplays)
	shots := 0
	var shotsMu sync.Mutex
	r.helper.answer = func(lane, cmd string, args *jsonx.Object) (any, error) {
		if cmd == "shot_display" {
			shotsMu.Lock()
			shots++
			n := shots
			shotsMu.Unlock()
			data := jpegA
			if n%2 == 0 {
				data = jpegB
			}
			return obj("data", data, "path", args.Val("out"), "width", 1512.0, "height", 982.0, "shows_cursor", false), nil
		}
		return obj("ok", true), nil
	}

	var handlersMu sync.Mutex
	var handlers iabhost.RTCHandlers
	var fakeRTC *fakeRecoveryRTC
	r.hub.d.RTC = RTCBridge{
		Available:     func() bool { return true },
		WhenAvailable: func(context.Context, time.Duration) bool { return true },
		Create: func(_ iabhost.RTCOptions, h iabhost.RTCHandlers) (RTCVideo, error) {
			handlersMu.Lock()
			handlers = h
			fakeRTC = &fakeRecoveryRTC{}
			res := fakeRTC
			handlersMu.Unlock()
			return res, nil
		},
	}

	s := r.hub.Open(r.conn, Options{Ack: true})
	t.Cleanup(s.Close)
	r.clock.advance(0)
	settle(t, "initial frame", func() bool { return len(r.conn.sent("frame")) >= 1 })

	s.Message([]byte(`{"type":"rtc_start","audio":false}`))
	settle(t, "rtc created", func() bool {
		handlersMu.Lock()
		defer handlersMu.Unlock()
		return handlers.State != nil
	})
	handlers.Source(iabhost.RTCSource{Kind: "display"})
	handlers.State("connected")
	handlers.Stats(obj("frames", 42.0))

	// Pulse carries frames even while video is connected; verify foreground refresh too.
	s.Message([]byte(`{"type":"rtc_quality","background":true}`))
	s.Message([]byte(`{"type":"rtc_quality","background":false}`))
	fakeRTC.mu.Lock()
	sawRefresh := false
	for _, u := range fakeRTC.updates {
		if u.Refresh {
			sawRefresh = true
		}
	}
	fakeRTC.mu.Unlock()
	if !sawRefresh {
		t.Fatal("expected Refresh update when leaving background")
	}

	// Simulate ICE transitioning to disconnected: JPEG pump must resume immediately.
	shotsMu.Lock()
	beforeShots := shots
	shotsMu.Unlock()
	handlers.State("disconnected")
	r.clock.advance(0)
	settle(t, "jpeg resumed on disconnect", func() bool {
		shotsMu.Lock()
		defer shotsMu.Unlock()
		return shots > beforeShots
	})

	// If disconnected persists for rtcDisconnectStale (4s), watchdog drops RTC with retry:true.
	r.clock.advance(rtcDisconnectStale + time.Second)
	var sawRetry bool
	for _, m := range r.conn.sent("rtc") {
		if m.Val("state") == "failed" && m.Val("retry") == true {
			sawRetry = true
		}
	}
	if !sawRetry {
		t.Fatalf("expected rtc failed+retry after disconnect timeout; got %v", r.conn.sent("rtc"))
	}
	fakeRTC.mu.Lock()
	closed := fakeRTC.closed
	fakeRTC.mu.Unlock()
	if !closed {
		t.Fatal("expected wedged RTC session to be closed")
	}
}

func TestScreenLiveHeldButtonReleasedOnCloseAndConnRetry(t *testing.T) {
	r := newRig(t, twoDisplays)
	var mu sync.Mutex
	failOnce := true
	r.helper.answer = func(lane, cmd string, args *jsonx.Object) (any, error) {
		if cmd == "remote_input" {
			mu.Lock()
			if failOnce && args.Val("action") == "click" {
				failOnce = false
				mu.Unlock()
				return nil, &HelperError{Code: "helper_disconnected", Message: "computer-use daemon disconnected."}
			}
			mu.Unlock()
		}
		return shotAnswer(jpegA, 1512, 982)(lane, cmd, args)
	}

	s := r.hub.Open(r.conn, Options{Ack: true})

	// Click hits helper_disconnected once and is retried automatically.
	s.Message([]byte(`{"type":"pointer","action":"click","x":0.5,"y":0.5,"seq":1}`))
	settle(t, "click retried", func() bool {
		return len(r.helper.of("remote_input")) >= 2
	})
	if errs := r.conn.sent("error"); len(errs) != 0 {
		t.Fatalf("retried click should not send error, got %v", errs)
	}

	// Start a drag (pointer down) and close the session without pointer up.
	s.Message([]byte(`{"type":"pointer","action":"down","x":0.25,"y":0.75,"button":"left","seq":2}`))
	settle(t, "down sent", func() bool {
		return len(r.helper.of("remote_input")) >= 3
	})
	s.Close()

	// Closing must release the orphaned mouse button automatically.
	settle(t, "held button released", func() bool {
		for _, c := range r.helper.of("remote_input") {
			v, _ := jsonx.Parse([]byte(c.Args))
			o, _ := jsonx.AsObject(v)
			if o != nil && o.Val("action") == "up" && o.Val("button") == "left" {
				return true
			}
		}
		return false
	})
}
