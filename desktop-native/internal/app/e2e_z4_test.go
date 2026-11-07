//go:build e2e

package app

// z4's end-to-end checks against a real server (e2e-each.sh).

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// z4Fake is a brIabFake whose capture is a flat colour at a set size: a
// static page, so each colour reaches the phone as a single frame.
type z4Fake struct {
	*brIabFake
	mu   sync.Mutex
	w, h int
	c    color.RGBA
}

func (f *z4Fake) set(w, h int, c color.RGBA) {
	f.mu.Lock()
	f.w, f.h, f.c = w, h, c
	f.mu.Unlock()
}

func (f *z4Fake) Capture() ([]byte, error) {
	f.mu.Lock()
	w, h, c := f.w, f.h, f.c
	f.mu.Unlock()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for p := 0; p < len(img.Pix); p += 4 {
		img.Pix[p], img.Pix[p+1], img.Pix[p+2], img.Pix[p+3] = c.R, c.G, c.B, 255
	}
	var buf bytes.Buffer
	err := png.Encode(&buf, img)
	return buf.Bytes(), err
}

func z4Near(a, b color.RGBA) bool {
	d := func(x, y uint8) int { return max(int(x)-int(y), int(y)-int(x)) }
	return d(a.R, b.R) < 28 && d(a.G, b.G) < 28 && d(a.B, b.B) < 28
}

