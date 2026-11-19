package turns

import (
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestTouchSkip(t *testing.T) {
	tn := &turn{p: &nodebridge.TurnPrepareResponse{TurnID: "t1", TouchPush: true}}
	r := &Runner{turns: map[string]*turn{"t1": tn}}
	tn.r = r
	if tn.skipTouch() {
		t.Fatal("the first row must touch")
	}
	tn.touching()
	for range 3 {
		if !tn.skipTouch() {
			t.Fatal("a row right after a touch with nothing pushed must not touch")
		}
	}
	// turn_injected: the next row touches, then rows skip again.
	r.Injected("t1")
	r.Injected("gone") // an unknown turn is ignored
	if tn.skipTouch() {
		t.Fatal("a row after turn_injected must touch")
	}
	tn.touching()
	if !tn.skipTouch() {
		t.Fatal("skips again after the touch")
	}
	// The keepalive.
	tn.mu.Lock()
	tn.lastTouch = time.Now().Add(-touchKeepalive)
	tn.mu.Unlock()
	if tn.skipTouch() {
		t.Fatal("a row a keepalive after the last touch must touch")
	}
}

func TestTouchSkipNeedsPush(t *testing.T) {
	tn := &turn{p: &nodebridge.TurnPrepareResponse{TurnID: "t1"}}
	tn.touching()
	if tn.skipTouch() {
		t.Fatal("without touchPush every row touches")
	}
}

func TestTouchKillSwitch(t *testing.T) {
	t.Setenv("ALMA_NODE_TURN_TOUCH", "1")
	tn := &turn{p: &nodebridge.TurnPrepareResponse{TurnID: "t1", TouchPush: true}}
	tn.touching()
	if tn.skipTouch() {
		t.Fatal("ALMA_NODE_TURN_TOUCH=1 touches every row")
	}
}
