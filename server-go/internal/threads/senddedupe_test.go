package threads

import (
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/genreg"
)

const dedupeFrame = `{"type":"generate_response","data":{"threadId":"th1","userMessage":{"role":"user","parts":[{"type":"text","text":"do it"}]},"userMessageMetadata":{"optimisticId":"optimistic-1795488528634"}}}`

func TestSendKeyOf(t *testing.T) {
	cases := []struct {
		frame string
		want  string // optimistic id; "" = not a send to dedupe
	}{
		{dedupeFrame, "optimistic-1795488528634"},
		{`{"type":"steer_generation","data":{"threadId":"th1","userMessage":{"role":"user","parts":[]},"userMessageMetadata":{"optimisticId":" o1 "}}}`, "o1"},
		{`{"type":"generate_response","data":{"threadId":"th1","userMessage":{"role":"user","parts":[]}}}`, ""},
		{`{"type":"generate_response","data":{"threadId":"th1","userMessage":{"role":"user","parts":[]},"userMessageMetadata":{"optimisticId":7}}}`, ""},
		{`{"type":"generate_response","data":{"threadId":"th1","userMessage":{"role":"user","parts":[]},"replaceMessageId":"m1","userMessageMetadata":{"optimisticId":"o1"}}}`, ""},
		{`{"type":"generate_response","data":{"threadId":"th1","userMessage":{"role":"user","parts":[]},"retryOfMessageId":"m1","userMessageMetadata":{"optimisticId":"o1"}}}`, ""},
		{`{"type":"generate_response","data":{"threadId":"th1","userMessage":{"role":"user","parts":[]},"regenerate":true,"userMessageMetadata":{"optimisticId":"o1"}}}`, ""},
		{`{"type":"generate_response","data":{"threadId":"th1","userMessage":null,"userMessageMetadata":{"optimisticId":"o1"}}}`, ""},
		{`{"type":"stop_generation","data":{"threadId":"th1","userMessageMetadata":{"optimisticId":"o1"}}}`, ""},
		{`{"type":"generate_response","data":{"userMessage":{"role":"user","parts":[]},"userMessageMetadata":{"optimisticId":"o1"}}}`, ""},
	}
	for _, c := range cases {
		k, ok := sendKeyOf([]byte(c.frame))
		if ok != (c.want != "") || k.optimisticID != c.want {
			t.Errorf("%s: key %+v %v, want %q", c.frame, k, ok, c.want)
		}
	}
}

func TestSendDedupeTTL(t *testing.T) {
	now := time.Unix(1000, 0)
	d := &sendDedupe{now: func() time.Time { return now }}
	k := sendKey{"th1", "o1"}
	d.take(k, "c1")
	if !d.seen(k) {
		t.Fatal("a taken send is seen")
	}
	now = now.Add(sendDedupeTTL + time.Second)
	if d.seen(k) {
		t.Fatal("a send past the TTL is new again")
	}
}

// TestSendDedupeBusyNodeTurn (Discord: pseudoyu): the client resends the
// frame of a send whose turn is still preparing in Node, twice. Only the
// first is claimed; the repeats reach Node unclaimed (no fold decision, no
// claim holding the thread), where Node's handler drops them and re-acks.
func TestSendDedupeBusyNodeTurn(t *testing.T) {
	h := newCtlHarness(t)
	h.write(t, dedupeFrame)
	first := h.nextMessage(t)
	if first.ClaimID == "" || first.Decision != genreg.DecisionTurn {
		t.Fatalf("first send: claim %q decision %q, want a turn claim", first.ClaimID, first.Decision)
	}
	// Node's prepare registers the generation; the claim is still open (slow prepare).
	send(t, h.up, envelope{Type: "__alma_go", Op: "gen", Action: "set", ThreadID: "th1"})
	for i := 0; i < 2; i++ {
		h.write(t, dedupeFrame)
		env := h.nextMessage(t)
		if env.ClaimID != "" || env.Decision != "" || env.Entered != nil {
			t.Fatalf("repeat %d: claim %q decision %q entered %v, want none", i+1, env.ClaimID, env.Decision, env.Entered)
		}
	}
	send(t, h.up, envelope{Type: "__alma_go", Op: "claim_end", ClaimID: first.ClaimID, Outcome: "turn"})
	deadline := time.Now().Add(5 * time.Second)
	for h.gen.Claimed("th1") {
		if time.Now().After(deadline) {
			t.Fatal("a repeat left a claim on the thread")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// A different message on the busy thread still folds.
	h.write(t, `{"type":"generate_response","data":{"threadId":"th1","userMessage":{"role":"user","parts":[]},"userMessageMetadata":{"optimisticId":"optimistic-2"}}}`)
	if env := h.nextMessage(t); env.ClaimID == "" || env.Decision != genreg.DecisionFold {
		t.Fatalf("a new send: claim %q decision %q, want a fold claim", env.ClaimID, env.Decision)
	}
}

// TestSendDedupeGoTurn: on a Go turn the first send is a steer served in Go;
// its repeats are never served again (no second steer row) and go to Node
// unclaimed.
func TestSendDedupeGoTurn(t *testing.T) {
	h := newCtlHarness(t)
	h.own(t)
	h.write(t, dedupeFrame)
	h.log.waitFor(t, "steer u1 generate_response")
	h.write(t, dedupeFrame)
	h.write(t, dedupeFrame)
	for i := 0; i < 2; i++ {
		if env := h.nextMessage(t); env.ClaimID != "" {
			t.Fatalf("repeat %d claimed (%q)", i+1, env.ClaimID)
		}
	}
	steers := 0
	for _, ev := range h.log.snapshot() {
		if ev == "steer u1 generate_response" {
			steers++
		}
	}
	if steers != 1 {
		t.Fatalf("%d steers served for one send, want 1: %v", steers, h.log.snapshot())
	}
}

// TestSendDedupeAfterError: a send Node failed (claim_end "error") wrote
// nothing; its resend is a new send, claimed again.
func TestSendDedupeAfterError(t *testing.T) {
	h := newCtlHarness(t)
	h.write(t, dedupeFrame)
	first := h.nextMessage(t)
	send(t, h.up, envelope{Type: "__alma_go", Op: "claim_end", ClaimID: first.ClaimID, Outcome: "error"})
	deadline := time.Now().Add(5 * time.Second)
	for h.gen.Claimed("th1") {
		if time.Now().After(deadline) {
			t.Fatal("claim_end did not release the claim")
		}
		time.Sleep(5 * time.Millisecond)
	}
	h.write(t, dedupeFrame)
	if env := h.nextMessage(t); env.ClaimID == "" || env.Decision != genreg.DecisionTurn {
		t.Fatalf("resend after an error: claim %q decision %q, want a turn claim", env.ClaimID, env.Decision)
	}
}