// TestE2EZ4IabRtc is the phone's live browser over WebRTC: a phone (pion
// with the OS's decoder, as herdr's receiver) asks for the video, the
// server forwards rtc_start with its ICE servers, the app offers H.264 and
// streams the page at its capture size; JPEGs stop while the track is up,
// the data channel carries input, and rtc_stop brings a JPEG back at once.
func TestE2EZ4IabRtc(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	resp, err := http.Get(base + "/api/iab/host")
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&info)
	resp.Body.Close()
	if resp.StatusCode != 200 || info["live"] != true {
		t.Skip("server has no live relay (server-patches/iab-live-host.patch not applied)")
	}

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	var fakesMu sync.Mutex
	fakes := map[string]*z4Fake{}
	a.brIab().newFake = func(tab *bpTab) brIabPage {
		f := &z4Fake{brIabFake: &brIabFake{url: tab.url}, w: 200, h: 100, c: color.RGBA{255, 255, 255, 255}}
		fakesMu.Lock()
		fakes[tab.id] = f
		fakesMu.Unlock()
		return f
	}
	tt := ui.NewTester(a.View, 1280, 800)
	ws := k3Post(t, base, "/api/workspaces", map[string]any{"path": t.TempDir(), "name": "z4 rtc"})
	wsID, _ := ws["id"].(string)
	th := k3Post(t, base, "/api/threads", map[string]any{"title": "z4 rtc", "workspaceId": wsID})
	threadID, _ := th["id"].(string)
	if wsID == "" || threadID == "" {
		t.Fatalf("workspace %v thread %v", ws, th)
	}
	a.Connect(base)
	defer a.Close()
	p.until(t, "host registered", 20*time.Second, tt, func() bool {
		ok, _ := brIabHostInfo(base)
		return ok && a.brIab().host.Live()
	})
	if code, out := brIabCall(t, p, tt, base, "navigate", map[string]any{"url": "https://example.test/z4", "workspace": wsID}); code != 200 {
		t.Fatalf("navigate: %d %v", code, out)
	}
	ph := k3DialPhone(t, base, threadID)
	defer ph.c.CloseNow()
	if st := ph.expect(t, p, tt, "status bound", k3Typ("status")); st["bound"] != true {
		t.Fatalf("status: %v", st)
	}
	tabs := k3Tabs(ph.expect(t, p, tt, "tabs", k3Typ("tabs")))
	fakesMu.Lock()
	fk := fakes[tabs[0]["id"].(string)]
	fakesMu.Unlock()
	ph.expect(t, p, tt, "first JPEG", k3Typ("frame"))

	// A page bigger than the JPEG path's 1024x768: the video keeps it whole.
	red, blue, green := color.RGBA{220, 30, 30, 255}, color.RGBA{30, 30, 220, 255}, color.RGBA{30, 200, 60, 255}
	fk.set(1600, 1000, red)
	ph.send(t, map[string]any{"type": "rtc_start"})
	first := ph.expect(t, p, tt, "rtc_offer", func(m map[string]any) bool { return m["type"] == "rtc_offer" || m["type"] == "rtc" })
	if first["type"] == "rtc" {
		if herdr.Z4RTCAvailable() {
			t.Skip("the server answers rtc_start itself (iab-live-host.patch before z4)")
		}
		if first["state"] != "unavailable" {
			t.Fatalf("rtc without an encoder: %v", first)
		}
		return
	}
	sdp, _ := first["sdp"].(string)
	ice, _ := first["iceServers"].([]any)
	if !strings.Contains(sdp, "H264") || len(ice) == 0 {
		t.Fatalf("offer: iceServers %v sdp:\n%s", ice, sdp)
	}
	t.Logf("offered ICE servers: %v", ice)
	// Loopback host candidates connect; the phone does not dial out.
	r, err := herdr.Z4RTCReceive(sdp, nil, func(m any) {
		b, _ := json.Marshal(m)
		_ = ph.c.Write(context.Background(), websocket.MessageText, b)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	// The host's candidates, as they come.
	stopICE := make(chan struct{})
	go func() {
		seen := 0
		for {
			select {
			case <-stopICE:
				return
			case <-time.After(20 * time.Millisecond):
			}
			ph.mu.Lock()
			var cands []any
			for ; seen < len(ph.msgs); seen++ {
				if m := ph.msgs[seen]; m["type"] == "rtc_ice" {
					cands = append(cands, m["candidate"])
				}
			}
			ph.mu.Unlock()
			for _, c := range cands {
				r.AddICE(c)
			}
		}
	}()
	defer close(stopICE)
	ph.expect(t, p, tt, "rtc connected", func(m map[string]any) bool { return m["type"] == "rtc" && m["state"] == "connected" })
	jpegCount := func() int {
		ph.mu.Lock()
		defer ph.mu.Unlock()
		n := 0
		for _, m := range ph.msgs {
			if m["type"] == "frame" {
				n++
			}
		}
		return n
	}
	decoded := func(what string, w, h int, c color.RGBA) {
		t.Helper()
		p.until(t, what, 15*time.Second, tt, func() bool {
			img := r.Latest()
			return img != nil && img.Rect.Dx() == w && img.Rect.Dy() == h && z4Near(img.RGBAAt(w/2, h/2), c)
		})
	}
	decoded("red at 1600x1000 over the track", 1600, 1000, red)
	jpegsBefore := jpegCount()
	fk.set(1600, 1000, blue)
	decoded("blue over the track", 1600, 1000, blue)
	if jpegs := jpegCount(); jpegs != jpegsBefore {
		t.Fatalf("%d JPEG frames went out while the track was up", jpegs-jpegsBefore)
	}

	// Input over the data channel reaches the page; rtc_* there is ignored.
	p.until(t, "data channel open", 10*time.Second, tt, func() bool { return r.Input(`{"type":"rtc_stop"}`) })
	if !r.Input(`{"type":"tap","x":33,"y":44}`) {
		t.Fatal("data channel closed")
	}
	p.until(t, "tap over the data channel", 10*time.Second, tt, func() bool { return fk.saw(`(33, 44, "click", "left", 1)`) })
	fk.set(1600, 1000, green)
	decoded("still streaming after an rtc_stop on the channel", 1600, 1000, green)

	// rtc_stop: closed, and the latest picture as a JPEG at once.
	ph.send(t, map[string]any{"type": "rtc_stop"})
	if st := ph.expect(t, p, tt, "rtc closed", k3Typ("rtc")); st["state"] != "closed" {
		t.Fatalf("rtc after stop: %v", st)
	}
	ph.expect(t, p, tt, "JPEG after stop", k3Typ("frame"))

	// Relay-only with no TURN server offered: failed, with iab-live.ts's error.
	turn := false
	for _, s := range ice {
		if b, _ := json.Marshal(s); strings.Contains(string(b), `"turn`) {
			turn = true
		}
	}
	if !turn {
		ph.send(t, map[string]any{"type": "rtc_start", "relayOnly": true})
		if st := ph.expect(t, p, tt, "relay-only rtc", k3Typ("rtc")); st["state"] != "failed" {
			t.Fatalf("relay-only rtc: %v", st)
		}
		if e := ph.expect(t, p, tt, "relay-only error", k3Typ("error")); e["message"] != "No TURN server available for a relay-only connection" {
			t.Fatalf("relay-only error: %v", e)
		}
	}
}
