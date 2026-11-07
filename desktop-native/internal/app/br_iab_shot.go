package app

// IabManager.screenshot details on the native engines:
//   - a capture waits for the page to paint (two animation frames), and a
//     capture of one flat colour from a page that has content is retried,
//     so a screenshot right after navigate is not the blank first frame
//     WebKit hands back while the new page is still compositing;
//   - fullPage: WebView2 takes Electron's own Page.captureScreenshot with
//     captureBeyondViewport; WebKit captures only the viewport, so the page
//     is scrolled a viewport at a time and the captures stitched, with
//     fixed and sticky elements hidden after the first so headers are not
//     repeated, then bounded like a viewport capture.

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"time"

	xdraw "golang.org/x/image/draw"
)

const brIabPaintJS = `new Promise(r => { let done = false; const f = () => { if (!done) { done = true; r(true); } }; requestAnimationFrame(() => requestAnimationFrame(f)); setTimeout(f, 400); })`

// brIabCaptureSettled is Capture once the page has painted.
func brIabCaptureSettled(p brIabPage) ([]byte, error) {
	_, _ = p.Eval(brIabPaintJS)
	checked := false
	for i := 0; ; i++ {
		raw, err := p.Capture()
		if err != nil || i >= 8 || !brIabFlatPNG(raw) {
			return raw, err
		}
		if !checked {
			checked = true
			v, _ := p.Eval(`!!(document.body && ((document.body.innerText || '').trim() || document.querySelector('img,canvas,video,svg,iframe,picture')))`)
			if v != true {
				return raw, nil // a blank page is blank
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// brIabFlatPNG: every sampled pixel is the same colour.
func brIabFlatPNG(raw []byte) bool {
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return false
	}
	b := img.Bounds()
	if b.Dx() == 0 || b.Dy() == 0 {
		return true
	}
	r0, g0, b0, a0 := img.At(b.Min.X, b.Min.Y).RGBA()
	const n = 24
	for yi := 0; yi < n; yi++ {
		for xi := 0; xi < n; xi++ {
			x := b.Min.X + (b.Dx()-1)*xi/(n-1)
			y := b.Min.Y + (b.Dy()-1)*yi/(n-1)
			r, g, bb, a := img.At(x, y).RGBA()
			if r != r0 || g != g0 || bb != b0 || a != a0 {
				return false
			}
		}
	}
	return true
}

// brIabShotScale is boundScreenshotSize's scale for a css-size capture.
func brIabShotScale(cssW, cssH float64) float64 {
	scale := 1.0
	for _, s := range []float64{brIabMaxShotW / cssW, brIabMaxShotH / cssH} {
		if s < scale {
			scale = s
		}
	}
	if px := cssW * cssH; px > brIabMaxShotPx {
		if s := math.Sqrt(brIabMaxShotPx / px); s < scale {
			scale = s
		}
	}
	return scale
}

func brIabNums(v any) []float64 {
	arr, _ := v.([]any)
	out := make([]float64, len(arr))
	for i, x := range arr {
		out[i], _ = x.(float64)
	}
	return out
}

// brIabFullPage answers /api/iab/screenshot with fullPage.
func brIabFullPage(b brIabTarget) (map[string]any, error) {
	p := b.page
	title, _ := brIabEval(p, "document.title")
	ts, _ := title.(string)
	if brIabHasCDP(p) {
		m, err := brIabSend(p, "Page.getLayoutMetrics", nil)
		if err != nil {
			return nil, err
		}
		src, _ := m["cssContentSize"].(map[string]any)
		if src == nil {
			src, _ = m["contentSize"].(map[string]any)
		}
		w, _ := src["width"].(float64)
		h, _ := src["height"].(float64)
		if w <= 0 {
			w = 1280
		}
		if h <= 0 {
			h = 720
		}
		scale := brIabShotScale(w, h)
		shot, err := brIabSend(p, "Page.captureScreenshot", map[string]any{
			"format": "png", "captureBeyondViewport": true,
			"clip": map[string]any{"x": 0, "y": 0, "width": w, "height": h, "scale": scale},
		})
		if err != nil {
			return nil, err
		}
		data, _ := shot["data"].(string)
		return map[string]any{
			"image_base64": data, "width": max(1, int(w*scale)), "height": max(1, int(h*scale)),
			"url": p.URL(), "title": ts, "bounded": scale < 1,
		}, nil
	}
	if r, ok, err := x3FullPageWide(p, ts); ok { // x3_iab_shot.go: a page wider than the view
		return r, err
	}
	v, err := brIabEval(p, `[innerWidth, innerHeight, Math.max(document.documentElement.scrollHeight, document.body ? document.body.scrollHeight : 0), scrollX, scrollY]`)
	if err != nil {
		return nil, err
	}
	n := brIabNums(v)
	if len(n) != 5 || n[0] <= 0 || n[1] <= 0 {
		return nil, errors.New("could not measure the page")
	}
	vw, vh, ch, sx, sy := n[0], n[1], math.Max(n[2], n[1]), n[3], n[4]
	if ch <= vh+1 {
		return brIabScreenshot(b)
	}
	ch = math.Min(ch, brIabMaxShotH*4) // a never-ending page stops somewhere
	scale := brIabShotScale(vw, ch)
	ow, oh := max(1, int(vw*scale)), max(1, int(ch*scale))
	dst := image.NewRGBA(image.Rect(0, 0, ow, oh))
	defer func() {
		_, _ = p.Eval(fmt.Sprintf(`(() => { document.querySelectorAll('[data-alma-iab-hid]').forEach(e => { e.style.visibility = e.getAttribute('data-alma-iab-hid'); e.removeAttribute('data-alma-iab-hid'); }); window.scrollTo(%v, %v); return true; })()`, sx, sy))
	}()
	for y := 0.0; y < ch; y += vh {
		if y > 0 {
			_, _ = p.Eval(`(() => { for (const e of document.querySelectorAll('body *')) { if (e.hasAttribute('data-alma-iab-hid')) continue; const pos = getComputedStyle(e).position; if (pos === 'fixed' || pos === 'sticky') { e.setAttribute('data-alma-iab-hid', e.style.visibility || ''); e.style.visibility = 'hidden'; } } return true; })()`)
		}
		got, err := brIabEval(p, fmt.Sprintf(`(() => { window.scrollTo(0, %v); return scrollY; })()`, y))
		if err != nil {
			return nil, err
		}
		at, _ := got.(float64)
		var raw []byte
		if y == 0 {
			raw, err = brIabCaptureSettled(p)
		} else { // a flat stretch further down is just white space
			_, _ = p.Eval(brIabPaintJS)
			raw, err = p.Capture()
		}
		if err != nil {
			return nil, err
		}
		src, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		// The capture covers [at, at+vh) of the page; draw the part from y on.
		k := float64(src.Bounds().Dx()) / vw
		from := y - at
		if from < 0 {
			from = 0
		}
		segH := math.Min(vh-from, ch-y)
		if segH <= 0 {
			break
		}
		sr := image.Rect(src.Bounds().Min.X, src.Bounds().Min.Y+int(from*k), src.Bounds().Max.X, src.Bounds().Min.Y+int((from+segH)*k))
		dr := image.Rect(0, int(y*scale), ow, min(oh, int((y+segH)*scale)))
		if dr.Empty() || sr.Empty() {
			continue
		}
		if sr.Dx() == dr.Dx() && sr.Dy() == dr.Dy() {
			draw.Draw(dst, dr, src, sr.Min, draw.Src)
		} else {
			xdraw.ApproxBiLinear.Scale(dst, dr, src, sr, xdraw.Src, nil)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return map[string]any{
		"image_base64": base64.StdEncoding.EncodeToString(buf.Bytes()),
		"width":        ow,
		"height":       oh,
		"url":          p.URL(),
		"title":        ts,
		"bounded":      scale < 1,
	}, nil
}
