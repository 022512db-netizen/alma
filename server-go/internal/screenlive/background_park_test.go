package screenlive

import (
	"testing"
	"time"
)

// TestScreenLiveBackgroundParks: a phone left in the background (an
// Android app keeps its socket there) had the Mac take pictures nobody saw
// for as long as it stayed, and macOS showed the screen as shared all the
// while (Discord: JoeyBase). After BackgroundPark the pump stops taking
// them; back in front, it takes one at once.
func TestScreenLiveBackgroundParks(t *testing.T) {
	r := newRig(t, twoDisplays)
	r.helper.answer = shotAnswer(jpegA, 1512, 982)
	s := r.hub.Open(r.conn, Options{})
	t.Cleanup(s.Close)
	shots := func() int { return len(r.helper.of("shot_display")) }
	idle := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return !s.pumpBusy
	}
	run := func(d time.Duration) {
		for end := d; end > 0; end -= jpegInterval {
			r.clock.advance(jpegInterval)
			settle(t, "pump idle", idle)
		}
	}
	r.clock.advance(0)
	settle(t, "first frame", func() bool { return len(r.conn.sent("frame")) >= 1 })
	run(time.Second)
	if shots() < 4 {
		t.Fatalf("only %d shots in front", shots())
	}

	s.Message([]byte(`{"type":"rtc_quality","background":true}`))
	bg := shots()
	run(BackgroundPark - time.Second)
	before := shots()
	if before < bg+10 {
		t.Fatalf("only %d shots in the background before BackgroundPark", before-bg)
	}
	run(2 * time.Second)
	parked := shots()
	run(30 * time.Second)
	if got := shots(); got != parked {
		t.Fatalf("%d shots after the phone was in the background for %s", got-parked, BackgroundPark+32*time.Second)
	}

	s.Message([]byte(`{"type":"rtc_quality","background":false}`))
	r.clock.advance(0)
	settle(t, "a shot once back", func() bool { return shots() > parked })
	run(time.Second)
	if shots() < parked+4 {
		t.Fatalf("only %d shots back in front", shots()-parked)
	}
}
