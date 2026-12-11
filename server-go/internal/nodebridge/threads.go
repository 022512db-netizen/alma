package nodebridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ThreadsRT runs one op of Node's side of the B22 thread routes (POST
// /__alma_go/threads-rt): activate (the plugin manager, usage sums and
// the thread.activated hook), rollback-files (busy when a generation is
// active on the thread, else the snapshot store's rollback),
// index-messages (addMessage's post-commit indexers), brief-enabled
// (the thread-brief clock) and recipes-eval (a turn-end recipe evaluation Go
// cannot do exactly).
//
// Lifecycle endgame F7: with RTPush set (the threads bridge socket is Go's),
// the call goes on that socket (turn_call "threads-rt"); ErrNotPushed from it
// (the socket is down) falls back to HTTP. Kill switch
// ALMA_NODE_GEN_RT_PUSH=1 (or ALMA_NODE_GEN_OWNER=1).
func (c *Client) ThreadsRT(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
	// The HTTP call's client deadline (New: 10s), on the pushed call too,
	// from when it is sent (after rtPush's waits for Node).
	if o, ok, err := c.rtPush(ctx, body, 10*time.Second); ok {
		return o, err
	}
	v, err := c.call(ctx, "/__alma_go/threads-rt", body)
	if err != nil {
		return nil, err
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, fmt.Errorf("nodebridge: threads-rt: not an object")
	}
	return o, nil
}

// ThreadsRTLong is ThreadsRT with no deadline of its own, for an op that
// runs a model call in Node (go-bridge(goal): "goal-eval", "goal-decide").
func (c *Client) ThreadsRTLong(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
	if o, ok, err := c.rtPush(ctx, body, 0); ok {
		return o, err
	}
	v, err := c.callWith(ctx, turnHTTP, "/__alma_go/threads-rt", body)
	if err != nil {
		return nil, err
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, fmt.Errorf("nodebridge: threads-rt: not an object")
	}
	return o, nil
}

// Get reads one of Node's own routes, as the proxy would (B26: the contract
// suite's shadow compare of a read Go served). It answers the status and the
// body.
func (c *Client) Get(ctx context.Context, path string) (int, []byte, error) {
	addr := c.addrFor(ctx)
	if addr == "" {
		return 0, nil, fmt.Errorf("nodebridge: Node server is not running")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+path, nil)
	if err != nil {
		return 0, nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, b, err
}

// RTPushInGo: lifecycle endgame F7 is on.
func RTPushInGo() bool {
	return os.Getenv("ALMA_NODE_GEN_RT_PUSH") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1"
}

// rtPush is a threads-rt call pushed on the bridge socket; ok false: take
// HTTP. limit > 0 bounds the pushed call from when it is sent.
//
// What Node broadcasts for the call (inject-added's message_added on
// /ws/memory, …) reaches a WebSocket client Go took while Node was idle
// only once that channel's upstream is in Node's client set. The HTTP
// path waits for that in Addr; a pushed call waits here, whether Node is
// idle (Addr starts it, then waits) or already waking or up (Handover).
// Only Node idle and no Addr skips the wait: nothing would start Node,
// and the handovers would time out (30s) with the frame still lost.
func (c *Client) rtPush(ctx context.Context, body *jsonx.Object, limit time.Duration) (*jsonx.Object, bool, error) {
	if c.RTPush == nil || !RTPushInGo() {
		return nil, false, nil
	}
	if c.idle() {
		if c.Addr != nil || c.AddrFor != nil {
			// G19: the call starts Node either way. Addr waits for it and,
			// while WebSocket clients Go took alone are connected, for the
			// threads bridge too: the call then goes on the socket, in order
			// with Go's other frames, as it would with Node up.
			_ = c.addrFor(ctx)
		}
	} else if c.Handover != nil {
		c.Handover(ctx)
	}
	if limit > 0 {
		pctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		ctx = pctx
	}
	o, err := c.RTPush(ctx, body)
	if errors.Is(err, ErrNotPushed) {
		return nil, false, nil
	}
	return o, true, err
}
