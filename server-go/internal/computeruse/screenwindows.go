package computeruse

import (
	"context"
	"errors"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// screenWindowsTimeout is screenWindows' (computerUseManager.ts).
var screenWindowsTimeout = 8 * time.Second

// ScreenWindows is herdr open-url's window list (G147, index.ts):
// computerUseManager.isAvailable() ? (await screenWindows({icons: false,
// thumb_width: 0})).windows : null, over Go's own connection to the
// helper. nil is null; an error is where Node's throws (open-url reads
// null for it too).
func (d *Driver) ScreenWindows(ctx context.Context) (any, error) {
	if d.Daemon == nil {
		return nil, errors.New("computer-use: no helper daemon")
	}
	if d.goos() != "darwin" {
		return nil, nil
	}
	info, err := d.Daemon(ctx, false)
	if err != nil {
		return nil, err
	}
	if info.HelperPath == nil {
		return nil, nil
	}
	args := jsonx.NewObject()
	args.Set("icons", false)
	args.Set("thumb_width", float64(0))
	res, deferred := d.call(ctx, "screen_windows", args, screenWindowsTimeout)
	if deferred {
		return nil, errors.New("computer-use: the Node server did not answer")
	}
	if res.err != nil {
		return nil, errors.New(res.err.Message)
	}
	if o, ok := jsonx.AsObject(res.data); ok {
		return o.Val("windows"), nil
	}
	return nil, errors.New("computer-use: screen_windows: no windows")
}
