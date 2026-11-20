package turns

// Lifecycle endgame F8 (PLAN.md "Lifecycle endgame"): the steps of a retry
// Go runs (giveup, reset, attempt) go to Node as pushes on the bridge
// socket (the runner's PushCall, call "retry"), in order with Go's other
// frames, when the failed turn's begin said `retryPush`. Same body, same
// answer as /turn/retry (GoTurnBridge.retry). A frame that could not be
// sent goes over HTTP. Kill switch ALMA_NODE_GEN_RETRY_PUSH=1 (or the
// endgame's ALMA_NODE_GEN_OWNER=1, slice B's ALMA_NODE_GEN_REGISTRY=1): the
// HTTP call.

import (
	"context"
	"errors"
	"os"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// retryPushInGo: lifecycle endgame F8 is on.
func retryPushInGo() bool {
	return os.Getenv("ALMA_NODE_GEN_RETRY_PUSH") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// retryPush: the retry of a turn begun with p goes by push.
func (r *Runner) retryPush(p *nodebridge.TurnPrepareResponse) bool {
	return retryPushInGo() && r.PushCall != nil && p != nil && p.RetryPush
}

// turnRetry is a retry step's /turn/retry, or its push.
func (r *Runner) turnRetry(ctx context.Context, push bool, rt retrier, req nodebridge.TurnRetryRequest) (*nodebridge.TurnRetryResponse, error) {
	if push {
		var out nodebridge.TurnRetryResponse
		err := r.PushCall(ctx, "retry", req, &out)
		if err == nil {
			return &out, nil
		}
		// Not sent: Node never saw it, HTTP is safe.
		if !errors.Is(err, nodebridge.ErrNotPushed) {
			return nil, err
		}
	}
	if rt == nil {
		return nil, errNoRetrier
	}
	return rt.TurnRetry(ctx, req)
}

var errNoRetrier = errors.New("turns: the bridge has no /turn/retry")
