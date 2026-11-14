package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// AndroidBoot runs one op on Node's Android boot-in-progress map
// (electron/go-b96-bridge.ts, B96): "join" (args name) joins a boot the
// live view started — it waits for it, so it has no deadline of its own —
// or holds the AVD's entry for Go and answers its token; "release" (args
// name, token, error) settles that entry.
func (c *Client) AndroidBoot(ctx context.Context, op string, args *jsonx.Object) (*jsonx.Object, error) {
	if op != "join" && op != "release" {
		return nil, fmt.Errorf("nodebridge: unknown android-boot op %q", op)
	}
	return c.b96(ctx, "/__alma_go/android-boot", op, args, op == "join")
}

// LanFirewall runs one op for POST /api/mobile-relay/lan-firewall/allow
// (B96): "state" answers LAN direct's port, process.execPath and a token
// for the server instance; "set" (args token, found) stores what the
// recheck found when that instance still runs.
func (c *Client) LanFirewall(ctx context.Context, op string, args *jsonx.Object) (*jsonx.Object, error) {
	if op != "state" && op != "set" {
		return nil, fmt.Errorf("nodebridge: unknown lan-firewall op %q", op)
	}
	return c.b96(ctx, "/__alma_go/lan-firewall", op, args, false)
}

func (c *Client) b96(ctx context.Context, path, op string, args *jsonx.Object, long bool) (*jsonx.Object, error) {
	b := jsonx.NewObject()
	b.Set("op", op)
	if args != nil {
		for _, k := range args.Keys() {
			if k != "op" {
				b.Set(k, args.Val(k))
			}
		}
	}
	var v any
	var err error
	if long {
		v, err = c.callWith(ctx, turnHTTP, path, b)
	} else {
		v, err = c.call(ctx, path, b)
	}
	if err != nil {
		return nil, err
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, fmt.Errorf("nodebridge: %s %s: bad answer", path, op)
	}
	return o, nil
}
