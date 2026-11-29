package app

// `alma iab viewport`: IabManager.setViewport/clearViewport. WebView2 takes
// the same Emulation.* commands Electron sends. WebKit has no device-metrics
// override, so the page is laid out at the asked CSS size by sizing the web
// view to it, centred in the panel and, when it does not fit, scaled down
// with the page zoom (innerWidth/innerHeight still read the asked size).
// Touch emulation and the device scale factor are WebView2-only; the user
// agent override works everywhere and, as in Electron, outlives clear.

import (
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

type brIabVp struct {
	w, h    float64
	prev    float64 // the page zoom before the override
	zoom    float64 // the zoom last applied (0: none yet)
	cdp     bool
	applied chan struct{}
}

var (
	brIabVpMu sync.Mutex
	brIabVps  = map[string]*brIabVp{} // tab id
)

func brIabVpOf(tabID string) *brIabVp {
	brIabVpMu.Lock()
	defer brIabVpMu.Unlock()
	return brIabVps[tabID]
}

// brIabViewport answers /api/iab/viewport.
func (a *App) brIabViewport(b brIabTarget, body map[string]any) (int, any) {
	p := b.page
	width, height := brIabNum(body, "width", 0), brIabNum(body, "height", 0)
	if width == 0 || height == 0 {
		return a.brIabClearViewport(b)
	}
	mobile := body["mobile"] == true
	ua := brIabStr(body, "userAgent")
	if brIabHasCDP(p) {
		dsf := brIabNum(body, "deviceScaleFactor", 0)
		if dsf == 0 {
			dsf = 1
			if mobile {
				dsf = 3
			}
		}
		if _, err := brIabSend(p, "Emulation.setDeviceMetricsOverride", map[string]any{
			"width": width, "height": height, "deviceScaleFactor": dsf, "mobile": mobile,
			"screenWidth": width, "screenHeight": height,
		}); err != nil {
			return brIabFail(err)
		}
		if mobile {
			if _, err := brIabSend(p, "Emulation.setTouchEmulationEnabled", map[string]any{"enabled": true, "maxTouchPoints": 5}); err != nil {
				return brIabFail(err)
			}
		}
		if ua != "" {
			if _, err := brIabSend(p, "Emulation.setUserAgentOverride", map[string]any{"userAgent": ua}); err != nil {
				return brIabFail(err)
			}
		}
		brIabVpMu.Lock()
		brIabVps[b.tab.id] = &brIabVp{w: width, h: height, cdp: true}
		brIabVpMu.Unlock()
		return brIabOK(nil)
	}
	vp := &brIabVp{w: width, h: height, prev: 1, applied: make(chan struct{})}
	zp, _ := p.(brIabZoomPage)
	if zp != nil {
		if old := brIabVpOf(b.tab.id); old != nil && !old.cdp {
			vp.prev = old.prev
		} else if z := zp.Zoom(); z > 0 {
			vp.prev = z
		}
		if ua != "" {
			zp.SetUserAgent(ua)
		}
	}
	brIabVpMu.Lock()
	brIabVps[b.tab.id] = vp
	brIabVpMu.Unlock()
	z3EmuViewport(b, body, width, height) // z3_iab_emulate.go: device scale factor, screen, touch
	hasView := false
	a.brIabPeek(func() { hasView = b.tab.view != nil })
	if hasView {
		// The next frame sizes the view; wait for it (and a layout pass in
		// the page) so a screenshot right after sees the new size.
		select {
		case <-vp.applied:
			time.Sleep(120 * time.Millisecond)
		case <-time.After(2 * time.Second):
		}
	}
	return brIabOK(nil)
}

func (a *App) brIabClearViewport(b brIabTarget) (int, any) {
	brIabVpMu.Lock()
	vp := brIabVps[b.tab.id]
	delete(brIabVps, b.tab.id)
	brIabVpMu.Unlock()
	if brIabHasCDP(b.page) {
		if _, err := brIabSend(b.page, "Emulation.clearDeviceMetricsOverride", nil); err != nil {
			return brIabFail(err)
		}
		_, _ = brIabSend(b.page, "Emulation.setTouchEmulationEnabled", map[string]any{"enabled": false})
		return brIabOK(nil)
	}
	// z3_iab_emulate.go
	z3EmuClearViewport(b)
	a.brIabUI(func() { // the render thread owns vp.zoom
		if vp != nil && vp.zoom != 0 && vp.zoom != vp.prev {
			if zp, ok := b.page.(brIabZoomPage); ok {
				zp.SetZoom(vp.prev)
			}
		}
	})
	return brIabOK(nil)
}

// brIabWebView is the tab's web view element: at the panel's size, or at
// the agent's emulated viewport (bp_view.go, and bp_iab.go's parked page).
func (a *App) brIabWebView(c *ui.Context, key string, t *bpTab, parked bool) ui.Element {
	a.k3LiveMounted(t)    // k3_iablive.go
	t.seenAt = time.Now() // bp_sleep.go
	vp := brIabVpOf(t.id)
	if vp == nil || vp.cdp {
		if parked {
			return ui.WebView(c.Key(key), t.view).Fill()
		}
		return ui.WebView(c.Key(key), t.view).Grow(1).FillWidth()
	}
	host := ui.Column(c.Key(key + "-vp")).AlignItems(ui.Center).Clip()
	if parked {
		host.Fill()
	} else {
		host.Grow(1).FillWidth().MinHeight(0)
	}
	var wv ui.Element
	host.Children(func() {
		box := host.LayoutBounds()
		s := 1.0
		if box.W > 0 {
			s = min(s, float64(box.W)/vp.w)
		}
		if box.H > 0 {
			s = min(s, float64(box.H)/vp.h)
		}
		if s <= 0 {
			s = 1
		}
		wv = ui.WebView(c.Key(key), t.view).Size(float32(vp.w*s), float32(vp.h*s)).Shrink(0)
		if box.W > 0 && vp.zoom != s {
			first := vp.zoom == 0
			vp.zoom = s
			if t.view != nil && !t.view.IsDestroyed() {
				t.view.Page().SetZoomFactor(s)
			}
			if first {
				close(vp.applied)
			}
		}
	})
	return wv
}
