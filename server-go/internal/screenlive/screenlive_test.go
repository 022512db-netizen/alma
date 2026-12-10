package screenlive

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type clock struct{ t int64 }

func (c *clock) now() int64       { return c.t }
func (c *clock) advance(ms int64) { c.t += ms }

func newClock() *clock { return &clock{t: 1_000_000} }

func TestG201FlowNoAcks(t *testing.T) {
	c := newClock()
	f := NewFrameFlow(c.now, false)
	if !f.CanSend(0) {
		t.Fatal("can't send")
	}
	for s := int64(1); s <= 10; s++ {
		f.NoteSent(s, 140_000)
	}
	if !f.CanSend(FlowNoAckBuffer) || f.CanSend(FlowNoAckBuffer+1) {
		t.Fatal("socket queue rule")
	}
	if f.Snapshot().InFlight != 0 {
		t.Fatal("in flight without acks")
	}
}

func TestG201FlowAcks(t *testing.T) {
	c := newClock()
	f := NewFrameFlow(c.now, false)
	f.Ack(0)
	f.NoteSent(1, 100_000)
	f.NoteSent(2, 100_000)
	if f.CanSend(0) {
		t.Fatal("two in flight")
	}
	c.advance(200)
	if g := f.Ack(1); g != 0 {
		t.Fatal(g)
	}
	if !f.CanSend(0) {
		t.Fatal("after ack")
	}

	f = NewFrameFlow(newClock().now, true)
	f.NoteSent(1, 650_000)
	if f.CanSend(0) {
		t.Fatal("bytes cap")
	}

	c = newClock()
	f = NewFrameFlow(c.now, true)
	f.NoteSent(1, 10)
	f.NoteSent(2, 10)
	c.advance(100)
	f.Ack(2)
	if f.Snapshot().InFlight != 0 {
		t.Fatal("newer ack releases older")
	}

	c = newClock()
	f = NewFrameFlow(c.now, true)
	f.NoteSent(1, 10)
	f.NoteSent(2, 10)
	c.advance(FlowAckTimeoutMs - 1)
	if f.CanSend(0) {
		t.Fatal("before timeout")
	}
	c.advance(1)
	if !f.CanSend(0) || f.Snapshot().Lost != 2 {
		t.Fatalf("lost ack stalls: %+v", f.Snapshot())
	}
}

func TestG201FlowTiersAndFreezes(t *testing.T) {
	c := newClock()
	f := NewFrameFlow(c.now, true)
	seq := int64(0)
	deliver := func(ms int64) {
		seq++
		f.NoteSent(seq, 10)
		c.advance(ms)
		f.Ack(seq)
	}
	deliver(1500)
	if f.Tier() != FlowTiers[1] {
		t.Fatal(f.Tier())
	}
	deliver(1500)
	if f.Tier() != FlowTiers[1] {
		t.Fatal("stepped twice at once")
	}
	deliver(1500)
	if f.Tier() != FlowTiers[2] {
		t.Fatal(f.Tier())
	}
	for i := 0; i < 200; i++ {
		deliver(100)
	}
	if f.Tier() != FlowTiers[0] {
		t.Fatal("not back up", f.Tier())
	}

	c = newClock()
	f = NewFrameFlow(c.now, true)
	f.NoteSent(1, 10)
	c.advance(100)
	if f.Ack(1) != 0 {
		t.Fatal("first")
	}
	f.NoteSent(2, 10)
	c.advance(120)
	if f.Ack(2) != 0 {
		t.Fatal("short gap")
	}
	f.NoteSent(3, 10)
	c.advance(2600)
	if g := f.Ack(3); g != 2600 {
		t.Fatal(g)
	}
	f.Pause()
	f.NoteSent(4, 10)
	c.advance(30_000)
	if f.Ack(4) != 0 {
		t.Fatal("video gap counted")
	}
	j := f.Snapshot().JSON()
	gaps, _ := jsonx.AsObject(j.Val("gaps"))
	if gaps.Val("<250ms") != 1 || gaps.Val("<5000ms") != 1 || j.Val("worstGapMs") != int64(2600) {
		t.Fatal(j)
	}
	if got := jsonx.MarshalString(gaps); got != `{"<250ms":1,"<500ms":0,"<1000ms":0,"<2000ms":0,"<5000ms":1,"<10000ms":0,">=10000ms":0}` {
		t.Fatal(got)
	}
}

func q(maxShort float64) *VideoQuality { return &VideoQuality{MaxShort: maxShort, HasMaxShort: true} }

