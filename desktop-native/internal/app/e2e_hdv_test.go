//go:build e2e

package app

// The remote screen and the docked simulator playing WebRTC video from a
// fake host (herdr.RTCFakeVideo: origin's signalling, H.264 keyframes of
// red and blue), where the build can decode it; stills otherwise.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdvFakeHost serves /ws/screen and /ws/simulator/ with a still, then
// video when asked.
func hdvFakeHost(t *testing.T, f *hdtFixtures) (*httptest.Server, func() []*herdr.RTCFakeVideo) {
	var mu sync.Mutex
	var videos []*herdr.RTCFakeVideo
	serve := func(w http.ResponseWriter, r *http.Request, width, height int, first ...map[string]any) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		var wmu sync.Mutex
		send := func(m map[string]any) {
			b, _ := json.Marshal(m)
			wmu.Lock()
			defer wmu.Unlock()
			_ = c.Write(context.Background(), websocket.MessageText, b)
		}
		v := &herdr.RTCFakeVideo{Send: send, W: width, H: height, OnError: func(err error) { t.Errorf("host: %v", err) }}
		mu.Lock()
		videos = append(videos, v)
		mu.Unlock()
		defer v.Close()
		for _, m := range first {
			send(m)
		}
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			var msg map[string]any
			if json.Unmarshal(data, &msg) == nil {
				v.Handle(msg)
			}
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/simulators", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"devices": f.Sims})
	})
	mux.HandleFunc("/ws/screen", func(w http.ResponseWriter, r *http.Request) {
		serve(w, r, 320, 208,
			map[string]any{"type": "status", "bound": true, "width": 320, "height": 208},
			map[string]any{"type": "frame", "data": base64.StdEncoding.EncodeToString(f.desk)})
	})
	mux.HandleFunc("/ws/simulator/", func(w http.ResponseWriter, r *http.Request) {
		serve(w, r, 192, 416,
			map[string]any{"type": "status", "state": "live", "name": "iPhone 17 Pro"},
			map[string]any{"type": "viewport", "width": 192, "height": 416},
			map[string]any{"type": "frame", "data": base64.StdEncoding.EncodeToString(f.phone)})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, func() []*herdr.RTCFakeVideo {
		mu.Lock()
		defer mu.Unlock()
		return append([]*herdr.RTCFakeVideo(nil), videos...)
	}
}

// hdvRedOrBlue tells whether the pixel at (x, y) DIPs is the video's.
func hdvRedOrBlue(img *image.RGBA, x, y int) (bool, [3]uint8) {
	o := img.PixOffset(x*2, y*2)
	r, g, b := img.Pix[o], img.Pix[o+1], img.Pix[o+2]
	return (r > 200 && g < 70 && b < 70) || (b > 200 && r < 70 && g < 70), [3]uint8{r, g, b}
}

func TestE2EHdvRemoteVideo(t *testing.T) {
	if !herdr.RTCVideoSupported() {
		t.Skip("no H.264 decoder in this build: stills only")
	}
	f := hdtLoadFixtures(t)
	srv, _ := hdvFakeHost(t, f)
	pane := &hdtPane{HostID: "mini", HostName: "Studio Mac", ID: "p1", Remote: true, Backend: &herdr.Backend{HostID: "mini", Base: srv.URL}}
	a, p, tt := hdtE2E(t, 1014, 784, func(a *App, c *ui.Context, pal *theme.Palette) {
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtRemoteScreen(c, pal, pane, func() {}) })
	})
	defer func() {
		if st := a.hdt().remotes[pane.HostID]; st != nil {
			st.live.Close()
		}
	}()
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		p.until(t, "the remote video", 20*time.Second, tt, func() bool {
			st := a.hdt().remotes[pane.HostID]
			return st != nil && st.live.State().Video && st.vid.bmp != nil && st.img == ui.ImageSource(st.vid.bmp)
		})
		st := a.hdt().remotes[pane.HostID]
		seq := st.vid.seq
		tt.Move(2, 2)
		hdtSettle(p, tt, 500*time.Millisecond)
		// The fake host paces frames in wall time; the tester's clock does
		// not, so wait for the next decoded frame in real time.
		p.until(t, scheme+": the video advancing", 5*time.Second, tt, func() bool { return st.vid.seq > seq })
		if ok, px := hdvRedOrBlue(tt.Image(), 507, 420); !ok {
			t.Errorf("%s: the screen's middle is %v, not the video", scheme, px)
		}
		if !tt.HasText("Live") || tt.HasText("Snapshots") {
			t.Errorf("%s: status %q", scheme, tt.Texts())
		}
		shot(t, tt, "hdv-remote-"+scheme)
	}
}

func TestE2EHdvSimulatorVideo(t *testing.T) {
	if !herdr.RTCVideoSupported() {
		t.Skip("no H.264 decoder in this build: stills only")
	}
	f := hdtLoadFixtures(t)
	srv, videos := hdvFakeHost(t, f)
	pane := &hdtPane{HostID: "mini", HostName: "Studio Mac", ID: "p1", Remote: true, Backend: &herdr.Backend{HostID: "mini", Base: srv.URL}}
	a, p, tt := hdtE2E(t, 340, 784, func(a *App, c *ui.Context, pal *theme.Palette) {
		ui.Box(c).Grow(1)
		a.hdtSimulatorDock(c, pal, pane)
	})
	a.hdt().dock = &hdtDockPref{Host: "mini", UDID: "SIM1", Name: "iPhone 17 Pro"}
	key := hdtSimKey("mini", "SIM1", false)
	defer func() {
		if st := a.hdt().sims[key]; st != nil {
			st.live.Close()
		}
	}()
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		p.until(t, "the simulator video", 20*time.Second, tt, func() bool {
			st := a.hdt().sims[key]
			return st != nil && st.live.State().Video && st.vid.bmp != nil && st.img == ui.ImageSource(st.vid.bmp)
		})
		tt.Move(2, 2)
		hdtSettle(p, tt, 500*time.Millisecond)
		shot(t, tt, "hdv-dock-"+scheme)
	}
	// Input goes over the data channel while it is open.
	st := a.hdt().sims[key]
	st.live.Button("home")
	p.until(t, "a button over the data channel", 5*time.Second, tt, func() bool {
		for _, v := range videos() {
			for _, m := range v.Input() {
				if m["type"] == "button" {
					return true
				}
			}
		}
		return false
	})
}
