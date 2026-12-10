package linuxscreen

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/screenlive"
)

// x11screen.go is openX11Screen (electron/screen-linux.ts): the headless
// server's own grab of the X display, for when no native app runs there.
// A small X11 client (X11Grabber) takes the pictures, which never carry
// the pointer, and xdotool the input, placed by the X server's own
// monitors.

// XSource is what the screen uses of an X11Grabber.
type XSource interface {
	Width() int
	Height() int
	Closed() bool
	Xwayland() bool
	Close()
	Describe() string
	Monitors() ([]XMonitor, error)
	Shot(maxWidth, quality float64, rect *Rect) (X11Shot, error)
}

// X11ScreenOptions is what OpenX11Screen takes; tests fake all of it.
type X11ScreenOptions struct {
	// Shown is the display's name for messages ($DISPLAY).
	Shown string
	// Open connects to the X server, again after a dropped connection.
	Open func() (XSource, error)
	// IsLocked says whether the session is locked (cached by the caller).
	IsLocked func() bool
	// Xdotool runs one xdotool argv.
	Xdotool func(args []string) error
	Now     func() time.Time
	Logf    func(format string, args ...any)
}

// X11Problem is why there is no screen; Xwayland is set when the display
// is Xwayland's, whose root is black but for X apps.
type X11Problem struct {
	Message  string
	Xwayland bool
}

// OpenX11Screen opens the X display, or says why it can't.
func OpenX11Screen(o X11ScreenOptions) (*screenlive.OwnScreen, *X11Problem) {
	now, logf := o.Now, o.Logf
	if now == nil {
		now = time.Now
	}
	if logf == nil {
		logf = log.Printf
	}
	x, err := o.Open()
	if err != nil {
		p := &X11Problem{Message: "Can't capture the X display " + o.Shown + ": " + err.Error()}
		logf("[screen] %s", p.Message)
		return nil, p
	}
	logf("[screen] grabbing X display %s directly: %s", o.Shown, x.Describe())
	if x.Xwayland() {
		x.Close()
		p := &X11Problem{Message: XwaylandMessage(o.Shown), Xwayland: true}
		logf("[screen] %s", p.Message)
		return nil, p
	}

	var mu sync.Mutex
	var opening sync.Mutex
	current := x
	shut := false
	// A dropped connection (the X server restarted, a new login) is opened again on the next shot.
	grabber := func() (XSource, error) {
		mu.Lock()
		if !current.Closed() || shut {
			g := current
			mu.Unlock()
			return g, nil
		}
		mu.Unlock()
		opening.Lock()
		defer opening.Unlock()
		mu.Lock()
		if !current.Closed() || shut {
			g := current
			mu.Unlock()
			return g, nil
		}
		mu.Unlock()
		g, err := o.Open()
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		if shut {
			g.Close()
		} else {
			current = g
		}
		return g, nil
	}
	monitors := func(g XSource) []XMonitor {
		m, err := g.Monitors()
		if err != nil {
			return nil
		}
		return m
	}
	list := X11Displays(monitors(x), float64(x.Width()), float64(x.Height()))
	// The root's size the list was made for: when a grab finds it changed
	// (a monitor or resolution changed), the monitors are read again.
	listedW, listedH := x.Width(), x.Height()
	refresh := func() ([]XDisplay, error) {
		g, err := grabber()
		if err != nil {
			return nil, err
		}
		w, h := g.Width(), g.Height()
		next := X11Displays(monitors(g), float64(w), float64(h))
		mu.Lock()
		defer mu.Unlock()
		list, listedW, listedH = next, w, h
		return next, nil
	}
	pick := func(displayID *int64) XDisplay {
		mu.Lock()
		defer mu.Unlock()
		if displayID != nil {
			for _, d := range list {
				if d.ID == *displayID {
					return d
				}
			}
		}
		for _, d := range list {
			if d.Primary {
				return d
			}
		}
		return list[0]
	}
	run := o.Xdotool
	// A Shift tap wakes the display and brings up the password field, typing nothing.
	wake := func() { _ = run([]string{"key", "shift"}) }
	var wokeAt time.Time
	woke := false
	shot := func(maxWidth, quality float64, displayID *int64) (*screenlive.Frame, error) {
		g, err := grabber()
		if err != nil {
			return nil, err
		}
		d := pick(displayID)
		f, err := g.Shot(maxWidth, quality, &Rect{X: d.X, Y: d.Y, Width: d.Width, Height: d.Height})
		if err != nil {
			return nil, err
		}
		mu.Lock()
		changed := g.Width() != listedW || g.Height() != listedH
		mu.Unlock()
		if changed {
			_, _ = refresh()
		}
		// Never a black picture the phone would show as if it were the
		// screen: the display is woken (it may be blanked) and the phone
		// told why, until a lit picture comes.
		if f.Black {
			mu.Lock()
			due := !woke || now().Sub(wokeAt) >= LockWakeEvery
			if due {
				wokeAt, woke = now(), true
			}
			mu.Unlock()
			if due {
				wake()
			}
			return nil, &screenlive.CodedError{Code: "black", Message: X11BlackMessage(o.Shown)}
		}
		return &screenlive.Frame{Data: f.Data, Width: float64(f.Width), Height: float64(f.Height)}, nil
	}
	locked := WithLockCheck(shot, wake, o.IsLocked, now)
	input := &XdotoolInput{Run: run, Place: func(displayID *int64) Place {
		d := pick(displayID)
		return Place{X: d.X, Y: d.Y, Width: d.Width, Height: d.Height, Scale: 1}
	}}
	return &screenlive.OwnScreen{
		Shot: func(_ context.Context, a screenlive.OwnShot) (*screenlive.Frame, error) {
			return locked(a.MaxWidth, a.Quality, a.DisplayID)
		},
		Input: func(_ context.Context, args *jsonx.Object) error { return input.Input(args) },
		Displays: func(context.Context) ([]screenlive.ScreenDisplay, error) {
			next, err := refresh()
			if err != nil {
				return nil, err
			}
			out := make([]screenlive.ScreenDisplay, len(next))
			for i, d := range next {
				out[i] = d.ScreenDisplay
			}
			return out, nil
		},
		Close: func() {
			mu.Lock()
			shut = true
			g := current
			mu.Unlock()
			g.Close()
		},
		HonorsCursor: true,
	}, nil
}