func TestG201VideoLimits(t *testing.T) {
	l := Limits(3024, 1964, nil, nil, false)
	if l != (VideoLimits{Edge: 2560, FPS: 30, MaxBitrate: 12e6, StartBitrate: 4e6, MinBitrate: 1e6}) {
		t.Fatal(l)
	}
	if Limits(1920, 1080, nil, nil, false).Edge != 1920 {
		t.Fatal("1080p")
	}
	if e := Limits(3024, 1964, &VideoView{1179, 2000}, nil, false).Edge; e != 1179 {
		t.Fatal(e)
	}
	if e := Limits(3024, 1964, &VideoView{300, 200}, nil, false).Edge; e != jsRound(3024*(360.0/1964)) {
		t.Fatal(e)
	}
	hd := Limits(3024, 1964, nil, &VideoQuality{FPS: 60, HasFPS: true, Kbps: 16000, HasKbps: true, MaxShort: 1440, HasMaxShort: true}, false)
	if hd != (VideoLimits{Edge: jsRound(3024 * (1440.0 / 1964)), FPS: 60, MaxBitrate: 16e6, StartBitrate: 4e6, MinBitrate: 1e6}) {
		t.Fatal(hd)
	}
	if e := Limits(5120, 2880, nil, q(0), false).Edge; e != 3840 {
		t.Fatal(e)
	}
	if e := Limits(1920, 1080, &VideoView{1900, 1060}, nil, false).Edge; e != 1920 {
		t.Fatal(e)
	}
	saver := Limits(1920, 1080, nil, &VideoQuality{Kbps: 1200, HasKbps: true, MaxShort: 720, HasMaxShort: true}, false)
	if saver.StartBitrate != 1.2e6 || saver.MinBitrate != 600_000 {
		t.Fatal(saver)
	}
	if Limits(1920, 1080, nil, &VideoQuality{FPS: 60, HasFPS: true}, true).FPS != 5 {
		t.Fatal("background")
	}

	if v := ParseVideoView(obj("w", 100.4, "h", 50.0)); v == nil || *v != (VideoView{100, 50}) {
		t.Fatal(v)
	}
	if ParseVideoView(obj("w", -1.0, "h", 50.0)) != nil {
		t.Fatal("negative")
	}
	if p := ParseVideoQuality(obj("fps", 500.0, "kbps", 10.0, "maxShort", 100.0)); p == nil || *p != (VideoQuality{FPS: 120, HasFPS: true, Kbps: 300, HasKbps: true, MaxShort: 360, HasMaxShort: true}) {
		t.Fatal(p)
	}
	if p := ParseVideoQuality(obj("maxShort", 0.0)); p == nil || *p != *q(0) {
		t.Fatal(p)
	}
	if ParseVideoQuality("x") != nil || ParseVideoQuality(obj()) != nil {
		t.Fatal("junk")
	}

	if !math.IsInf(ViewerFrameWidth(2560, 1440, nil, nil), 1) || !math.IsInf(ViewerFrameWidth(0, 0, nil, q(720)), 1) {
		t.Fatal("says nothing")
	}
	for _, c := range []struct{ w, h, ms, want float64 }{{2560, 1440, 720, 1280}, {2560, 1440, 1080, 1920}, {2560, 1440, 0, 2560}, {1080, 1920, 720, 720}} {
		if got := ViewerFrameWidth(c.w, c.h, nil, q(c.ms)); got != c.want {
			t.Fatal(c, got)
		}
	}
	if got := ViewerFrameWidth(1920, 1080, &VideoView{1179, 2000}, nil); got != 1180 {
		t.Fatal(got)
	}

	if w, qq := HandedRTCFrame(math.Inf(1), nil); w != 1920 || qq != 0.8 {
		t.Fatal(w, qq)
	}
	if w, qq := HandedRTCFrame(1280, nil); w != 1280 || qq != 0.8 {
		t.Fatal(w, qq)
	}
	if w, qq := HandedRTCFrame(ViewerFrameWidth(3840, 2160, nil, q(0)), q(0)); w != 3840 || qq != 0.92 {
		t.Fatal(w, qq)
	}
	if w, qq := HandedRTCFrame(ViewerFrameWidth(2880, 1920, nil, q(1440)), q(1440)); w != 2160 || qq != 0.92 {
		t.Fatal(w, qq)
	}
	if w, qq := HandedRTCFrame(ViewerFrameWidth(3840, 2160, nil, q(720)), q(720)); w != 1280 || qq != 0.8 {
		t.Fatal(w, qq)
	}
}

