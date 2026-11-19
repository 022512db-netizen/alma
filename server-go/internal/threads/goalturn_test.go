package threads

import (
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/genreg"
)

// TestStartTurnClaimsIdle (go-bridge(goal-continue)): a turn Go starts
// itself reaches Node as a client's send does, with a turn claim; a running
// or claimed thread refuses it before anything is sent.
func TestStartTurnClaimsIdle(t *testing.T) {
	h := newCtlHarness(t)
	frame := `{"type":"generate_response","data":{"threadId":"th1","source":"goal","goalContinue":true}}`
	claim, sent, busy := h.svc.StartTurn("th1", []byte(frame))
	if !sent || busy || claim == "" {
		t.Fatalf("StartTurn idle = %q sent=%v busy=%v", claim, sent, busy)
	}
	env := h.nextMessage(t)
	if env.ClaimID != claim || env.Decision != genreg.DecisionTurn || env.ClientID != goalClientID || env.Payload != frame {
		t.Fatalf("forwarded %+v, want claim %s deciding turn from %s with the frame", env, claim, goalClientID)
	}
	if !h.svc.Busy("th1") {
		t.Fatal("the claim must make the thread Busy")
	}
	// Claimed: a second start is refused.
	if _, sent, busy := h.svc.StartTurn("th1", []byte(frame)); sent || !busy {
		t.Fatalf("StartTurn on a claimed thread: sent=%v busy=%v", sent, busy)
	}
	send(t, h.up, envelope{Type: "__alma_go", Op: "gen", Action: "set", ThreadID: "th1"})
	send(t, h.up, envelope{Type: "__alma_go", Op: "claim_end", ClaimID: claim, Outcome: "turn"})
	deadline := time.Now().Add(5 * time.Second)
	for h.gen.Claimed("th1") {
		if time.Now().After(deadline) {
			t.Fatal("claim_end did not release the claim")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Running: refused too.
	if _, sent, busy := h.svc.StartTurn("th1", []byte(frame)); sent || !busy {
		t.Fatalf("StartTurn on a running thread: sent=%v busy=%v", sent, busy)
	}
	send(t, h.up, envelope{Type: "__alma_go", Op: "gen", Action: "delete", ThreadID: "th1"})
	h.waitBusy(t, "th1", false)
}

// TestStartTurnWithoutControls: outside TURNS mode nothing is sent and the
// caller falls back to Node.
func TestStartTurnWithoutControls(t *testing.T) {
	s := &Service{}
	if claim, sent, busy := s.StartTurn("th1", []byte(`{}`)); claim != "" || sent || busy {
		t.Fatalf("StartTurn without controls = %q sent=%v busy=%v", claim, sent, busy)
	}
}
