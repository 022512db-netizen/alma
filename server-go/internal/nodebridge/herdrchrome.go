package nodebridge

import (
	"context"
	"errors"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// HerdrChromeOpen is chromeOpenHere(url) in Node (go-bridge(herdr-chrome-
// open), electron/go-b88-bridge.ts, G147): herdr open-url's page in this
// computer's Chrome through the Chrome Relay, opened where /ws/chrome keeps
// the tabs it gave a viewer. connected is false when the relay is not; a
// throw there comes back as an error with its message.
func (c *Client) HerdrChromeOpen(ctx context.Context, url string) (tabID any, connected bool, err error) {
	b := jsonx.NewObject()
	b.Set("url", url)
	v, err := c.callWith(ctx, turnHTTP, "/__alma_go/herdr-chrome-open", b)
	if err != nil {
		return nil, false, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, false, fmt.Errorf("nodebridge: herdr-chrome-open: bad answer")
	}
	if e, ok := o.Val("error").(string); ok {
		return nil, false, errors.New(e)
	}
	if o.Val("connected") != true {
		return nil, false, nil
	}
	return o.Val("tabId"), true, nil
}