func TestG201GrabParams(t *testing.T) {
	fast, slow := FlowTier{1280, 0.55}, FlowTier{800, 0.45}
	for i, c := range []struct {
		p    GrabParams
		w, q float64
	}{
		{GrabParams{RTCConnected: true, Tier: fast, ViewerWidth: 3840, Preset: q(0)}, 3840, 0.95},
		{GrabParams{RTCConnected: true, Tier: fast, ViewerWidth: 3840, Preset: q(1440)}, 2560, 0.92},
		{GrabParams{RTCConnected: true, Tier: fast, ViewerWidth: 3840, Preset: q(1080)}, 1920, 0.88},
		{GrabParams{Tier: fast, ViewerWidth: 3840, Preset: q(0)}, 2560, 0.85},
		{GrabParams{Tier: fast, ViewerWidth: 3840, Preset: q(1440)}, 1920, 0.78},
		{GrabParams{Tier: fast, ViewerWidth: 3840, Preset: q(1080)}, 1600, 0.7},
		{GrabParams{Tier: slow, ViewerWidth: 3840, Preset: q(0)}, 800, 0.45},
		{GrabParams{RTCConnected: true, Tier: fast, ViewerWidth: 3840, Preset: q(0), LegacyCaps: true}, 1920, 0.8},
		{GrabParams{Tier: fast, ViewerWidth: 3840, Preset: q(0), LegacyCaps: true}, 1280, 0.55},
		{GrabParams{Tier: fast, ViewerWidth: math.Inf(1)}, 1280, 0.55},
	} {
		if w, qq := GrabCaptureParams(c.p); w != c.w || qq != c.q {
			t.Fatal(i, w, qq)
		}
	}
}

func TestG201BinaryFrame(t *testing.T) {
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0x01, 0x02, 0xff, 0xd9}
	pkt := EncodeBinaryFrame(42, 3840, 2160, jpeg)
	if len(pkt) != 9+len(jpeg) || pkt[0] != BinFrameMarker || binary.BigEndian.Uint32(pkt[1:]) != 42 ||
		binary.BigEndian.Uint16(pkt[5:]) != 3840 || binary.BigEndian.Uint16(pkt[7:]) != 2160 || string(pkt[9:]) != string(jpeg) {
		t.Fatal(pkt)
	}
	// Clamped as writeUInt16BE's input is.
	pkt = EncodeBinaryFrame(1<<32+7, 70000, -3, nil)
	if binary.BigEndian.Uint32(pkt[1:]) != 7 || binary.BigEndian.Uint16(pkt[5:]) != 0xffff || binary.BigEndian.Uint16(pkt[7:]) != 0 {
		t.Fatal(pkt)
	}
}

func TestG201CursorPlan(t *testing.T) {
	if p := PlanCursor(CursorState{VideoNative: true}); p != (CursorPlan{VideoCursor: true, ShotCursor: true}) {
		t.Fatal(p)
	}
	if p := PlanCursor(CursorState{PhonePointer: true, VideoNative: true, VideoHidesCursor: true}); p != (CursorPlan{PhoneDraws: true}) {
		t.Fatal(p)
	}
	if p := PlanCursor(CursorState{PhonePointer: true, VideoNative: true, ShotsHideCursor: true}); p.PhoneDraws {
		t.Fatal("chromium video keeps the cursor")
	}
	if p := PlanCursor(CursorState{PhonePointer: true, ShotsHideCursor: true}); !p.PhoneDraws || p.ShotCursor {
		t.Fatal(p)
	}
}

func TestG201CaptureErrors(t *testing.T) {
	for i, c := range []struct {
		err  error
		want CaptureError
	}{
		{&ErrDisplayAsleep{"The display is asleep"}, CaptureError{Message: "The display is asleep", Code: "display_asleep"}},
		{&CodedError{"locked", "Unlock it at the computer"}, CaptureError{Message: "Unlock it at the computer", Code: "locked"}},
		{&CodedError{"black", "Only black"}, CaptureError{Message: "Only black", Code: "black"}},
		{&HelperError{"timeout", "shot took too long", true}, CaptureError{Message: "Screen capture timed out", Code: "timeout", Retryable: true, HasRetryable: true}},
		{&HelperError{"connection_reset", "x", true}, CaptureError{Message: "Screen capture was interrupted", Code: "connection_reset", Retryable: true, HasRetryable: true}},
		{&HelperError{"helper_disconnected", "x", false}, CaptureError{Message: "The screen helper on the computer stopped", Code: "helper_disconnected", HasRetryable: true}},
		{&HelperError{"permission", "no access", false}, CaptureError{Message: "Screen capture failed: no access", Code: "permission", HasRetryable: true}},
		{fmt.Errorf("wrapped: %w", &HelperError{"timeout", "t", true}), CaptureError{Message: "Screen capture timed out", Code: "timeout", Retryable: true, HasRetryable: true}},
		{errors.New("boom"), CaptureError{Message: "Screen capture failed: boom"}},
	} {
		if got := CaptureErrorFor(c.err); got != c.want {
			t.Fatal(i, got)
		}
	}
	if !IsWindowClosed(&HelperError{Code: "window_closed", Message: "gone"}) || !IsWindowClosed(errors.New("helper: window_closed")) || IsWindowClosed(errors.New("x")) || IsWindowClosed(nil) {
		t.Fatal("window closed")
	}
}

