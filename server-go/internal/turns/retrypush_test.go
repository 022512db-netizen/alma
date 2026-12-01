package turns

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestRetryPush (lifecycle endgame F8): with retryPush the steps go as
// pushes (call "retry", /turn/retry's body); a frame not sent goes over
// HTTP; the kill switch and a begin without retryPush keep HTTP.
func TestRetryPush(t *testing.T) {
	old := emptyRetryDelay
	emptyRetryDelay = time.Millisecond
	defer func() { emptyRetryDelay = old }()
	type pushed struct {
		call string
		req  nodebridge.TurnRetryRequest
	}
	mk := func(notSent bool) (*Runner, *retryBridge, *[]pushed) {
		b := &retryBridge{}
		var got []pushed
		r := &Runner{Bridge: b, PushCall: func(_ context.Context, call string, body, out any) error {
			if notSent {
				return nodebridge.ErrNotPushed
			}
			got = append(got, pushed{call, body.(nodebridge.TurnRetryRequest)})
			raw, _ := json.Marshal(nodebridge.TurnRetryResponse{OK: true, TurnID: "next"})
			return json.Unmarshal(raw, out)
		}}
		return r, b, &got
	}
	fr := &nodebridge.TurnFinishResponse{Retry: nodebridge.RetryEmpty, RetryID: "r1"}
	p := &nodebridge.TurnPrepareResponse{RetryPush: true}

	r, b, got := mk(false)
	r.runRetry(&nodebridge.TurnPrepareResponse{ThreadID: "t1"}, nodebridge.TurnRetryState{}, fr, r.retryPush(p), nil, false)
	if len(*got) != 1 || (*got)[0].call != "retry" || (*got)[0].req.Op != nodebridge.RetryOpAttempt || (*got)[0].req.RetryID != "r1" || len(b.calls) != 0 {
		t.Fatalf("pushed %+v, http %+v", *got, b.calls)
	}
	// A frame that was not sent: HTTP.
	r, b, got = mk(true)
	r.runRetry(&nodebridge.TurnPrepareResponse{ThreadID: "t1"}, nodebridge.TurnRetryState{}, fr, r.retryPush(p), nil, false)
	if len(*got) != 0 || len(b.ops()) != 1 {
		t.Fatalf("not sent: pushed %+v, http %+v", *got, b.calls)
	}
	// A push that failed after it was sent: no HTTP (Node may have run it).
	b2 := &retryBridge{}
	r2 := &Runner{Bridge: b2, PushCall: func(context.Context, string, any, any) error { return errors.New("bridge down") }}
	r2.runRetry(&nodebridge.TurnPrepareResponse{ThreadID: "t1"}, nodebridge.TurnRetryState{}, fr, true, nil, false)
	if len(b2.calls) != 0 {
		t.Fatalf("failed push went over HTTP: %+v", b2.calls)
	}
	// No retryPush from the begin, or the kill switch: HTTP.
	r, _, _ = mk(false)
	if r.retryPush(&nodebridge.TurnPrepareResponse{}) {
		t.Fatal("retryPush without the begin's flag")
	}
	for _, k := range []string{"ALMA_NODE_GEN_RETRY_PUSH", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Setenv(k, "1")
		if r.retryPush(p) {
			t.Fatalf("retryPush with %s=1", k)
		}
		t.Setenv(k, "")
	}
	if (&Runner{}).retryPush(p) {
		t.Fatal("retryPush without PushCall")
	}
}
