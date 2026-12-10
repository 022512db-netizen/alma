package server

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/yetone/alma/server-go/internal/capturehost"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/screenlive"
)

// G201g3: a Windows computer's screen on Go (screen-windows.ts). The
// server is the native app's sidecar there and the app, in the signed-in
// session, grabs the screen and takes the input through the routes it
// registers (capturehost's Screen* calls); its lock screen is the Alma
// Screen service's.

// screenRoutes is what openWindowsScreen uses of capturehost.Service.
type screenRoutes interface {
	HasHost() bool
	ScreenGrab(ctx context.Context, a capturehost.ScreenShotArgs) (*capturehost.ScreenFrame, error)
	ScreenInput(ctx context.Context, args any) error
	ScreenState(ctx context.Context) (locked, service bool, err error)
	ScreenUnlock(ctx context.Context, password string) (string, error)
	ScreenLock(ctx context.Context) error
	ScreenWindows(ctx context.Context, icons bool, thumbWidth float64) ([]any, error)
	ScreenFocus(ctx context.Context, windowID int64) error
	ScreenCloseWindow(ctx context.Context, windowID int64) error
}

// screenLiveOwn makes the session's grabs the app's.
func (s *Server) screenLiveOwn(d *screenlive.Deps, c screenRoutes) {
	d.OwnGrabs = "windows"
	d.HelperAvailable = func() bool { return false }
	displays := func() []any {
		if s.NativePower == nil {
			return nil
		}
		return s.NativePower.Displays()
	}
	d.OpenOwn = func(context.Context) (*screenlive.OwnScreen, string) { return openWindowsScreen(c, displays) }
	d.OwnRelock = func(ctx context.Context) error { return ownRelock(ctx, c) }
}

// ownRelock: locked again as the phone leaves, unless it is already.
func ownRelock(ctx context.Context, c screenRoutes) error {
	locked, _, err := c.ScreenState(ctx)
	if err != nil {
		return ownScreenErr(err)
	}
	if locked {
		return nil
	}
	return ownScreenErr(c.ScreenLock(ctx))
}

// ownScreenErr: the app's coded errors as the session reads them.
func ownScreenErr(err error) error {
	var se *capturehost.ScreenError
	if errors.As(err, &se) {
		return &screenlive.CodedError{Code: se.Code, Message: se.Message}
	}
	return err
}

// openWindowsScreen is openWindowsScreen: this computer's screen and input,
// or why there are none.
func openWindowsScreen(c screenRoutes, displays func() []any) (*screenlive.OwnScreen, string) {
	if !c.HasHost() {
		return nil, "Open the Alma app on this computer to stream and control its screen"
	}
	shotArgs := func(a screenlive.OwnShot) capturehost.ScreenShotArgs {
		return capturehost.ScreenShotArgs{DisplayID: a.DisplayID, WindowID: a.WindowID, MaxWidth: a.MaxWidth, Quality: a.Quality, Cursor: a.Cursor}
	}
	return &screenlive.OwnScreen{
		Shot: func(ctx context.Context, a screenlive.OwnShot) (*screenlive.Frame, error) {
			a.WindowID = nil
			f, err := c.ScreenGrab(ctx, shotArgs(a))
			if err != nil {
				return nil, ownScreenErr(err)
			}
			return &screenlive.Frame{Data: f.Data, Width: f.Width, Height: f.Height}, nil
		},
		ShotWindow: func(ctx context.Context, a screenlive.OwnShot) (*screenlive.Frame, *jsonx.Object, error) {
			if a.WindowID == nil {
				return nil, nil, &screenlive.CodedError{Code: "window_closed", Message: "No window (window_closed)"}
			}
			f, err := c.ScreenGrab(ctx, shotArgs(a))
			if err != nil {
				return nil, nil, ownScreenErr(err)
			}
			return &screenlive.Frame{Data: f.Data, Width: f.Width, Height: f.Height}, f.Window, nil
		},
		Input: func(ctx context.Context, args *jsonx.Object) error { return ownScreenErr(c.ScreenInput(ctx, args)) },
		Displays: func(context.Context) ([]screenlive.ScreenDisplay, error) {
			return windowsDisplays(displays()), nil
		},
		Windows: func(ctx context.Context, icons bool, thumbWidth int) ([]*jsonx.Object, error) {
			list, err := c.ScreenWindows(ctx, icons, float64(thumbWidth))
			if err != nil {
				return nil, ownScreenErr(err)
			}
			out := make([]*jsonx.Object, 0, len(list))
			for _, e := range list {
				if o, _ := jsonx.AsObject(e); o != nil {
					out = append(out, o)
				}
			}
			return out, nil
		},
		FocusWindow: func(ctx context.Context, id int64) error { return ownScreenErr(c.ScreenFocus(ctx, id)) },
		CloseWindow: func(ctx context.Context, id int64) error { return ownScreenErr(c.ScreenCloseWindow(ctx, id)) },
		// The lock screen, through the Alma Screen service (internal/secdesk).
		SessionState: func(ctx context.Context) (bool, bool, error) {
			locked, service, err := c.ScreenState(ctx)
			return locked, service, ownScreenErr(err)
		},
		Unlock: func(ctx context.Context, password string) (string, error) {
			out, err := c.ScreenUnlock(ctx, password)
			return out, ownScreenErr(err)
		},
		Lock:         func(ctx context.Context) error { return ownScreenErr(c.ScreenLock(ctx)) },
		Close:        func() {},
		HonorsCursor: true,
	}, ""
}

// windowsDisplays is windowsDisplays: the monitors as the app reports them
// (HMONITOR ids, sizes in DIPs), each named by its adapter. An older app's
// label is the bare device name (\\.\DISPLAY1), which tells nobody
// anything: those are "Display N".
func windowsDisplays(list []any) []screenlive.ScreenDisplay {
	type mon struct {
		o  *jsonx.Object
		id float64
	}
	var all []mon
	for _, e := range list {
		o, _ := jsonx.AsObject(e)
		if o == nil {
			continue
		}
		if id, ok := o.Val("id").(float64); ok {
			all = append(all, mon{o, id})
		}
	}
	labels := make([]string, len(all))
	for i, m := range all {
		if l, _ := m.o.Val("label").(string); l != "" && !strings.HasPrefix(l, `\\`) {
			labels[i] = l
		}
	}
	out := make([]screenlive.ScreenDisplay, 0, len(all))
	for i, m := range all {
		d := screenlive.ScreenDisplay{ID: int64(m.id), Scale: 1, Primary: m.o.Val("primary") == true}
		switch {
		case labels[i] == "":
			d.Name = fmt.Sprintf("Display %d", i+1)
		case countOf(labels, labels[i]) > 1:
			d.Name = fmt.Sprintf("%s %d", labels[i], i+1)
		default:
			d.Name = labels[i]
		}
		if b, _ := jsonx.AsObject(m.o.Val("bounds")); b != nil {
			d.Width, _ = b.Val("width").(float64)
			d.Height, _ = b.Val("height").(float64)
		}
		if f, ok := m.o.Val("scaleFactor").(float64); ok && f != 0 {
			d.Scale = f
		}
		out = append(out, d)
	}
	return out
}

func countOf(list []string, v string) int {
	n := 0
	for _, e := range list {
		if e == v {
			n++
		}
	}
	return n
}
