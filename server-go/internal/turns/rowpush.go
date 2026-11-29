package turns

// Lifecycle endgame F5 (PLAN.md "Lifecycle endgame"): a Go turn's row ops
// (first, stream, stopped, read, reindex, touch) go to Node as pushes on the
// bridge socket (the runner's PushCall, call "row"), in order with Go's other
// frames, when Node's begin said `rowPush`. Same body, same answer as
// /turn/row (GoTurnBridge.row). Kill switch ALMA_NODE_GEN_ROW_PUSH=1 (or the
// endgame's ALMA_NODE_GEN_OWNER=1, slice B's ALMA_NODE_GEN_REGISTRY=1): the
// HTTP call.

import (
	"context"
	"os"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// rowPushInGo: lifecycle endgame F5 is on.
func rowPushInGo() bool {
	return os.Getenv("ALMA_NODE_GEN_ROW_PUSH") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// rowPush: this turn's row ops are pushes.
func (t *turn) rowPush() bool {
	return rowPushInGo() && t.r.PushCall != nil && t.p.RowPush && !t.nodeLess()
}

// turnRow is the turn's /turn/row, or its push.
func (t *turn) turnRow(ctx context.Context, req nodebridge.TurnRowRequest) (*nodebridge.TurnRowResponse, error) {
	req.Presend = t.takePresendState()
	if !t.rowPush() {
		out, err := t.bridge().TurnRow(ctx, req)
		if err != nil {
			t.restorePresendState(req.Presend)
		}
		return out, err
	}
	var out nodebridge.TurnRowResponse
	if err := t.r.PushCall(ctx, "row", req, &out); err != nil {
		t.restorePresendState(req.Presend)
		return nil, err
	}
	return &out, nil
}
