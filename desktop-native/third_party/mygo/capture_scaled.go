package mygo

import "github.com/egoist/mygo/internal/platform"

// CapturePageScaled is CapturePage rendered at scale image pixels per CSS
// pixel, where the backend can paint the page afresh at that size (macOS).
// Elsewhere, and for windows showing Content, it is CapturePage.
func (w *Window) CapturePageScaled(scale float64) ([]byte, error) {
	if w.content != nil || scale <= 0 {
		return w.CapturePage()
	}
	type result struct {
		png []byte
		err error
	}
	ch := make(chan result, 1)
	w.do(func(n platform.Window) {
		cb := func(png []byte, err error) { deliver(ch, result{png, err}) }
		if c, ok := n.(platform.ScaledCapturer); ok {
			c.CapturePageScaled(scale, cb)
		} else {
			n.CapturePage(cb)
		}
	})
	if w.IsDestroyed() {
		return nil, errDestroyed
	}
	r := await(ch)
	return r.png, r.err
}

// CapturePageScaled is Window.CapturePageScaled for the web view's page.
func (v *WebView) CapturePageScaled(scale float64) ([]byte, error) {
	return v.w.CapturePageScaled(scale)
}

func (n *webViewNative) CapturePageScaled(scale float64, cb func([]byte, error)) {
	if c, ok := n.web.(platform.ScaledCapturer); ok {
		c.CapturePageScaled(scale, cb)
		return
	}
	n.web.CapturePage(cb)
}
