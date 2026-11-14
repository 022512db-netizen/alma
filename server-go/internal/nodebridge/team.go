package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The team core (hosting, the member listener, channels, drafts) and the
// TeamClient (membership, the connection to someone else's host) live in
// Node — go-bridge(team) in electron/server.ts, readTeamForGo in
// electron/team/api.ts. The Go server reads them to answer the loopback
// team GET routes; every write stays in Node.

// TeamRead runs one readTeamForGo read: what names the view, args its
// inputs (id, name, q). The answer always carries hosting and member.
func (c *Client) TeamRead(ctx context.Context, what string, args map[string]string) (*jsonx.Object, error) {
	b := jsonx.NewObject()
	b.Set("what", what)
	for k, v := range args {
		b.Set(k, v)
	}
	v, err := c.call(ctx, "/__alma_go/team-read", b)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: team-read: bad answer")
	}
	if _, ok := o.Val("hosting").(bool); !ok {
		return nil, fmt.Errorf("nodebridge: team-read: bad answer")
	}
	if _, ok := o.Val("member").(bool); !ok {
		return nil, fmt.Errorf("nodebridge: team-read: bad answer")
	}
	return o, nil
}

// The Remote Access relay connection, its live status, phone presence and
// LAN direct live in Node (go-bridge(mobile-relay)); the Go server owns the
// mobileRelay settings section.

// MobileRelayLive returns the live part of getMobileRelayPublicStatus
// (autoDeviceName, state, lastError, connectedAt, phones, lanFirewall).
// With sync, Node first applies a mobileRelay settings write the Go server
// committed: it restarts the relay client and the team tunnel as
// mutateMobileRelaySettings does. extra's keys go in the body too (B17:
// `relay`, the Go runtime's status; `team: false`, sync the relay only).
func (c *Client) MobileRelayLive(ctx context.Context, sync bool, extra *jsonx.Object) (*jsonx.Object, error) {
	b := jsonx.NewObject()
	b.Set("sync", sync)
	if extra != nil {
		for _, k := range extra.Keys() {
			b.Set(k, extra.Val(k))
		}
	}
	v, err := c.call(ctx, "/__alma_go/mobile-relay", b)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: mobile-relay: bad answer")
	}
	live, ok := jsonx.AsObject(o.Val("live"))
	if !ok {
		return nil, fmt.Errorf("nodebridge: mobile-relay: bad answer")
	}
	return live, nil
}

// MobileRelayRT is one call of the Go relay runtime into Node (B17,
// /__alma_go/mobile-relay-rt): op status | pushed | lan | handoff.
func (c *Client) MobileRelayRT(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
	v, err := c.call(ctx, "/__alma_go/mobile-relay-rt", body)
	if err != nil {
		return nil, err
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, fmt.Errorf("nodebridge: mobile-relay-rt: bad answer")
	}
	return o, nil
}

// TeamHostRT is one call of the Go team host runtime into Node (B18,
// /__alma_go/team-host-rt): op auth | presence | view | relay-status.
func (c *Client) TeamHostRT(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
	v, err := c.call(ctx, "/__alma_go/team-host-rt", body)
	if err != nil {
		return nil, err
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, fmt.Errorf("nodebridge: team-host-rt: bad answer")
	}
	return o, nil
}

// TeamWrite runs one writeTeamForGo op (B38, /__alma_go/team-write): the
// state change behind a loopback team write route, which stays in Node.
// The answer carries `value` or `error{status,message}`. The call has no
// deadline of its own (a join waits on the host, a submit on the channel);
// ctx is the request's.
func (c *Client) TeamWrite(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
	v, err := c.callWith(ctx, turnHTTP, "/__alma_go/team-write", body)
	if err != nil {
		return nil, err
	}
	o, ok := jsonx.AsObject(v)
	if !ok || (!o.Has("value") && !o.Has("error")) {
		return nil, fmt.Errorf("nodebridge: team-write: bad answer")
	}
	return o, nil
}
