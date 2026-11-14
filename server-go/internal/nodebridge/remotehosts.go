package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The Go server owns the remote_hosts rows; each host's connection status
// (remoteHostService's in-memory map) and its remote daemon
// (daemonManager) stay in Node — go-bridge(remote-hosts) in
// electron/server.ts.

// RemoteHostStatuses is remoteHostService.getHostStatus(id) for each id, in
// order.
func (c *Client) RemoteHostStatuses(ctx context.Context, ids []string) ([]any, error) {
	list := make([]any, len(ids))
	for i, id := range ids {
		list[i] = id
	}
	b := jsonx.NewObject()
	b.Set("ids", list)
	v, err := c.call(ctx, "/__alma_go/remote-hosts-status", b)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: remote-hosts-status: bad answer")
	}
	st, ok := o.Val("statuses").([]any)
	if !ok || len(st) != len(ids) {
		return nil, fmt.Errorf("nodebridge: remote-hosts-status: bad answer")
	}
	return st, nil
}

// RemoteHostDispose is disposeRemoteDaemon(id).
func (c *Client) RemoteHostDispose(ctx context.Context, id string) error {
	b := jsonx.NewObject()
	b.Set("id", id)
	return c.post(ctx, "/__alma_go/remote-hosts-dispose", b)
}

// RemoteHostReport is applyGoHostReport(id, marks, info): the markStatus
// calls a Go ssh run made (B57), replayed in order.
func (c *Client) RemoteHostReport(ctx context.Context, id string, marks []any, info any) error {
	b := jsonx.NewObject()
	b.Set("id", id)
	b.Set("marks", marks)
	if info != nil {
		b.Set("info", info)
	}
	return c.post(ctx, "/__alma_go/remote-hosts-report", b)
}
