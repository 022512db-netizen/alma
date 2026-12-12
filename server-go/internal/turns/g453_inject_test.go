package turns

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestG453InjectParts: send-photo's parts reach only the Node-less turn
// streaming the named message, and queue after what it already holds.
func TestG453InjectParts(t *testing.T) {
	t.Setenv("ALMA_NODE_GEN_LOCAL_BRIDGE", "")
	if !localBridgeInGo() {
		t.Skip("local rows off in this build")
	}
	live := &turn{p: &nodebridge.TurnPrepareResponse{ThreadID: "th", NodeLess: true}, storageID: "m1"}
	r := &Runner{turns: map[string]*turn{
		"node": {p: &nodebridge.TurnPrepareResponse{ThreadID: "nd"}, storageID: "m9"},
		"go":   live,
	}}
	if id, ok := r.NodeLessTurn("th"); !ok || id != "m1" {
		t.Fatalf("NodeLessTurn(th) = %q %v", id, ok)
	}
	if _, ok := r.NodeLessTurn("nd"); ok {
		t.Fatal("a Node turn taken for Go's")
	}
	if _, ok := r.NodeLessTurn("none"); ok {
		t.Fatal("a thread with no turn")
	}
	photo := json.RawMessage(`[{"afterToolCallId":"call-1","part":{"type":"file","filename":"a.png","mediaType":"image/png","url":"u"}},{"afterToolCallId":"call-1","part":{"type":"text","text":"look"}}]`)
	if r.InjectParts("th", "m2", photo) {
		t.Fatal("another message took it")
	}
	if r.InjectParts("nd", "m9", photo) {
		t.Fatal("a Node turn took it")
	}
	if r.InjectParts("th", "m1", json.RawMessage(`null`)) {
		t.Fatal("nothing to queue")
	}
	if !r.InjectParts("th", "m1", photo) {
		t.Fatal("the streaming message refused it")
	}
	if !r.InjectParts("th", "m1", json.RawMessage(`[{"afterToolCallId":null,"part":{"type":"text","text":"end"}}]`)) {
		t.Fatal("second injection refused")
	}
	got, _ := json.Marshal(live.getInjected())
	want := `[{"afterToolCallId":"call-1","part":{"type":"file","filename":"a.png","mediaType":"image/png","url":"u"}},{"afterToolCallId":"call-1","part":{"type":"text","text":"look"}},{"afterToolCallId":null,"part":{"type":"text","text":"end"}}]`
	if string(got) != want {
		t.Fatalf("queued %s\nwant %s", got, want)
	}

	// past the stream: the finalize window, a stop, an abort
	for _, end := range []func(){
		func() { live.finWin = make(chan struct{}) },
		func() { live.finWin, live.stopClaimed = nil, true },
		func() { live.stopClaimed, live.aborted = false, true },
	} {
		end()
		if _, ok := r.NodeLessTurn("th"); ok {
			t.Error("a turn past its stream offered")
		}
		if r.InjectParts("th", "m1", photo) {
			t.Error("a turn past its stream took it")
		}
	}
	t.Setenv("ALMA_NODE_GEN_LOCAL_BRIDGE", "1")
	live.aborted = false
	if _, ok := r.NodeLessTurn("th"); ok {
		t.Error("taken with the local bridge off")
	}
}
