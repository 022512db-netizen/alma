package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// RearviewSync is go-bridge(rearview): Node writes its queued ledger lines
// out and answers the ledger directory (null when the ledger is disabled),
// its in-memory count and last milestone.
func (c *Client) RearviewSync(ctx context.Context) (enabled bool, dir string, count, lastMilestone float64, err error) {
	v, err := c.call(ctx, "/__alma_go/rearview", jsonx.NewObject())
	if err != nil {
		return false, "", 0, 0, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return false, "", 0, 0, fmt.Errorf("nodebridge: rearview: bad answer")
	}
	enabled, ok1 := o.Val("enabled").(bool)
	count, ok2 := o.Val("count").(float64)
	lastMilestone, ok3 := o.Val("lastMilestone").(float64)
	dir, _ = o.Val("dir").(string)
	if !ok1 || !ok2 || !ok3 {
		return false, "", 0, 0, fmt.Errorf("nodebridge: rearview: bad answer")
	}
	return enabled, dir, count, lastMilestone, nil
}

// RearviewChain is go-bridge(rearview-chain): one chain mark for a run Go
// owns. op is "begin" (root set), "visit" (waypoint and mark) or "end"
// (mark); Node's ledger stays the only line writer.
func (c *Client) RearviewChain(ctx context.Context, op, key, root, waypoint, mark string) error {
	b := jsonx.NewObject()
	b.Set("op", op)
	b.Set("key", key)
	switch op {
	case "begin":
		b.Set("root", root)
	case "visit":
		b.Set("waypoint", waypoint)
		b.Set("mark", mark)
	case "end":
		b.Set("mark", mark)
	}
	_, err := c.call(ctx, "/__alma_go/rearview/chain", b)
	return err
}

// RearviewMilestone is go-bridge(rearview ledger): the ledger Go owns
// reached a milestone, and Node shows its notification.
func (c *Client) RearviewMilestone(ctx context.Context, hit float64) error {
	b := jsonx.NewObject()
	b.Set("hit", hit)
	_, err := c.call(ctx, "/__alma_go/rearview/milestone", b)
	return err
}
