package recorder

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"strings"
	"sync"
	"testing"
)

// fakeWlroots stands in for linuxscreen.Tools: no compositor, grim or
// Wayland socket is reached.
type fakeWlroots struct {
	mu         sync.Mutex
	screencopy bool
	probed     *bool
	probes     int
	comp       string
	app, title string
	shot       []byte
	shotErr    error
	shotArgs   []float64
}

func (f *fakeWlroots) Screencopy() *bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.probed
}

func (f *fakeWlroots) ProbeScreencopy() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probes++
	v := f.screencopy
	f.probed = &v
	return v
}

func (f *fakeWlroots) Compositor() string { return f.comp }

func (f *fakeWlroots) ActiveWindow() (string, string, bool) {
	return f.app, f.title, f.app != ""
}

func (f *fakeWlroots) ScreenShot(maxLongEdge, quality float64) ([]byte, error) {
	f.mu.Lock()
	f.shotArgs = append(f.shotArgs, maxLongEdge, quality)
	f.mu.Unlock()
	return f.shot, f.shotErr
}

func wlEnv(vals map[string]string) func(string) string {
	return func(k string) string { return vals[k] }
}

func testJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 40))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(3, 3, color.RGBA{10, 20, 30, 255})
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestG433WlrootsStart: a Wayland session asks the compositor about
// wlr-screencopy before deciding; one that offers it records, one that
// doesn't is refused as before.
func TestG433WlrootsStart(t *testing.T) {
	env := wlEnv(map[string]string{"XDG_SESSION_TYPE": "wayland", "WAYLAND_DISPLAY": "wayland-1"})
	for _, yes := range []bool{true, false} {
		wl := &fakeWlroots{screencopy: yes}
		h := newHarness(t, nil, func(o *Options) {
			o.GOOS, o.Getenv, o.Wlroots = "linux", env, wl
		})
		h.r.Start()
		h.settle()
		if wl.probes != 1 {
			t.Fatalf("screencopy %v: %d probes", yes, wl.probes)
		}
		if h.r.Running() != yes || h.logged("Wayland session detected") == yes {
			t.Fatalf("screencopy %v: running %v", yes, h.r.Running())
		}
		h.r.Stop()
	}

	// Hyprland says so itself: no probe needed once asked.
	wl := &fakeWlroots{}
	no := false
	wl.probed = &no
	h := newHarness(t, nil, func(o *Options) {
		o.GOOS, o.Wlroots = "linux", wl
		o.Getenv = wlEnv(map[string]string{"XDG_SESSION_TYPE": "wayland", "WAYLAND_DISPLAY": "wayland-1", "HYPRLAND_INSTANCE_SIGNATURE": "x"})
	})
	h.r.Start()
	if !h.r.Running() || wl.probes != 0 {
		t.Fatalf("hyprland: running %v probes %d", h.r.Running(), wl.probes)
	}

	// A stop while the probe is out calls the start off.
	wl2 := &fakeWlroots{screencopy: true}
	h2 := newHarness(t, nil, func(o *Options) { o.GOOS, o.Getenv, o.Wlroots = "linux", env, wl2 })
	h2.r.mu.Lock()
	h2.r.startLocked()
	h2.r.stopLocked()
	h2.r.mu.Unlock()
	h2.settle()
	if h2.r.Running() {
		t.Fatal("started after a stop")
	}
}

// TestG433GrimCapture: on a wlroots compositor the frame is grim's, its
// JPEG kept for a full capture; an asleep monitor is an empty frame and a
// picture that does not decode says so.
func TestG433GrimCapture(t *testing.T) {
	wl := &fakeWlroots{comp: "hyprland", shot: testJPEG(t)}
	h := newHarness(t, nil, func(o *Options) {
		o.GOOS, o.Wlroots = "linux", wl
		o.HostShot = func(context.Context, int, float64) ([]byte, error) { return nil, errors.New("host asked") }
	})
	img, p, err := h.r.captureScreen(false)
	if err != nil || img.empty() || img.w != 64 || p == "" {
		t.Fatalf("full: %v %v %q", err, img, p)
	}
	if b, _ := os.ReadFile(p); !bytes.Equal(b, wl.shot) {
		t.Fatal("JPEG not grim's bytes")
	}
	img, p, err = h.r.captureScreen(true)
	if err != nil || img.empty() || p != "" {
		t.Fatalf("compare: %v %q", err, p)
	}
	if got := wl.shotArgs; len(got) != 4 || got[0] != fullCaptureMaxLongEdge || got[1] != 0.7 || got[2] != float64(max(cmpWidth, cmpHeight)) || got[3] != compareCaptureQuality {
		t.Fatalf("grim args %v", got)
	}
	if !h.logged("capturing through grim") {
		t.Fatal("no grim log")
	}

	wl.shot = nil
	if img, _, err := h.r.captureScreen(false); err != nil || !img.empty() {
		t.Fatalf("asleep: %v", err)
	}
	wl.shot = []byte("not a picture")
	if _, _, err := h.r.captureScreen(false); err == nil || err.Error() != "grim gave a picture that did not decode" {
		t.Fatalf("undecodable: %v", err)
	}
	wl.shot, wl.shotErr = nil, errors.New("grim gave no picture within 3s")
	if _, _, err := h.r.captureScreen(false); err == nil {
		t.Fatal("grim error lost")
	}

	// No compositor (X11): the native app's picture, as before.
	wl.comp, wl.shotArgs = "", nil
	if _, _, err := h.r.captureScreen(false); err == nil || !strings.Contains(err.Error(), "host asked") || wl.shotArgs != nil {
		t.Fatalf("x11: %v %v", err, wl.shotArgs)
	}
}

// TestG433WlrootsFocus: the compositor names the focused app and its
// title (a window_title event, once per change); xdotool is not asked.
func TestG433WlrootsFocus(t *testing.T) {
	wl := &fakeWlroots{comp: "niri", app: "firefox", title: "Docs"}
	polled := false
	h := newHarness(t, nil, func(o *Options) {
		o.GOOS, o.Wlroots = "linux", wl
		o.Getenv = wlEnv(map[string]string{"DISPLAY": ":0"})
		o.FocusPoll = func(context.Context) (string, error) { polled = true; return "", nil }
	})
	h.r.Start()
	h.settle()
	for range 2 {
		h.r.pollFrontmostWindow()
		h.settle()
	}
	wl.title = "Mail"
	h.r.pollFrontmostWindow()
	h.settle()
	if polled {
		t.Fatal("xdotool asked on a wlroots compositor")
	}
	h.r.mu.Lock()
	app := h.r.front.appName
	h.r.mu.Unlock()
	if app != "firefox" {
		t.Fatalf("front app %v", app)
	}
	got := h.rows(`SELECT app_name || ':' || json_extract(data, '$.title') || ':' || json_extract(data, '$.source') FROM activity_events WHERE kind='window_title' ORDER BY timestamp, rowid`)
	if strings.Join(got, ",") != "firefox:Docs:window,firefox:Mail:window" {
		t.Fatalf("title events %v", got)
	}

	// Nothing focused: nothing changes.
	wl.app = ""
	h.r.pollFrontmostWindow()
	h.settle()
	if n := h.rows(`SELECT count(*) FROM activity_events WHERE kind='window_title'`); n[0] != "2" {
		t.Fatalf("events %v", n)
	}
}
