package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// CUDaemon is go-bridge(computer-use) B69's answer: where the helper is
// and, when asked to ensure, the socket of the daemon Node made sure of.
type CUDaemon struct {
	HelperPath *string
	SocketPath string
	// Error is a ComputerUseError Node threw ({code, message, hint}).
	Error *jsonx.Object
	// Failure is the message of any other throw; HasFailure tells "" apart.
	Failure    string
	HasFailure bool
}

// ComputerUseDaemon calls POST /__alma_go/computer-use/daemon.
func (c *Client) ComputerUseDaemon(ctx context.Context, ensure bool) (CUDaemon, error) {
	req := jsonx.NewObject()
	req.Set("ensure", ensure)
	v, err := c.call(ctx, "/__alma_go/computer-use/daemon", req)
	if err != nil {
		return CUDaemon{}, err
	}
	o, _ := jsonx.AsObject(v)
	bad := fmt.Errorf("nodebridge: computer-use daemon: bad answer")
	if o == nil {
		return CUDaemon{}, bad
	}
	var d CUDaemon
	switch h := o.Val("helper_path").(type) {
	case nil:
	case string:
		d.HelperPath = &h
	default:
		return CUDaemon{}, bad
	}
	switch e := o.Val("error").(type) {
	case nil:
	case *jsonx.Object:
		d.Error = e
	default:
		return CUDaemon{}, bad
	}
	switch f := o.Val("failure").(type) {
	case nil:
	case string:
		d.Failure, d.HasFailure = f, true
	default:
		return CUDaemon{}, bad
	}
	switch sp := o.Val("socket_path").(type) {
	case nil:
		if ensure && d.Error == nil && !d.HasFailure {
			return CUDaemon{}, bad
		}
	case string:
		d.SocketPath = sp
	default:
		return CUDaemon{}, bad
	}
	return d, nil
}

// ComputerUseShutdown calls POST /__alma_go/computer-use/shutdown
// (computerUseManager.shutdown()).
func (c *Client) ComputerUseShutdown(ctx context.Context) error {
	return c.post(ctx, "/__alma_go/computer-use/shutdown", jsonx.NewObject())
}

// ComputerUseActivity calls POST /__alma_go/computer-use/activity
// (noteComputerUseActivity, the Computer-Use PIP).
func (c *Client) ComputerUseActivity(ctx context.Context, opts *jsonx.Object) error {
	return c.post(ctx, "/__alma_go/computer-use/activity", opts)
}
