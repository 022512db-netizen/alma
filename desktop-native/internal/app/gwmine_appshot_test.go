package app

import "testing"

// The second appshot of a session quit the app: the first flight had
// landed (gwmFlyView closed its done), and the next shot closed that
// done again while superseding it — "close of nil channel".
func TestGwmFlyEndTwiceAfterLanding(t *testing.T) {
	done := make(chan struct{})
	f := &gwmFly{done: done}
	gwmFlyEnd(f) // the flight lands (gwmFlyView at p >= 1)
	select {
	case <-done:
	default:
		t.Fatal("done not closed when the flight landed")
	}
	gwmFlyEnd(f)   // the next shot supersedes the landed flight
	gwmFlyEnd(nil) // the first shot of a session has none
}

// A shot taken mid-flight ends the flight it replaces.
func TestGwmFlyEndMidFlight(t *testing.T) {
	done := make(chan struct{})
	f := &gwmFly{done: done}
	gwmFlyEnd(f)
	if f.done != nil {
		t.Fatal("done kept after the flight ended")
	}
	if _, open := <-done; open {
		t.Fatal("done still open")
	}
}
