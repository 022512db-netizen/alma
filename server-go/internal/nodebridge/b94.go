package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// pluginOps are the single-purpose ops Node's plugin host runs for the Go
// plugin-management routes (electron/go-b94-bridge.ts). Each one either
// reports the host's in-memory state or changes it the way one step of a
// pluginManager method does, plus that route's broadcasts; the ones that
// run plugin code (activation, dispose, loading from disk) have no
// deadline of their own.
var pluginOps = map[string]bool{
	"state":         false,
	"enable":        true,
	"disable":       true,
	"notify":        false,
	"settings":      false,
	"permission":    false,
	"deactivate":    true,
	"forget":        false,
	"load":          true,
	"activate":      true,
	"refresh":       true,
	"set-updates":   false,
	"check-updates": true,
}

// Plugins runs one plugin-host op with args and returns its answer (an
// op that threw answers {threw: message}).
func (c *Client) Plugins(ctx context.Context, op string, args *jsonx.Object) (*jsonx.Object, error) {
	long, ok := pluginOps[op]
	if !ok {
		return nil, fmt.Errorf("nodebridge: unknown plugins op %q", op)
	}
	b := jsonx.NewObject()
	b.Set("op", op)
	for _, k := range args.Keys() {
		if k != "op" {
			b.Set(k, args.Val(k))
		}
	}
	var v any
	var err error
	if long {
		v, err = c.callWith(ctx, turnHTTP, "/__alma_go/plugins", b)
	} else {
		v, err = c.call(ctx, "/__alma_go/plugins", b)
	}
	if err != nil {
		return nil, err
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, fmt.Errorf("nodebridge: plugins %s: bad answer", op)
	}
	return o, nil
}
