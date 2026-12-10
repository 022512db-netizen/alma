package server

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/capturehost"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/screenlive"
)

// fakeRoutes is the native app's screen routes, in-test.
type fakeRoutes struct {
	mu      sync.Mutex
	host    bool
	locked  bool
	calls   []string
	grabErr error
}

func (f *fakeRoutes) note(c string) { f.mu.Lock(); defer f.mu.Unlock(); f.calls = append(f.calls, c) }

func (f *fakeRoutes) HasHost() bool { return f.host }

func (f *fakeRoutes) ScreenGrab(_ context.Context, a capturehost.ScreenShotArgs) (*capturehost.ScreenFrame, error) {
	id := func(p *int64) string {
		if p == nil {
			return "-"
		}
		return jsonx.FormatNumber(float64(*p))
	}
	f.note("grab d=" + id(a.DisplayID) + " w=" + id(a.WindowID) + " max=" + jsonx.FormatNumber(a.MaxWidth) + " q=" + jsonx.FormatNumber(a.Quality) + " c=" + jsonx.MarshalString(a.Cursor))
	if f.grabErr != nil {
		return nil, f.grabErr
	}
	fr := &capturehost.ScreenFrame{Data: "QUJD", Width: 100, Height: 50}
	if a.WindowID != nil {
		fr.Window = jsonx.NewObject()
		fr.Window.Set("app", "Notepad")
	}
	return fr, nil
}

func (f *fakeRoutes) ScreenInput(_ context.Context, args any) error {
	f.note("input " + jsonx.MarshalString(args))
	return nil
}

func (f *fakeRoutes) ScreenState(context.Context) (bool, bool, error) {
	f.note("state")
	return f.locked, true, nil
}

func (f *fakeRoutes) ScreenUnlock(_ context.Context, pw string) (string, error) {
	f.note("unlock")
	return "still_locked", nil
}

func (f *fakeRoutes) ScreenLock(context.Context) error { f.note("lock"); return nil }

func (f *fakeRoutes) ScreenWindows(_ context.Context, icons bool, thumbWidth float64) ([]any, error) {
	f.note("windows " + jsonx.MarshalString(icons) + " " + jsonx.FormatNumber(thumbWidth))
	w := jsonx.NewObject()
	w.Set("id", 9.0)
	return []any{w, "junk"}, nil
}

func (f *fakeRoutes) ScreenFocus(_ context.Context, id int64) error {
	f.note("focus " + jsonx.FormatNumber(float64(id)))
	return &capturehost.ScreenError{Code: "window_closed", Message: "That window is gone"}
}

func (f *fakeRoutes) ScreenCloseWindow(_ context.Context, id int64) error {
	f.note("close " + jsonx.FormatNumber(float64(id)))
	return nil
}

func TestG201g3NoAppNoScreen(t *testing.T) {
	own, problem := openWindowsScreen(&fakeRoutes{}, func() []any { return nil })
	if own != nil || problem != "Open the Alma app on this computer to stream and control its screen" {
		t.Fatal(own, problem)
	}
}

func TestG201g3RoutesAndErrors(t *testing.T) {
	f := &fakeRoutes{host: true}
	own, problem := openWindowsScreen(f, func() []any { return nil })
	if own == nil || problem != "" || !own.HonorsCursor {
		t.Fatal(problem)
	}
	ctx := context.Background()
	d, w := int64(65537), int64(9)
	fr, err := own.Shot(ctx, screenlive.OwnShot{DisplayID: &d, WindowID: &w, MaxWidth: 1280, Quality: 0.7, Cursor: true})
	if err != nil || fr.Data != "QUJD" || fr.Width != 100 {
		t.Fatal(fr, err)
	}
	fr, win, err := own.ShotWindow(ctx, screenlive.OwnShot{WindowID: &w, MaxWidth: 640, Quality: 0.5})
	if err != nil || fr.Height != 50 || win.Val("app") != "Notepad" {
		t.Fatal(fr, win, err)
	}
	want := []string{
		`grab d=65537 w=- max=1280 q=0.7 c=true`,
		`grab d=- w=9 max=640 q=0.5 c=false`,
	}
	if strings.Join(f.calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls\n%s", strings.Join(f.calls, "\n"))
	}
	// The app's codes reach the session: the lock screen, a window gone.
	f.grabErr = &capturehost.ScreenError{Code: "locked", Message: "This computer is locked"}
	_, err = own.Shot(ctx, screenlive.OwnShot{})
	if ce := screenlive.CaptureErrorFor(err); ce.Code != "locked" || ce.Message != "This computer is locked" {
		t.Fatal(ce)
	}
	if err := own.FocusWindow(ctx, 9); !screenlive.IsWindowClosed(err) {
		t.Fatal(err)
	}
	list, err := own.Windows(ctx, true, 400)
	if err != nil || len(list) != 1 || list[0].Val("id") != 9.0 {
		t.Fatal(list, err)
	}
	if err := own.Input(ctx, jsonx.NewObject()); err != nil {
		t.Fatal(err)
	}
	if out, err := own.Unlock(ctx, "pw"); out != "still_locked" || err != nil {
		t.Fatal(out, err)
	}

	// Re-locked as the phone leaves, unless it already is.
	f.calls = nil
	if err := ownRelock(ctx, f); err != nil || strings.Join(f.calls, ",") != "state,lock" {
		t.Fatal(f.calls, err)
	}
	f.calls, f.locked = nil, true
	if err := ownRelock(ctx, f); err != nil || strings.Join(f.calls, ",") != "state" {
		t.Fatal(f.calls, err)
	}
}

func TestG201g3WindowsDisplays(t *testing.T) {
	mon := func(id any, label string, w, h, scale float64, primary bool) any {
		o := jsonx.NewObject()
		o.Set("id", id)
		o.Set("label", label)
		b := jsonx.NewObject()
		b.Set("x", 0.0)
		b.Set("y", 0.0)
		b.Set("width", w)
		b.Set("height", h)
		o.Set("bounds", b)
		o.Set("scaleFactor", scale)
		o.Set("primary", primary)
		return o
	}
	got := windowsDisplays([]any{
		mon(65537.0, "DELL U2720Q", 2560, 1440, 1.5, true),
		mon("x", "skipped", 1, 1, 1, false),
		mon(65539.0, `\\.\DISPLAY2`, 1920, 1080, 1, false),
		mon(65541.0, "Virtual Display", 1280, 720, 0, false),
		mon(65543.0, "Virtual Display", 1280, 720, 1, false),
	})
	want := []screenlive.ScreenDisplay{
		{ID: 65537, Name: "DELL U2720Q", Width: 2560, Height: 1440, Scale: 1.5, Primary: true},
		{ID: 65539, Name: "Display 2", Width: 1920, Height: 1080, Scale: 1},
		{ID: 65541, Name: "Virtual Display 3", Width: 1280, Height: 720, Scale: 1},
		{ID: 65543, Name: "Virtual Display 4", Width: 1280, Height: 720, Scale: 1},
	}
	if len(got) != len(want) {
		t.Fatal(got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d: %+v", i, got[i])
		}
	}
}

func TestG201g3WiredOnWindows(t *testing.T) {
	s := &Server{}
	var d screenlive.Deps
	s.screenLiveOwn(&d, &fakeRoutes{})
	if d.OwnGrabs != "windows" || d.HelperAvailable() || d.OpenOwn == nil || d.OwnRelock == nil {
		t.Fatal(d.OwnGrabs)
	}
	if own, problem := d.OpenOwn(context.Background()); own != nil || !strings.HasPrefix(problem, "Open the Alma app") {
		t.Fatal(problem)
	}
}
