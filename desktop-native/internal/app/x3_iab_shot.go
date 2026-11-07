package app

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"

	xdraw "golang.org/x/image/draw"
)

// fullPage on WebKit for a page wider than the view: Electron's
// Page.captureScreenshot with captureBeyondViewport covers the whole
// cssContentSize, width included, so the page is captured a view at a time
// in both directions (rows of columns) and stitched, fixed and sticky
// elements hidden after the first capture, then bounded like any capture
// (br_iab_shot.go brIabFullPage keeps the vertical-only path for pages no
// wider than the view).

const x3ShotMeasureJS = `(() => { const d = document.documentElement, b = document.body; return [innerWidth, innerHeight, d.clientWidth || innerWidth, d.clientHeight || innerHeight, Math.max(d.scrollWidth, b ? b.scrollWidth : 0), Math.max(d.scrollHeight, b ? b.scrollHeight : 0), scrollX, scrollY]; })()`

// x3FullPageWide answers fullPage when the page scrolls sideways; ok is
// false for a page no wider than the view.
func x3FullPageWide(p brIabPage, title string) (res map[string]any, ok bool, err error) {
	v, err := brIabEval(p, x3ShotMeasureJS)
	if err != nil {
		return nil, false, nil // the vertical path measures (and reports) again
	}
	n := brIabNums(v)
	if len(n) != 8 || n[0] <= 0 || n[1] <= 0 {
		return nil, false, nil
	}
	iw, cw, chh, sw, sh, sx, sy := n[0], n[2], n[3], n[4], n[5], n[6], n[7]
	if cw <= 0 || cw > iw {
		cw = iw
	}
	if chh <= 0 || chh > n[1] {
		chh = n[1]
	}
	if sw <= cw+1 {
		return nil, false, nil
	}
	W := math.Min(sw, brIabMaxShotW*4)
	H := math.Min(math.Max(sh, chh), brIabMaxShotH*4)
	scale := brIabShotScale(W, H)
	ow, oh := max(1, int(W*scale)), max(1, int(H*scale))
	dst := image.NewRGBA(image.Rect(0, 0, ow, oh))
	defer func() {
		_, _ = p.Eval(fmt.Sprintf(`(() => { document.querySelectorAll('[data-alma-iab-hid]').forEach(e => { e.style.visibility = e.getAttribute('data-alma-iab-hid'); e.removeAttribute('data-alma-iab-hid'); }); window.scrollTo(%v, %v); return true; })()`, sx, sy))
	}()
	first := true
	for y := 0.0; y < H; y += chh {
		for x := 0.0; x < W; x += cw {
			if !first {
				_, _ = p.Eval(`(() => { for (const e of document.querySelectorAll('body *')) { if (e.hasAttribute('data-alma-iab-hid')) continue; const pos = getComputedStyle(e).position; if (pos === 'fixed' || pos === 'sticky') { e.setAttribute('data-alma-iab-hid', e.style.visibility || ''); e.style.visibility = 'hidden'; } } return true; })()`)
			}
			got, err := brIabEval(p, fmt.Sprintf(`(() => { window.scrollTo(%v, %v); return [scrollX, scrollY]; })()`, x, y))
			if err != nil {
				return nil, true, err
			}
			at := brIabNums(got)
			if len(at) != 2 {
				at = []float64{x, y}
			}
			var raw []byte
			if first {
				raw, err = brIabCaptureSettled(p)
			} else {
				_, _ = p.Eval(brIabPaintJS)
				raw, err = p.Capture()
			}
			first = false
			if err != nil {
				return nil, true, err
			}
			src, err := png.Decode(bytes.NewReader(raw))
			if err != nil {
				return nil, true, err
			}
			x3ShotTile(dst, src, iw, scale, x, y, at[0], at[1], cw, chh, W, H)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, true, err
	}
	return map[string]any{
		"image_base64": base64.StdEncoding.EncodeToString(buf.Bytes()),
		"width":        ow,
		"height":       oh,
		"url":          p.URL(),
		"title":        title,
		"bounded":      scale < 1,
	}, true, nil
}

// x3ShotTile draws the part of one view capture (src, iw CSS pixels wide,
// scrolled to atX, atY) from page point (x, y) on, a visible area of cw×ch
// CSS pixels, into dst (the W×H page at scale).
func x3ShotTile(dst *image.RGBA, src image.Image, iw, scale, x, y, atX, atY, cw, ch, W, H float64) {
	k := float64(src.Bounds().Dx()) / iw
	fx, fy := math.Max(0, x-atX), math.Max(0, y-atY)
	segW, segH := math.Min(cw-fx, W-x), math.Min(ch-fy, H-y)
	if segW <= 0 || segH <= 0 {
		return
	}
	m := src.Bounds().Min
	sr := image.Rect(m.X+int(fx*k), m.Y+int(fy*k), m.X+int((fx+segW)*k), m.Y+int((fy+segH)*k)).Intersect(src.Bounds())
	dr := image.Rect(int(x*scale), int(y*scale), int((x+segW)*scale), int((y+segH)*scale)).Intersect(dst.Bounds())
	if dr.Empty() || sr.Empty() {
		return
	}
	if sr.Dx() == dr.Dx() && sr.Dy() == dr.Dy() {
		draw.Draw(dst, dr, src, sr.Min, draw.Src)
	} else {
		xdraw.ApproxBiLinear.Scale(dst, dr, src, sr, xdraw.Src, nil)
	}
}
