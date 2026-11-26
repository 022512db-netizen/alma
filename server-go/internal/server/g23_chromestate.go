package server

import (
	"context"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// chromePushState is the Chrome Relay's push of its connection state to
// Node's mirror (B37, op 'state'), for the extension connecting,
// disconnecting or attaching a tab.
//
// G23: an idle Node is not started for it. The Node that starts later
// pulls the state itself when chromeRelayManager.useGoServer runs (op
// 'state' to /__alma_go/chrome-relay-node, at module load), and the change
// this push carried happened before that pull: the idle check comes after
// the change, and an idle Node starts only after the check. A push is
// stamped with the state's seq, so Node never takes an older one over the
// pull. Kill switch ALMA_NODE_GEN_LAZY_CHROMESTATE=1: the push wakes Node,
// as before.
func (s *Server) chromePushState(ctx context.Context, st *jsonx.Object) error {
	if s.idleFor("CHROMESTATE") {
		return nil
	}
	return s.Bridge.ChromeRelayState(ctx, st)
}
