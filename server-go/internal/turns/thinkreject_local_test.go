package turns

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func g282Sent(t *testing.T) []ai.ModelMessage {
	t.Helper()
	var msgs []ai.ModelMessage
	if err := json.Unmarshal([]byte(`[
		{"role":"system","content":"sys"},
		{"role":"user","content":"q"},
		{"role":"assistant","content":[{"type":"reasoning","text":"a","providerOptions":{"anthropic":{"signature":"s1"}}},{"type":"text","text":"one"}]},
		{"role":"user","content":"q2"},
		{"role":"assistant","content":[{"type":"reasoning","text":"b","providerOptions":{"anthropic":{"signature":"s2"}}},{"type":"text","text":"two"}]},
		{"role":"assistant","content":[{"type":"reasoning","text":"c","providerOptions":{"anthropic":{"redactedData":"r3"}}}]},
		{"role":"user","content":"q3"}
	]`), &msgs); err != nil {
		t.Fatal(err)
	}
	return msgs
}

func g282Ledger(t *testing.T) {
	t.Helper()
	old := goThinkingLedger
	goThinkingLedger = newThinkingLedger()
	t.Cleanup(func() { goThinkingLedger = old })
}

func TestG282SignaturesRejectedBy(t *testing.T) {
	msgs := g282Sent(t)
	if got := strings.Join(signaturesRejectedBy(msgs, "messages.3.content.0: Invalid signature in thinking block"), ","); got != "s2,r3" {
		t.Fatal(got)
	}
	if got := strings.Join(signaturesRejectedBy(msgs, "bound to a different conversation"), ","); got != "s1,s2,r3" {
		t.Fatal(got)
	}
	if got := strings.Join(signaturesRejectedBy(msgs, "messages.9.content.0"), ","); got != "s1,s2,r3" {
		t.Fatal("out of range is the start", got)
	}
	if !isThinkingBindingRejection("x BLOCK_BINDING y") || isThinkingBindingRejection("invalid signature") {
		t.Fatal("rejection text")
	}
}

// TestG282ThinkingRetries: the refused blocks go stale in Go's ledger and
// the shell retries, twice per generation; thinking off carries over.
func TestG282ThinkingRetries(t *testing.T) {
	g282Ledger(t)
	rig := localRetryTurn(t)
	rig.tr.lastSent = g282Sent(t)
	rig.tr.thinkingDisabled = true
	buf := captureLog(t)
	refused := &nodebridge.TurnError{Name: "Error", Message: "messages.3.content.0: Invalid signature in thinking block", StatusCode: 400}
	resp := rig.finish(refused)
	if resp.EndState != "" || len(resp.GenerationError) > 0 {
		t.Fatal("a retry ends nothing", resp)
	}
	p := rig.tr.localRetry
	if p == nil || p.next.ThinkingRetries != 1 || !p.next.ThinkingDisabled || p.next.Attempt != 1 {
		t.Fatalf("plan %+v", p)
	}
	if goThinkingLedger.isStale("s1", "h") || !goThinkingLedger.isStale("s2", "h") || !goThinkingLedger.isStale("r3", "h") {
		t.Fatal("ledger")
	}
	for _, want := range []string{"[ThinkingBinding] p:m refused 2 stale thinking block(s); retrying without them",
		"[RETRY] retryable error (THINKING_BINDING_REJECTED), retry attempt 1/6"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatal(want, buf.String())
		}
	}

	// The second retry, then the third refusal ends the turn.
	rig2 := localRetryTurn(t)
	rig2.tr.lastSent = g282Sent(t)
	rig2.tr.retryState = nodebridge.TurnRetryState{ThinkingRetries: 1}
	rig2.finish(refused)
	if p := rig2.tr.localRetry; p == nil || p.next.ThinkingRetries != 2 {
		t.Fatalf("plan %+v", p)
	}
	rig3 := localRetryTurn(t)
	rig3.tr.lastSent = g282Sent(t)
	rig3.tr.retryState = nodebridge.TurnRetryState{ThinkingRetries: 2}
	if resp := rig3.finish(refused); rig3.tr.localRetry != nil || resp.EndState != "local:tu" {
		t.Fatal("ends", resp)
	}

	// Nothing sent, or the kill switch: ends.
	rig4 := localRetryTurn(t)
	if resp := rig4.finish(refused); rig4.tr.localRetry != nil || resp.EndState != "local:tu" {
		t.Fatal("nothing sent", resp)
	}
	t.Setenv("ALMA_NODE_LOCAL_THINKING_REJECT", "1")
	rig5 := localRetryTurn(t)
	rig5.tr.lastSent = g282Sent(t)
	if resp := rig5.finish(refused); rig5.tr.localRetry != nil || resp.EndState != "local:tu" {
		t.Fatal("kill switch", resp)
	}
}
