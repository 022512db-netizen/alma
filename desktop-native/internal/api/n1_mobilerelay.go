package api

import (
	"context"
	"net/url"
)

// N1MobileRelayLanFirewall is the status's lanFirewall (Linux, Windows): a
// firewall that likely keeps the phone off the LAN-direct port.
type N1MobileRelayLanFirewall struct {
	Name string `json:"name"` // ufw | firewalld | windows (y1: 2846501e)
	Port int    `json:"port"`
}

// N1RemovePairedPhone is DELETE /api/mobile-relay/phones/:id
// (mobileRelayApiClient.removePairedPhone): the phone stops getting
// notifications, and a current app build is refused and forgets this
// computer.
func (c *Client) N1RemovePairedPhone(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/api/mobile-relay/phones/"+url.PathEscape(id), nil, nil)
}