func TestG201Scroll(t *testing.T) {
	if got := FoldScroll(PendingScroll{0.1, 0.2, 3, -10}, PendingScroll{0.15, 0.25, -1, -7.5}); got != (PendingScroll{0.15, 0.25, 2, -17.5}) {
		t.Fatal(got)
	}
	for i, c := range []struct {
		in   any
		want *ScrollInfo
	}{
		{obj("value", 0.25, "visible", 0.4), &ScrollInfo{0.25, 0.4, true}},
		{obj("value", 1.2), &ScrollInfo{Value: 1}},
		{obj("value", -0.1), &ScrollInfo{Value: 0}},
		{obj("value", 0.0, "visible", 1.0), nil},
		{nil, nil},
		{obj("value", "x"), nil},
		{obj("value", math.NaN()), nil},
		{obj("value", 0.5, "visible", 0.0), &ScrollInfo{Value: 0.5}},
	} {
		got := ParseScrollInfo(c.in)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Fatal(i, got)
		}
	}
	si := func(v, vis float64, has bool) *ScrollInfo { return &ScrollInfo{v, vis, has} }
	if !SameScrollInfo(si(0.5, 0.3, true), si(0.5002, 0.301, true)) || SameScrollInfo(si(0.5, 0.3, true), si(0.51, 0.3, true)) ||
		SameScrollInfo(si(0.5, 0, false), si(0.5, 0.3, true)) || !SameScrollInfo(nil, nil) || SameScrollInfo(nil, si(0, 0, false)) {
		t.Fatal("same")
	}
	for _, c := range []struct {
		in   *ScrollInfo
		want string
	}{{nil, `{"type":"scroll_info"}`}, {si(0.3, 0, false), `{"type":"scroll_info","value":0.3}`}, {si(0.3, 0.2, true), `{"type":"scroll_info","value":0.3,"visible":0.2}`}} {
		if got := jsonx.MarshalString(ScrollInfoMessage(c.in)); got != c.want {
			t.Fatal(got)
		}
	}
}

// A relay's round trip alone (every picture ~650ms) neither steps the
// picture down nor keeps it from climbing back (Discord: Axel Burks).
func TestFlowRelayRoundTrip(t *testing.T) {
	c := newClock()
	f := NewFrameFlow(c.now, true)
	seq := int64(0)
	deliver := func(ms int64) {
		seq++
		f.NoteSent(seq, 10)
		c.advance(ms)
		f.Ack(seq)
	}
	deliver(1500)
	deliver(1500)
	deliver(1500)
	if f.Tier() != FlowTiers[2] {
		t.Fatal("a congested link steps down", f.Tier())
	}
	for i := 0; i < 200; i++ {
		deliver(650)
	}
	if f.Tier() != FlowTiers[0] {
		t.Fatal("a relay's delay kept the picture small", f.Tier())
	}
	for i := 0; i < 50; i++ {
		deliver(1200)
	}
	if f.Tier() != FlowTiers[0] {
		t.Fatal("a steady relay delay stepped the picture down", f.Tier())
	}
}

// A held preset keeps its size and the bitrate's floor on a slow link.
func TestHeldQuality(t *testing.T) {
	q := ParseVideoQuality(obj("fps", 60.0, "kbps", 16000.0, "maxShort", 1440.0, "hold", true))
	if q == nil || !q.Hold {
		t.Fatal("hold not parsed", q)
	}
	slow := FlowTier{640, 0.4}
	if w, qq := GrabCaptureParams(GrabParams{Tier: slow, ViewerWidth: 3840, Preset: q}); w != 1920 || qq != 0.78 {
		t.Fatal("held preset stepped down", w, qq)
	}
	q.Hold = false
	if w, _ := GrabCaptureParams(GrabParams{Tier: slow, ViewerWidth: 3840, Preset: q}); w != 640 {
		t.Fatal("automatic did not step down", w)
	}
	q.Hold = true
	l := Limits(2560, 1440, nil, q, false)
	if l.MinBitrate != 8_000_000 || l.StartBitrate < l.MinBitrate {
		t.Fatal(l)
	}
	if ParseVideoQuality(obj("maxShort", 1080.0)).Hold {
		t.Fatal("hold without asking")
	}
}
