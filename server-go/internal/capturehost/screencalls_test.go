package capturehost

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestScreenCalls(t *testing.T) {
	type call struct{ path, body string }
	var calls []call
	replies := map[string]func(w http.ResponseWriter){}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, call{r.URL.Path, string(b)})
		if f := replies[r.URL.Path]; f != nil {
			f(w)
			return
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()
	s := &Service{host: &host{url: srv.URL, token: "0123456789abcdef"}}
	ctx := context.Background()
	last := func(path, body string) {
		t.Helper()
		if len(calls) == 0 || calls[len(calls)-1] != (call{path, body}) {
			t.Fatalf("%+v, want %s %s", calls, path, body)
		}
	}

	replies["/screen/shot"] = func(w http.ResponseWriter) {
		w.Header().Set("x-width", "1280")
		w.Header().Set("x-height", "bad")
		_, _ = w.Write([]byte{0xff, 0xd8, 0xff})
	}
	d := int64(65537)
	f, err := s.ScreenGrab(ctx, ScreenShotArgs{DisplayID: &d, MaxWidth: 1600, Quality: 0.7, Cursor: true})
	if err != nil || f.Data != "/9j/" || f.Width != 1280 || f.Height != 0 || f.Window != nil {
		t.Fatalf("%+v %v", f, err)
	}
	last("/screen/shot", `{"maxWidth":1600,"quality":0.7,"displayId":65537,"cursor":true}`)

	// A window shot without x-window: gone, or an app that knows no windows.
	w := int64(42)
	_, err = s.ScreenGrab(ctx, ScreenShotArgs{WindowID: &w, MaxWidth: 800, Quality: 0.6})
	var se *ScreenError
	if !errors.As(err, &se) || se.Code != "window_closed" || se.Message != windowShotUnknown {
		t.Fatalf("%#v", err)
	}
	last("/screen/shot", `{"windowId":42,"maxWidth":800,"quality":0.6,"cursor":false}`)
	replies["/screen/shot"] = func(w http.ResponseWriter) {
		w.Header().Set("x-window", url.PathEscape(`{"app":"记事本 + more","title":"a","width":640,"height":480,"displayId":1}`))
		w.Header().Set("x-width", "640")
		_, _ = w.Write([]byte("jpg"))
	}
	f, err = s.ScreenGrab(ctx, ScreenShotArgs{WindowID: &w, MaxWidth: 800, Quality: 0.6})
	if err != nil || f.Window == nil || f.Window.Val("app") != "记事本 + more" || f.Width != 640 || f.Data != "anBn" {
		t.Fatalf("%+v %v", f, err)
	}

	if err := s.ScreenInput(ctx, map[string]any{"kind": "key", "key": "a"}); err != nil {
		t.Fatal(err)
	}
	last("/screen/input", `{"key":"a","kind":"key"}`)

	replies["/screen/state"] = func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"locked":true,"service":1}`)) }
	if l, sv, err := s.ScreenState(ctx); !l || sv || err != nil {
		t.Fatal(l, sv, err)
	}
	last("/screen/state", `{}`)
	// An app without the route is never locked here: 404 says update it.
	replies["/screen/state"] = func(w http.ResponseWriter) { w.WriteHeader(404) }
	if _, _, err := s.ScreenState(ctx); !errors.As(err, &se) || se.Message != screenUpdateApp {
		t.Fatalf("%#v", err)
	}

	replies["/screen/unlock"] = func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"outcome":"still_locked"}`)) }
	if out, err := s.ScreenUnlock(ctx, "pw\"1"); out != "still_locked" || err != nil {
		t.Fatal(out, err)
	}
	last("/screen/unlock", `{"password":"pw\"1"}`)
	replies["/screen/unlock"] = func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"outcome":"maybe"}`)) }
	if _, err := s.ScreenUnlock(ctx, "x"); !errors.As(err, &se) || se.Message != "The Alma app gave no answer to the unlock" {
		t.Fatalf("%#v", err)
	}

	if err := s.ScreenLock(ctx); err != nil {
		t.Fatal(err)
	}
	last("/screen/lock", `{}`)

	replies["/screen/windows"] = func(w http.ResponseWriter) {
		_, _ = w.Write([]byte(`{"windows":[{"id":7,"app":"Code"}]}`))
	}
	list, err := s.ScreenWindows(ctx, true, 320)
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if o, _ := jsonx.AsObject(list[0]); o == nil || o.Val("app") != "Code" {
		t.Fatalf("%#v", list[0])
	}
	last("/screen/windows", `{"icons":true,"thumbWidth":320}`)
	replies["/screen/windows"] = func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"windows":{}}`)) }
	if list, err := s.ScreenWindows(ctx, false, 0); err != nil || list == nil || len(list) != 0 {
		t.Fatal(list, err)
	}

	if err := s.ScreenFocus(ctx, 9); err != nil {
		t.Fatal(err)
	}
	last("/screen/focus", `{"windowId":9}`)
	replies["/screen/close"] = func(w http.ResponseWriter) {
		w.WriteHeader(410)
		_, _ = w.Write([]byte(`{"error":"That window is gone","code":"window_closed"}`))
	}
	if err := s.ScreenCloseWindow(ctx, 9); !errors.As(err, &se) || se.Code != "window_closed" || se.Message != "That window is gone" {
		t.Fatalf("%#v", err)
	}
	last("/screen/close", `{"windowId":9}`)

	s.host = nil
	if _, err := s.ScreenGrab(ctx, ScreenShotArgs{}); !errors.As(err, &se) || se.Message != screenOpenApp {
		t.Fatalf("%#v", err)
	}
}
