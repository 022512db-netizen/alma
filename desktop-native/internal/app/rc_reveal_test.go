package app

import "testing"

// A remote chat never waits for the launch reveal: it is drawn in a window
// this computer's App already revealed, and the gate that ends the wait
// runs on that App only — the picked computer's chat sat blank for
// frRevealBootGrace, then faded in, on every first switch.
func TestRcRemoteChatNotHiddenByLaunchReveal(t *testing.T) {
	prev := frRevealBootAuto
	frRevealBootAuto = func() bool { return true }
	defer func() { frRevealBootAuto = prev }()

	root := New()
	kid := New()
	kid.rc.parent, kid.rc.host = root, "mini"
	defer func() {
		cgRevealMu.Lock()
		delete(cgRevealStates, root)
		delete(cgRevealStates, kid)
		cgRevealMu.Unlock()
	}()

	if st := kid.cgReveal(); st.hidden || !st.boot.IsZero() {
		t.Fatalf("remote chat starts hidden for the launch gate: %+v", *st)
	}
	if st := root.cgReveal(); !st.hidden || st.boot.IsZero() {
		t.Fatalf("this computer's window should still wait for its launch gate: %+v", *st)
	}
}
