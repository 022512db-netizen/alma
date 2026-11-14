package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// go-bridge(b88): the herdr service's own state for the Go info,
// workspaces, live-activity, task, follow, answer and restart-agent routes
// (electron/go-b88-bridge.ts lists the ops).

// HerdrB88 runs one op on Node's herdr service: args are the op's fields.
// found is false when Node has no herdr service. It has no deadline of its
// own: a hub call may take a minute (agent.start), and ctx cancels it.
func (c *Client) HerdrB88(ctx context.Context, op string, args *jsonx.Object) (*jsonx.Object, bool, error) {
	b := jsonx.NewObject()
	b.Set("op", op)
	if args != nil {
		for _, k := range args.Keys() {
			b.Set(k, args.Val(k))
		}
	}
	v, err := c.callWith(ctx, turnHTTP, "/__alma_go/herdr/b88", b)
	if err != nil {
		return nil, false, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, false, fmt.Errorf("nodebridge: herdr/b88 %s: bad answer", op)
	}
	if f, ok := o.Val("found").(bool); !ok || !f {
		return nil, false, nil
	}
	return o, true, nil
}
