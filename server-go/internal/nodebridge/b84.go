package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// go-bridge(b84): what the reference search reads from Node's process
// (electron/go-b84-bridge.ts).

// RefsSearchRuntime asks for the parts named in want ("skills", "mcp",
// "memory", "timeZone") and checks that each came back with its shape.
func (c *Client) RefsSearchRuntime(ctx context.Context, want []string) (*jsonx.Object, error) {
	w := make([]any, len(want))
	for i, x := range want {
		w[i] = x
	}
	b := jsonx.NewObject()
	b.Set("want", w)
	v, err := c.call(ctx, "/__alma_go/refs-search-runtime", b)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: refs search runtime: bad answer")
	}
	for _, k := range want {
		ok := false
		switch k {
		case "skills", "mcp":
			_, ok = o.Val(k).([]any)
		case "memory":
			_, ok = o.Val(k).(bool)
		case "timeZone":
			_, ok = o.Val(k).(string)
		}
		if !ok {
			return nil, fmt.Errorf("nodebridge: refs search runtime: no %s in the answer", k)
		}
	}
	return o, nil
}
