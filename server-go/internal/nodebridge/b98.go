package nodebridge

import (
	"context"
	"fmt"
	"sort"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// CaptureHost mirrors the window-capture host into Node's registry
// (electron/go-b98-bridge.ts): "set" registers url/token there, "drop"
// forgets it if it is still that host. session is the graphical session
// the native app reported (Linux), handed on with "set".
func (c *Client) CaptureHost(ctx context.Context, op, url, token string, session map[string]string) error {
	if op != "set" && op != "drop" {
		return fmt.Errorf("nodebridge: unknown capture-host op %q", op)
	}
	b := jsonx.NewObject()
	b.Set("op", op)
	b.Set("url", url)
	b.Set("token", token)
	if len(session) > 0 {
		env := jsonx.NewObject()
		for _, k := range sortedKeys(session) {
			env.Set(k, session[k])
		}
		b.Set("session", env)
	}
	v, err := c.call(ctx, "/__alma_go/capture-host", b)
	if err != nil {
		return err
	}
	if o, _ := jsonx.AsObject(v); o == nil || o.Val("ok") != true {
		return fmt.Errorf("nodebridge: capture-host %s refused", op)
	}
	return nil
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
