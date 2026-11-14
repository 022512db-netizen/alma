package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Personal is one host op of the Go personal agent (B86b): POST
// /__alma_go/personal-host, personalHostOp in electron/personal/goBridge.ts.
// The answer is {result} or {error}. long is for startTurn, which holds the
// call open for the whole turn, so it goes through turnHTTP (no timeout).
func (c *Client) Personal(ctx context.Context, body any, long bool) (any, error) {
	var v any
	var err error
	if long {
		v, err = c.callWith(ctx, turnHTTP, "/__alma_go/personal-host", body)
	} else {
		v, err = c.call(ctx, "/__alma_go/personal-host", body)
	}
	if err != nil {
		return nil, err
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, fmt.Errorf("nodebridge: personal-host: bad answer")
	}
	if e, ok := o.Val("error").(string); ok {
		return nil, fmt.Errorf("%s", e)
	}
	return o.Val("result"), nil
}
