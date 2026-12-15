package turns

// Lifecycle endgame F4 (PLAN.md "Lifecycle endgame"): a Go turn's finish and
// end state go to Node as pushes on the bridge socket (the runner's
// PushCall, threads.Service.PushTurnCall), in order with Go's other frames,
// when Node's begin said `finishPush`. Same bodies, same answers as
// /turn/finish and /turn/end-state. Kill switch ALMA_NODE_GEN_FINISH_PUSH=1
// (or the endgame's ALMA_NODE_GEN_OWNER=1, slice B's
// ALMA_NODE_GEN_REGISTRY=1): the HTTP calls.

import (
	"context"
	"os"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// finishPushInGo: lifecycle endgame F4 is on.
func finishPushInGo() bool {
	return os.Getenv("ALMA_NODE_GEN_FINISH_PUSH") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// finishPush: this turn's finish and end state are pushes.
func (t *turn) finishPush() bool {
	return finishPushInGo() && t.r.PushCall != nil && t.p.FinishPush && !t.nodeLess()
}

// turnFinish is the turn's /turn/finish, or its push.
func (t *turn) turnFinish(ctx context.Context, req nodebridge.TurnFinishRequest) (*nodebridge.TurnFinishResponse, error) {
	// A turn that sent Node nothing since its pre-send compaction (no row,
	// no trace) hands the state over here.
	req.Presend = t.takePresendState()
	req.ContextRejection = t.takeContextRejection()
	req.CompactionThrash = t.takeThrashUpdate()
	// G7 (d) step 2 part 3: Go's recordRejection against Node's.
	shadow := t.startRejectionShadow(req.ContextRejection)
	if !t.finishPush() {
		resp, err := t.bridge().TurnFinish(ctx, req)
		shadow.check(err)
		return resp, err
	}
	var out nodebridge.TurnFinishResponse
	if err := t.r.PushCall(ctx, "finish", req, &out); err != nil {
		return nil, err
	}
	shadow.check(nil)
	return &out, nil
}

// turnEndState is the turn's /turn/end-state, or its push.
func (t *turn) turnEndState(ctx context.Context, req nodebridge.TurnEndStateRequest) (*nodebridge.TurnEndStateResponse, error) {
	if t.nodeLess() {
		if !t.localFinish() {
			return nil, ErrNodeLess
		}
		return t.localEndState(req), nil
	}
	if !t.finishPush() {
		return t.r.Bridge.(endStater).TurnEndState(ctx, req)
	}
	var out nodebridge.TurnEndStateResponse
	if err := t.r.PushCall(ctx, "end-state", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
