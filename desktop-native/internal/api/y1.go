package api

import (
	"context"
	"net/http"
	"time"
)

// Y1AllowLanThroughFirewall is POST /api/mobile-relay/lan-firewall/allow
// (origin 2846501e mobileRelayApiClient.allowLanThroughFirewall): Windows
// adds the LAN-direct firewall rule behind a UAC prompt; blocked is the
// state after. The user may sit on the prompt, so it waits 5 minutes.
func (c *Client) Y1AllowLanThroughFirewall(ctx context.Context) (blocked bool, err error) {
	if c == nil {
		return false, c.do(ctx, "POST", "/api/mobile-relay/lan-firewall/allow", nil, nil)
	}
	cc := *c
	h := http.Client{Timeout: 5 * time.Minute}
	if c.HTTP != nil {
		h.Transport = c.HTTP.Transport
	}
	cc.HTTP = &h
	var out struct {
		Blocked bool `json:"blocked"`
	}
	err = cc.do(ctx, "POST", "/api/mobile-relay/lan-firewall/allow", nil, &out)
	return out.Blocked, err
}
