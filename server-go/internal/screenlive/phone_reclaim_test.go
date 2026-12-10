package screenlive

import (
	"testing"
	"time"
)

// A phone whose display another phone took asks for it back when used
// again (Discord: EC, 2026-12-10; screen-phone-display.test.ts).
func TestPhoneDisplayReclaim(t *testing.T) {
	t0 := time.Unix(0, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	var r PhoneDisplayReclaim
	if got := r.OnInput(true, at(0)); got != "pass" {
		t.Fatal(got)
	}
	r.Lost(PhoneDisplayTaken)
	for i, c := range []struct {
		use  bool
		ms   int
		want string
	}{{false, 1000, "pass"}, {true, 1000, "ask"}, {true, 1500, "hold"}, {false, 1600, "hold"}, {true, 3999, "hold"}, {true, 4000, "ask"}} {
		if got := r.OnInput(c.use, at(c.ms)); got != c.want {
			t.Fatalf("%d: %s, want %s", i, got, c.want)
		}
	}
	r.Reset()
	if got := r.OnInput(true, at(4100)); got != "pass" {
		t.Fatal(got)
	}
	var gone PhoneDisplayReclaim
	gone.Lost(PhoneDisplayGone)
	if got := gone.OnInput(true, at(0)); got != "pass" {
		t.Fatal(got)
	}
}

func TestPhoneDisplayReclaimedOnTap(t *testing.T) {
	r, pb := phoneRig(t)
	s1 := r.hub.Open(r.conn, Options{})
	t.Cleanup(s1.Close)
	c2 := &fakeConn{}
	s2 := r.hub.Open(c2, Options{})
	t.Cleanup(s2.Close)
	s1.Message(phoneMsg(430, 932))
	settle(t, "first phone's", statusWith(r.conn, "phoneDisplay", true))
	s2.Message(phoneMsg(390, 844))
	settle(t, "second phone's", statusWith(c2, "phoneDisplay", true))
	settle(t, "first lost it", statusWith(r.conn, "phoneDisplayError", PhoneDisplayTaken))
	inputs := len(r.helper.of("remote_input"))
	// The first phone is used again: its display comes back at its shape,
	// and the tap that asked is not delivered onto the other phone's.
	s1.Message([]byte(`{"type":"pointer","action":"click","x":0.5,"y":0.5}`))
	settle(t, "first's again", statusWith(r.conn, "phoneDisplay", true))
	settle(t, "second lost it", statusWith(c2, "phoneDisplayError", PhoneDisplayTaken))
	if c := pb.list(); len(c) != 3 || c[2] != "screen-1 430x932" {
		t.Fatal(c)
	}
	if o := lastStatus(r.conn); o.Val("width") != float64(860) || o.Has("phoneDisplayError") {
		t.Fatalf("first %v", o)
	}
	if n := len(r.helper.of("remote_input")); n != inputs {
		t.Fatalf("tap delivered: %d → %d", inputs, n)
	}
	// Shown again, its taps land as before.
	r.clock.advance(PhoneReclaimGap)
	s1.Message([]byte(`{"type":"pointer","action":"click","x":0.5,"y":0.5}`))
	settle(t, "tap lands", func() bool { return len(r.helper.of("remote_input")) > inputs })
	if c := pb.list(); len(c) != 3 {
		t.Fatal(c)
	}
}
