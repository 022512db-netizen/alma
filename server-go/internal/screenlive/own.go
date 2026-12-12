package screenlive

import (
	"context"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A computer whose own app grabs the screen and takes the input
// (screen-live.ts ownGrabs; screen-windows.ts openWindowsScreen): Windows,
// through the native app's /screen/* routes, instead of the Mac's
// computer-use helper.

// OwnShot is a shot's arguments: of a display, or of WindowID.
type OwnShot struct {
	DisplayID, WindowID *int64
	MaxWidth, Quality   float64
	Cursor              bool
}

// OwnScreen is LinuxScreen: what the computer's own app does for a session.
// Errors that matter carry a *CodedError ("locked", "window_closed").
// Optional calls are nil where the computer has none.
type OwnScreen struct {
	Shot func(ctx context.Context, a OwnShot) (*Frame, error)
	// ShotWindow answers the window as it is now (app, title, width,
	// height, displayId).
	ShotWindow   func(ctx context.Context, a OwnShot) (*Frame, *jsonx.Object, error)
	Input        func(ctx context.Context, args *jsonx.Object) error
	Displays     func(ctx context.Context) ([]ScreenDisplay, error)
	Windows      func(ctx context.Context, icons bool, thumbWidth int) ([]*jsonx.Object, error)
	FocusWindow  func(ctx context.Context, id int64) error
	CloseWindow  func(ctx context.Context, id int64) error
	SessionState func(ctx context.Context) (locked, service bool, err error)
	Unlock       func(ctx context.Context, password string) (string, error)
	Lock         func(ctx context.Context) error
	// Workspaces are the shown monitor's workspaces (Linux: Hyprland,
	// Sway), as the phone's switcher draws them; nil: none to tell.
	Workspaces      func(ctx context.Context, displayID *int64) ([]*jsonx.Object, error)
	SwitchWorkspace func(ctx context.Context, id string) error
	Close           func()
	// HonorsCursor: a shot leaves the cursor out when asked to.
	HonorsCursor bool
}

type askingKey struct{}

// AskingFrom is what OpenOwn calls when the computer asks at the desk
// before it shares the screen (the portal's dialog): the phone is told to
// approve it there. A no-op outside a session.
func AskingFrom(ctx context.Context) func() {
	if f, ok := ctx.Value(askingKey{}).(func()); ok {
		return f
	}
	return func() {}
}

// askingMessage is what the phone shows while the portal asks.
const askingMessage = "Approve screen sharing on the computer itself, with Allow Remote Interaction on: it asks only once"

// pickDisplay: the one asked for, else the primary, else the first.
func pickDisplay(list []ScreenDisplay, requested *int64) *ScreenDisplay {
	if requested != nil {
		for i := range list {
			if list[i].ID == *requested {
				return &list[i]
			}
		}
	}
	for i := range list {
		if list[i].Primary {
			return &list[i]
		}
	}
	if len(list) > 0 {
		return &list[0]
	}
	return nil
}

// macHelper: the Mac's computer-use helper is this session's.
func (s *Session) macHelper() bool { return s.helper && !s.ownGrabs }

// winLock: Windows with the Alma Screen service, its lock screen as a Mac's.
func (s *Session) winLock() *OwnScreen {
	if s.d.OwnGrabs == "windows" && s.own != nil && s.own.SessionState != nil && s.own.Unlock != nil {
		return s.own
	}
	return nil
}

// windowsListable: the phone may list the windows.
func (s *Session) windowsListable() bool {
	return s.macHelper() || (s.own != nil && s.own.Windows != nil)
}

func (s *Session) focusable() bool {
	return (s.own != nil && s.own.FocusWindow != nil) || s.macHelper()
}

// windowCloseKind: where the x sits on the phone follows the computer's.
func (s *Session) windowCloseKind() string {
	if s.own != nil && s.own.CloseWindow != nil {
		if s.d.OwnGrabs == "windows" {
			return "windows"
		}
		return "mac"
	}
	if s.macHelper() {
		return "mac"
	}
	return ""
}

// openOwnLocked opens the computer's own screen; until then the pump waits,
// and one that can't be opened says why in the status.
func (s *Session) openOwnLocked() {
	open := s.d.OpenOwn
	go func() {
		var own *OwnScreen
		problem := "Can't open this computer's screen"
		if open != nil {
			ctx := context.WithValue(s.ctx, askingKey{}, func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				if s.closed {
					return
				}
				s.sendStatusLocked(func(o *jsonx.Object) {
					o.Set("bound", false)
					o.Set("error", askingMessage)
				})
			})
			own, problem = open(ctx)
		}
		if own == nil {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.closed {
				return
			}
			// The phone says why; so does the log.
			s.openProblem = problem
			s.d.Logf("[screen-live] can't open the screen: %s", problem)
			s.hub.noteDiag("screen not opened: "+problem, s.id)
			s.sendStatusLocked(func(o *jsonx.Object) { o.Set("bound", false) })
			return
		}
		if s.isClosed() {
			ownClose(own)
			return
		}
		var displays []ScreenDisplay
		if own.Displays != nil {
			var err error
			if displays, err = own.Displays(s.ctx); err != nil {
				s.d.Logf("[screen-live] displays unavailable: %s", errMessage(err))
			}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed {
			go ownClose(own)
			return
		}
		s.displays = displays
		if chosen := pickDisplay(displays, s.opts.DisplayID); chosen != nil {
			id := chosen.ID
			s.displayID = &id
			s.display = shownDisplay{ID: chosen.ID, HasID: true, Width: chosen.Width, Height: chosen.Height, Scale: chosen.Scale}
		}
		s.own = own
		s.helper = true
		s.openProblem = ""
		s.captureFailures = 0
		s.hasReported = false
		s.reportedFailure = ""
		// Windows with the Alma Screen service: its lock screen, as a Mac's.
		s.watchLockLocked()
		if s.windowID != nil && own.FocusWindow != nil {
			// As on the Mac: the window comes forward (restored if
			// minimised, since the phone chose it) and its first capture
			// says where it is.
			wid := *s.windowID
			go func() {
				err := own.FocusWindow(s.ctx, wid)
				s.mu.Lock()
				defer s.mu.Unlock()
				if err != nil {
					if IsWindowClosed(err) {
						s.windowGoneLocked()
					} else {
						s.d.Logf("[screen-live] window focus failed: %s", errMessage(err))
					}
				}
				s.scheduleLocked(0)
			}()
			return
		}
		// No windows here: the display.
		s.windowID = nil
		s.sendStatusLocked(nil)
		s.scheduleLocked(0)
		s.watchWorkspacesLocked()
	}()
}

func ownClose(own *OwnScreen) {
	if own.Close != nil {
		own.Close()
	}
}

func (s *Session) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// ownProbeLocked: with the video up, the app's own capture has nothing to
// grab behind Windows' lock screen and just keeps the last picture: a tiny
// shot tells the phone to unlock it at the computer, and when the picture
// is back.
func (s *Session) ownProbeLocked() {
	s.pumpBusy = true
	own := s.own
	a := OwnShot{DisplayID: copyID(s.displayID), MaxWidth: windowProbeWidth, Quality: 0.3}
	go func() {
		_, err := own.Shot(s.ctx, a)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.pumpBusy = false
		if err == nil {
			if s.lockedAtComputer != "" {
				s.lockedAtComputer = ""
				s.notePhoneUnlockLocked()
				s.hub.noteDiag("unlocked at the computer", s.id)
				s.sendStatusLocked(nil)
			}
		} else if ce := CaptureErrorFor(err); ce.Code == "locked" && s.lockedAtComputer == "" && !s.locked {
			s.notOursToRelockLocked()
			s.lockedAtComputer = ce.Message
			s.d.Logf("[screen-live] the computer is locked: the phone is told to unlock it there")
			s.sendStatusLocked(nil)
		}
		if s.lockedAtComputer != "" {
			s.scheduleLocked(time.Second)
		} else {
			s.scheduleLocked(jpegInterval * 4)
		}
	}()
}

// ownShotLocked: the picture the app grabs, of the window shown alone
// (where the app can) or of the display. window: it was the window's.
func (s *Session) ownShotLocked(maxWidth, quality float64) (shoot func() (*Frame, *jsonx.Object, error), window bool) {
	own := s.own
	a := OwnShot{MaxWidth: maxWidth, Quality: quality, Cursor: s.cursorPlan().ShotCursor}
	if s.windowID != nil && !s.locked && own.ShotWindow != nil {
		a.WindowID = copyID(s.windowID)
		return func() (*Frame, *jsonx.Object, error) { return own.ShotWindow(s.ctx, a) }, true
	}
	a.DisplayID = copyID(s.displayID)
	return func() (*Frame, *jsonx.Object, error) {
		f, err := own.Shot(s.ctx, a)
		return f, nil, err
	}, false
}
