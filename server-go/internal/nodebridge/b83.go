package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// go-bridge(b83): herdr's transcriptFor(pane) (electron/go-b83-bridge.ts).

// HerdrTranscript is the chat transcript the herdr hub has for a pane: its
// file, format and session id, or code (pane_not_found, no_agent_session,
// transcript_not_found, unsupported_agent) when it has none. found is false
// when Node has no herdr service.
func (c *Client) HerdrTranscript(ctx context.Context, pane string) (path, format, sessionID, code string, found bool, err error) {
	b := jsonx.NewObject()
	b.Set("pane", pane)
	v, err := c.call(ctx, "/__alma_go/herdr/transcript", b)
	if err != nil {
		return "", "", "", "", false, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return "", "", "", "", false, fmt.Errorf("nodebridge: herdr/transcript: bad answer")
	}
	if f, ok := o.Val("found").(bool); ok && !f {
		return "", "", "", "", false, nil
	}
	if e, ok := o.Val("error").(string); ok {
		return "", "", "", e, true, nil
	}
	p, ok1 := o.Val("path").(string)
	f, ok2 := o.Val("format").(string)
	s, ok3 := o.Val("sessionId").(string)
	if !ok1 || !ok2 || !ok3 {
		return "", "", "", "", false, fmt.Errorf("nodebridge: herdr/transcript: bad answer")
	}
	return p, f, s, "", true, nil
}
