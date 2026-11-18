package nodebridge

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ThreadsRT runs one op of Node's side of the B22 thread routes (POST
// /__alma_go/threads-rt): activate (the plugin manager, usage sums and
// the thread.activated hook), rollback-files (busy when a generation is
// active on the thread, else the snapshot store's rollback),
// index-messages (addMessage's post-commit indexers), brief-enabled
// (the thread-brief clock) and recipes-eval (a turn-end recipe evaluation Go
// cannot do exactly).
func (c *Client) ThreadsRT(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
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
	addr := c.Addr()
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
