package capturehost

import (
	"context"
	"encoding/base64"
	"net/url"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The native app's screen routes (sl_winscreen.go, sl_winwindow.go,
// internal/secdesk), as window-capture-native-host.ts calls them: what
// the phone's Screen tab drives on Windows, where the server has no
// screen of its own.

// ScreenFrame is one JPEG (base64) and its size; Window is where a single
// window shown alone is now (its x-window header), nil for a display.
type ScreenFrame struct {
	Data          string
	Width, Height float64
	Window        *jsonx.Object
}

// HasHost is hasNativeHost: the native app has registered its routes.
func (s *Service) HasHost() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.host != nil
}

// ScreenShotArgs are a shot's: a display (nil: the primary) or a window.
type ScreenShotArgs struct {
	DisplayID *int64
	WindowID  *int64
	MaxWidth  float64
	Quality   float64
	Cursor    bool
}

const windowShotUnknown = "Update the Alma app on this computer to show a single window (window_closed)"

// ScreenGrab is nativeScreenShot, and nativeScreenShotWindow with a
// WindowID: a window shot without its x-window header (gone, or an app
// too old to know windows) fails with code window_closed.
func (s *Service) ScreenGrab(ctx context.Context, a ScreenShotArgs) (*ScreenFrame, error) {
	body := jsonx.NewObject()
	if a.WindowID != nil {
		body.Set("windowId", float64(*a.WindowID))
	}
	body.Set("maxWidth", a.MaxWidth)
	body.Set("quality", a.Quality)
	if a.WindowID == nil && a.DisplayID != nil {
		body.Set("displayId", float64(*a.DisplayID))
	}
	body.Set("cursor", a.Cursor)
	b, hdr, err := s.screenRaw(ctx, "/screen/shot", body, 10*time.Second)
	if err != nil {
		return nil, err
	}
	f := &ScreenFrame{Width: headerNumber(hdr.Get("x-width")), Height: headerNumber(hdr.Get("x-height"))}
	if a.WindowID != nil {
		if raw := hdr.Get("x-window"); raw != "" {
			if dec, derr := url.PathUnescape(raw); derr == nil {
				if v, perr := jsonx.Parse([]byte(dec)); perr == nil {
					f.Window, _ = jsonx.AsObject(v)
				}
			}
		}
		if f.Window == nil {
			return nil, &ScreenError{Message: windowShotUnknown, Code: "window_closed"}
		}
	}
	f.Data = base64.StdEncoding.EncodeToString(b)
	return f, nil
}

// headerNumber is Number(header) || 0.
func headerNumber(v string) float64 {
	n := jsonx.StringToNumber(v)
	if n != n {
		return 0
	}
	return n
}

// ScreenInput is nativeScreenInput: the phone's pointer, wheel and keys.
func (s *Service) ScreenInput(ctx context.Context, args any) error {
	_, _, err := s.screenRaw(ctx, "/screen/input", args, 5*time.Second)
	return err
}

// ScreenState is nativeScreenState: whether the session is locked, and
// whether the Alma Screen service is there to show and unlock it.
func (s *Service) ScreenState(ctx context.Context) (locked, service bool, err error) {
	v, err := s.ScreenPost(ctx, "/screen/state", jsonx.NewObject(), 5*time.Second)
	if err != nil {
		return false, false, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return false, false, nil
	}
	return o.Val("locked") == true, o.Val("service") == true, nil
}

// ScreenUnlock is nativeScreenUnlock: the password typed into Windows'
// sign-in screen; "unlocked", "not_locked" or "still_locked".
func (s *Service) ScreenUnlock(ctx context.Context, password string) (string, error) {
	body := jsonx.NewObject()
	body.Set("password", password)
	v, err := s.ScreenPost(ctx, "/screen/unlock", body, 25*time.Second)
	if err != nil {
		return "", err
	}
	if o, _ := jsonx.AsObject(v); o != nil {
		switch out := o.Val("outcome"); out {
		case "unlocked", "not_locked", "still_locked":
			return out.(string), nil
		}
	}
	return "", &ScreenError{Message: "The Alma app gave no answer to the unlock"}
}

// ScreenLock is nativeScreenLock.
func (s *Service) ScreenLock(ctx context.Context) error {
	_, _, err := s.screenRaw(ctx, "/screen/lock", jsonx.NewObject(), 5*time.Second)
	return err
}

// ScreenWindows is nativeScreenWindows: the windows the phone can pick
// from, front to back (each the app's object as it sent it).
func (s *Service) ScreenWindows(ctx context.Context, icons bool, thumbWidth float64) ([]any, error) {
	body := jsonx.NewObject()
	body.Set("icons", icons)
	body.Set("thumbWidth", thumbWidth)
	// Thumbnails draw every window: give a full desktop the time it takes.
	v, err := s.ScreenPost(ctx, "/screen/windows", body, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if o, _ := jsonx.AsObject(v); o != nil {
		if list, ok := o.Val("windows").([]any); ok {
			return list, nil
		}
	}
	return []any{}, nil
}

// ScreenFocus is nativeScreenFocusWindow: restored when minimised and
// brought to the front.
func (s *Service) ScreenFocus(ctx context.Context, windowID int64) error {
	return s.screenWindowCall(ctx, "/screen/focus", windowID)
}

// ScreenCloseWindow is nativeScreenCloseWindow: asked to close, as its x would.
func (s *Service) ScreenCloseWindow(ctx context.Context, windowID int64) error {
	return s.screenWindowCall(ctx, "/screen/close", windowID)
}

func (s *Service) screenWindowCall(ctx context.Context, path string, windowID int64) error {
	body := jsonx.NewObject()
	body.Set("windowId", float64(windowID))
	_, _, err := s.screenRaw(ctx, path, body, 5*time.Second)
	return err
}
