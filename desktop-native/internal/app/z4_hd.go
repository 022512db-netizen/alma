package app

// The phone's live view at full detail once its WebRTC video is up
// (iabManager.setFrameDetail / setHdRender / captureHdFrame). The H.264
// encoder reads these captures, so a page on a display under 2x renders
// at 2x for it: WebView2 lays the page out at deviceScaleFactor 2 in its
// own CSS size (Emulation.setDeviceMetricsOverride, width and height 0 so
// it follows the view; Electron enlarges the <webview> element instead,
// which a top-level WebView2 doesn't need) and captures it with a viewport
// clip at scale 1; WebKit on macOS paints the snapshot afresh at 2x
// (CapturePageScaled). WebKitGTK has neither and sends what the screen
// shows. The agent's viewport override turns it off, as in Electron.
// Frames come every 33 ms while the video is connected (the screencast's
// paints, capped by the bridge's maxFramerate 30), 66 ms otherwise.

import (
	"encoding/base64"
	"image"
	"log"
	"os"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

const (
	z4HdDSF        = 2.0
	z4HdFrameEvery = time.Second / 30
	z4HdScaleEvery = 2 * time.Second // how long a display's scale is trusted
)

type z4HdPage struct {
	on      bool // our device-metrics override is in force (WebView2)
	scale   float64
	scaleAt time.Time
}

var (
	z4HdMu    sync.Mutex
	z4HdWant  = map[*k3LiveSess]brIabPage{} // sessions whose video is up
	z4HdPages = map[brIabPage]*z4HdPage{}
)

// z4FrameEvery is the live session's capture interval.
func (ss *k3LiveSess) z4FrameEvery() time.Duration {
	z4RtcMu.Lock()
	r := z4RtcAll[ss]
	z4RtcMu.Unlock()
	if r != nil {
		r.mu.Lock()
		up := r.sess != nil && r.connected
		r.mu.Unlock()
		if up {
			return z4HdFrameEvery
		}
	}
	return k3LiveFrameEvery
}

// z4Capture is p.Capture, at 2x while ss has a video session
// (k3LiveSess.frame): the picture as pixels where the page hands them over
// (z4Shot), else as a PNG, and the bytes that tell one capture from the
// next.
func (ss *k3LiveSess) z4Capture(p brIabPage) (image.Image, []byte, error) {
	z4RtcMu.Lock()
	r := z4RtcAll[ss]
	z4RtcMu.Unlock()
	want := false
	if r != nil {
		r.mu.Lock()
		want = r.sess != nil
		r.mu.Unlock()
	}
	ss.mu.Lock()
	tab, vw, vh := ss.tab, ss.vpW, ss.vpH
	ss.mu.Unlock()

	z4HdMu.Lock()
	old, had := z4HdWant[ss]
	if want {
		z4HdWant[ss] = p
	} else {
		delete(z4HdWant, ss)
	}
	z4HdMu.Unlock()
	if had && old != p {
		z4HdSync(old, "")
	}
	if !had && want {
		z4HdWatch(ss)
	}
	tabID := ""
	if tab != nil {
		tabID = tab.id
	}
	if !z4HdSync(p, tabID) {
		return z4Shot(p, 0)
	}
	if brIabHasCDP(p) {
		if vw > 0 && vh > 0 {
			// A clip keeps the capture's scale at 1: without one Chromium
			// captures under a temporary scale that input kept after it.
			res, err := brIabSend(p, "Page.captureScreenshot", map[string]any{
				"format": "png", "optimizeForSpeed": true,
				"clip": map[string]any{"x": 0, "y": 0, "width": vw, "height": vh, "scale": 1},
			})
			if err == nil {
				if s, _ := res["data"].(string); s != "" {
					if b, err := base64.StdEncoding.DecodeString(s); err == nil {
						return nil, b, nil
					}
				}
			}
		}
		return z4Shot(p, 0)
	}
	return z4Shot(p, z4HdDSF)
}

// z4Shot captures p at scale (as the screen shows it for 0). A page on
// macOS (and Linux, at screen scale) comes as pixels: WebKit's snapshot copied out, where the PNG cost
// a TIFF and a PNG encode on the main thread and a decode here, frame
// after frame, which left the phone's browser stuttering and the Mac's
// window with it (Discord: EC).
func z4Shot(p brIabPage, scale float64) (image.Image, []byte, error) {
	v, ok := p.(brIabView)
	if ok && (runtime.GOOS == "darwin" || runtime.GOOS == "linux") {
		img, err := v.v.CapturePageImage(scale)
		if err != nil {
			return nil, nil, err
		}
		return img, z4PixKey(img), nil
	}
	if ok && scale > 0 {
		b, err := v.v.CapturePageScaled(scale)
		return nil, b, err
	}
	b, err := p.Capture()
	return nil, b, err
}

// z4PixKey is the pixels of img, to tell a still page's captures apart;
// nil (always new) for a kind it doesn't know.
func z4PixKey(img image.Image) []byte {
	switch m := img.(type) {
	case *image.RGBA:
		return m.Pix
	case *image.NRGBA:
		return m.Pix
	}
	return nil
}

// z4HdWatch drops ss's claim when the session ends.
func z4HdWatch(ss *k3LiveSess) {
	go func() {
		<-ss.ctx.Done()
		z4HdMu.Lock()
		p, ok := z4HdWant[ss]
		delete(z4HdWant, ss)
		z4HdMu.Unlock()
		if ok {
			z4HdSync(p, "")
		}
	}()
}

// z4HdSync brings p's render in line with its viewers and reports whether
// captures of it are to be taken at 2x. tabID ("" when unknown) is checked
// for the agent's viewport override.
func z4HdSync(p brIabPage, tabID string) bool {
	if p == nil {
		return false
	}
	vp := tabID != "" && brIabVpOf(tabID) != nil
	z4HdMu.Lock()
	want := false
	for _, q := range z4HdWant {
		if q == p {
			want = true
			break
		}
	}
	st := z4HdPages[p]
	if st == nil {
		if !want {
			z4HdMu.Unlock()
			return false
		}
		st = &z4HdPage{}
		z4HdPages[p] = st
	}
	scale, fresh := st.scale, time.Since(st.scaleAt) < z4HdScaleEvery
	z4HdMu.Unlock()
	if want && !fresh {
		scale = z4HdDisplayScale(p)
		z4HdMu.Lock()
		st.scale, st.scaleAt = scale, time.Now()
		z4HdMu.Unlock()
	}
	hd := want && !vp && z4HdDSF/scale > 1.01
	cdp := brIabHasCDP(p)

	z4HdMu.Lock()
	on := st.on
	if !want {
		delete(z4HdPages, p)
	}
	z4HdMu.Unlock()
	switch {
	case hd && cdp && !on:
		if _, err := brIabSend(p, "Emulation.setDeviceMetricsOverride", map[string]any{
			"width": 0, "height": 0, "deviceScaleFactor": z4HdDSF, "mobile": false,
		}); err != nil {
			return false
		}
		log.Printf("[iab-hd] on factor=%s", strconv.FormatFloat(z4HdDSF/scale, 'f', -1, 64))
		z4HdMu.Lock()
		st.on = true
		z4HdMu.Unlock()
	case !hd && on:
		z4HdMu.Lock()
		st.on = false
		z4HdMu.Unlock()
		log.Printf("[iab-hd] off agent=%v", vp)
		// The agent's own emulation replaced ours; otherwise put the
		// page back.
		if !vp {
			_, _ = brIabSend(p, "Emulation.clearDeviceMetricsOverride", nil)
		}
	}
	return hd
}

// z4HdDisplayScale is the scale of the display p's window is on
// (displayScaleFor), or ALMA_IAB_DISPLAY_SCALE in a development build.
func z4HdDisplayScale(p brIabPage) float64 {
	if !mygo.App.IsPackaged() {
		if f, _ := strconv.ParseFloat(os.Getenv("ALMA_IAB_DISPLAY_SCALE"), 64); f > 0 {
			return f
		}
	}
	v, ok := p.(brIabView)
	if !ok || v.v == nil || v.v.IsDestroyed() {
		return 1
	}
	w := v.v.Window()
	if w == nil {
		return 1
	}
	return max(1, mygo.Screen.DisplayMatching(w.Bounds()).ScaleFactor)
}
