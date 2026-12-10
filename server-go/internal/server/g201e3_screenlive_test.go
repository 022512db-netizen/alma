package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/capturehost"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/screenlive"
)

type fitHelper struct {
	calls []string
	reply string
	err   error
}

func (f *fitHelper) Call(_ context.Context, lane, cmd string, args any, timeout time.Duration) (any, error) {
	f.calls = append(f.calls, lane+"|"+cmd+"|"+jsonx.MarshalString(args)+"|"+timeout.String())
	if f.err != nil {
		return nil, f.err
	}
	v, err := jsonx.Parse([]byte(f.reply))
	if err != nil {
		return nil, err
	}
	return v, nil
}

func TestG201e3FitOps(t *testing.T) {
	h := &fitHelper{reply: `{"before":{"x":10,"y":20,"width":800,"height":600},"frame":{"x":10,"y":20,"width":390,"height":"tall"}}`}
	ops := screenFitOps(h)
	before, frame, err := ops.Fit(context.Background(), 42, 390, 844)
	if err != nil {
		t.Fatal(err)
	}
	if before != (screenlive.WindowFrame{X: 10, Y: 20, Width: 800, Height: 600}) || frame != (screenlive.WindowFrame{X: 10, Y: 20, Width: 390}) {
		t.Fatal(before, frame)
	}
	h.reply = `{"placed":true}`
	placed, err := ops.Place(context.Background(), 42, before, frame)
	if err != nil || !placed {
		t.Fatal(placed, err)
	}
	want := []string{
		`|fit_window|{"window_id":42,"width":390,"height":844}|5s`,
		`|place_window|{"window_id":42,"frame_x":10,"frame_y":20,"frame_width":800,"frame_height":600,"expect_x":10,"expect_y":20,"expect_width":390,"expect_height":0}|5s`,
	}
	if len(h.calls) != 2 || h.calls[0] != want[0] || h.calls[1] != want[1] {
		t.Fatalf("%q", h.calls)
	}
	h.reply = `{"placed":1}`
	if placed, _ := ops.Place(context.Background(), 42, before, frame); placed {
		t.Fatal("placed: 1")
	}
	h.reply = `null`
	if b, f, err := ops.Fit(context.Background(), 1, 1, 1); err != nil || b != (screenlive.WindowFrame{}) || f != (screenlive.WindowFrame{}) {
		t.Fatal(b, f, err)
	}
	h.err = &screenlive.HelperError{Code: "window_closed", Message: "gone"}
	if _, _, err := ops.Fit(context.Background(), 1, 1, 1); err != h.err {
		t.Fatal(err)
	}
	if _, err := ops.Place(context.Background(), 1, before, frame); err != h.err {
		t.Fatal(err)
	}
}

func TestG201e3PrivacyAndClock(t *testing.T) {
	s := &Server{Capture: &capturehost.Service{}}
	_, err := s.screenPrivacyPost(context.Background(), true, 8*time.Second)
	var se *capturehost.ScreenError
	if !errors.As(err, &se) || se.Message != "Open the Alma app on this computer to stream and control its screen" {
		t.Fatalf("%#v", err)
	}
	if d := s.screenSinceAction(); d < time.Hour {
		t.Fatal(d)
	}
}

func TestG201fScreenOnGoByDefault(t *testing.T) {
	for _, c := range []struct {
		goos, env string
		want      bool
	}{
		{"darwin", "", true}, {"darwin", "1", true}, {"darwin", "0", false},
		{"windows", "", true}, {"windows", "0", false}, {"linux", "1", true}, {"linux", "", true}, {"linux", "0", false},
	} {
		if got := screenLiveOnGo(c.goos, c.env); got != c.want {
			t.Fatalf("%s %q: %v", c.goos, c.env, got)
		}
	}
}
