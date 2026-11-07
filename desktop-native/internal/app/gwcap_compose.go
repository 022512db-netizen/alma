package app

// The compose step of lib/windowCapture.ts (computeComposeLayout,
// computeNativeComposeLayout, composeCapture, bakeRedactions) in
// image/draw: background, padding, rounded corners, drop shadow, and the
// mosaic / blur / solid redactions baked into the raw grab.

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"
	"strings"
	"sync"

	xdraw "golang.org/x/image/draw"
)

// gwcLayout is the canvas and where the window lands in it, in output px.
type gwcLayout struct {
	cw, ch                 int
	winX, winY, winW, winH int // the window body (regions map into it)
	imgX, imgY, imgW, imgH int // native: the whole grab, shadow included
	radius, blur, offY     int
}

func gwcRound(v float64) int { return int(math.Floor(v + 0.5)) }

// gwcLayoutFor is computeComposeLayout (CapturePage grabs) or
// computeNativeComposeLayout (WindowServer grabs) at output scale os.
func gwcLayoutFor(raw *gwcRaw, padding int, os float32) gwcLayout {
	W, H := raw.img.Bounds().Dx(), raw.img.Bounds().Dy()
	o := float64(os)
	sf := float64(raw.scale)
	var l gwcLayout
	if raw.native {
		pad := gwcRound(float64(padding) * sf * o)
		l.winW, l.winH = gwcRound(float64(raw.rect.Dx())*o), gwcRound(float64(raw.rect.Dy())*o)
		l.cw, l.ch = l.winW+2*pad, l.winH+2*pad
		l.winX, l.winY = pad, pad
		l.imgX, l.imgY = gwcRound(float64(pad)-float64(raw.rect.Min.X)*o), gwcRound(float64(pad)-float64(raw.rect.Min.Y)*o)
		l.imgW, l.imgH = gwcRound(float64(W)*o), gwcRound(float64(H)*o)
		return l
	}
	scale := sf * o
	pad := gwcRound(float64(padding) * scale)
	l.winW, l.winH = gwcRound(float64(W)*o), gwcRound(float64(H)*o)
	l.cw, l.ch = l.winW+2*pad, l.winH+2*pad
	l.winX, l.winY = pad, pad
	l.radius = gwcRound(float64(gwcCornerRadius()) * scale)
	l.blur = gwcRound(math.Min(56, float64(padding)*0.7) * scale)
	l.offY = gwcRound(math.Min(20, float64(padding)*0.25) * scale)
	return l
}

// gwcToImage maps a viewport-DIP region into the raw grab's pixels
// (viewportRegionToImage), clipped to the grab.
func gwcToImage(raw *gwcRaw, r gwcRegion) image.Rectangle {
	b := raw.img.Bounds()
	ox, oy := 0.0, 0.0
	sx := float64(b.Dx()) / float64(raw.vw)
	sy := float64(b.Dy()) / float64(raw.vh)
	if raw.native {
		ox, oy = float64(raw.rect.Min.X), float64(raw.rect.Min.Y)
		sx = float64(raw.rect.Dx()) / float64(raw.vw)
		sy = float64(raw.rect.Dy()) / float64(raw.vh)
	}
	x0 := gwcRound(ox + float64(r.X)*sx)
	y0 := gwcRound(oy + float64(r.Y)*sy)
	x1 := gwcRound(ox + float64(r.X+r.W)*sx)
	y1 := gwcRound(oy + float64(r.Y+r.H)*sy)
	return image.Rect(x0, y0, x1, y1).Intersect(b)
}

// gwcParseHex reads #rgb, #rrggbb or #rrggbbaa.
func gwcParseHex(s string, def color.NRGBA) color.NRGBA {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 && len(s) != 8 {
		return def
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return def
	}
	if len(s) == 6 {
		return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
	}
	return color.NRGBA{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}
}

// gwcRoundMask is an anti-aliased rounded-rect coverage mask.
func gwcRoundMask(w, h int, r float64) *image.Alpha {
	m := image.NewAlpha(image.Rect(0, 0, w, h))
	for i := range m.Pix {
		m.Pix[i] = 255
	}
	r = math.Min(r, math.Min(float64(w), float64(h))/2)
	if r <= 0 {
		return m
	}
	ri := int(math.Ceil(r))
	for y := 0; y < ri && y < h; y++ {
		for x := 0; x < ri && x < w; x++ {
			// Distance of the pixel centre from the corner circle's centre.
			dx, dy := r-(float64(x)+0.5), r-(float64(y)+0.5)
			d := math.Hypot(dx, dy) - r
			a := 0.0
			switch {
			case dx <= 0 || dy <= 0:
				a = 1
			case d <= -0.5:
				a = 1
			case d < 0.5:
				a = 0.5 - d
			}
			v := uint8(a*255 + 0.5)
			m.Pix[y*m.Stride+x] = v
			m.Pix[y*m.Stride+(w-1-x)] = v
			m.Pix[(h-1-y)*m.Stride+x] = v
			m.Pix[(h-1-y)*m.Stride+(w-1-x)] = v
		}
	}
	return m
}

// gwcBoxBlur blurs an alpha mask in place with three box passes, which
// approximate a gaussian of the given sigma.
func gwcBoxBlur(m *image.Alpha, sigma float64) {
	rb := int(math.Round((math.Sqrt(4*sigma*sigma+1) - 1) / 2))
	if rb < 1 {
		return
	}
	w, h := m.Rect.Dx(), m.Rect.Dy()
	buf := make([]uint8, max(w, h))
	pass := func(get func(i int) uint8, set func(i int, v uint8), n int) {
		for i := 0; i < n; i++ {
			buf[i] = get(i)
		}
		sum := 0
		win := 2*rb + 1
		at := func(i int) int {
			if i < 0 || i >= n {
				return 0
			}
			return int(buf[i])
		}
		for i := -rb; i <= rb; i++ {
			sum += at(i)
		}
		for i := 0; i < n; i++ {
			set(i, uint8(sum/win))
			sum += at(i+rb+1) - at(i-rb)
		}
	}
	for k := 0; k < 3; k++ {
		for y := 0; y < h; y++ {
			row := m.Pix[y*m.Stride:]
			pass(func(i int) uint8 { return row[i] }, func(i int, v uint8) { row[i] = v }, w)
		}
		for x := 0; x < w; x++ {
			pass(func(i int) uint8 { return m.Pix[i*m.Stride+x] }, func(i int, v uint8) { m.Pix[i*m.Stride+x] = v }, h)
		}
	}
}

// gwcShadowColor is CAPTURE_SHADOW_COLOR, rgba(15,18,26,.38).
var gwcShadowColor = color.NRGBA{15, 18, 26, 97}

// gwcDrawShadow is the canvas shadowBlur / shadowOffsetY of the window
// rect: the rounded rect, blurred at a quarter size, scaled back up.
func gwcDrawShadow(out *image.RGBA, l gwcLayout) {
	if l.blur <= 0 {
		return
	}
	sigma := float64(l.blur) / 2
	m := int(math.Ceil(sigma*3)) + 2
	ds := 4
	if l.blur < 12 {
		ds = 1
	}
	fw, fh := l.winW+2*m, l.winH+2*m
	sw, sh := max(1, fw/ds), max(1, fh/ds)
	small := image.NewAlpha(image.Rect(0, 0, sw, sh))
	body := gwcRoundMask(max(1, l.winW/ds), max(1, l.winH/ds), float64(l.radius)/float64(ds))
	draw.Draw(small, body.Rect.Add(image.Pt(m/ds, m/ds)), body, image.Point{}, draw.Src)
	gwcBoxBlur(small, sigma/float64(ds))
	dst := image.Rect(l.winX-m, l.winY+l.offY-m, l.winX-m+fw, l.winY+l.offY-m+fh)
	full := image.NewAlpha(dst)
	xdraw.ApproxBiLinear.Scale(full, dst, small, small.Rect, draw.Src, nil)
	draw.DrawMask(out, dst, image.NewUniform(gwcShadowColor), image.Point{}, full, dst.Min, draw.Over)
}

// gwcCoverDraw is drawImageCover: src scaled to cover the canvas,
// centred.
func gwcCoverDraw(out *image.RGBA, src image.Image, sc xdraw.Scaler) {
	b := src.Bounds()
	if b.Empty() {
		return
	}
	cw, ch := float64(out.Rect.Dx()), float64(out.Rect.Dy())
	s := math.Max(cw/float64(b.Dx()), ch/float64(b.Dy()))
	sw, sh := cw/s, ch/s
	sx := float64(b.Min.X) + (float64(b.Dx())-sw)/2
	sy := float64(b.Min.Y) + (float64(b.Dy())-sh)/2
	sr := image.Rect(gwcRound(sx), gwcRound(sy), gwcRound(sx+sw), gwcRound(sy+sh)).Intersect(b)
	sc.Scale(out, out.Rect, src, sr, draw.Src, nil)
}

// gwcThumb is a square cover-fit thumbnail.
func gwcThumb(src image.Image, size int) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	gwcCoverDraw(out, src, xdraw.ApproxBiLinear)
	return out
}

// gwcCompose is composeCapture at output scale os over the baked grab.
func gwcCompose(raw *gwcRaw, baked *image.RGBA, opts gwcOptions, bg image.Image, os float32) *image.RGBA {
	if raw == nil || baked == nil {
		return nil
	}
	l := gwcLayoutFor(raw, opts.Padding, os)
	if l.cw <= 0 || l.ch <= 0 {
		return nil
	}
	var sc xdraw.Scaler = xdraw.CatmullRom
	if os < 1 {
		sc = xdraw.ApproxBiLinear
	}
	out := image.NewRGBA(image.Rect(0, 0, l.cw, l.ch))
	switch opts.Background.Kind {
	case "solid":
		c := gwcParseHex(opts.Background.Color, gwcParseHex(gwcDefaultSolid, color.NRGBA{}))
		draw.Draw(out, out.Rect, image.NewUniform(c), image.Point{}, draw.Src)
	case "preset", "wallpaper":
		if bg != nil {
			gwcCoverDraw(out, bg, sc)
		}
	}
	if raw.native {
		if opts.Shadow {
			// The grab carries the system's own shadow and corners.
			dst := image.Rect(l.imgX, l.imgY, l.imgX+l.imgW, l.imgY+l.imgH)
			sc.Scale(out, dst, baked, baked.Rect, draw.Over, nil)
		} else {
			dst := image.Rect(l.winX, l.winY, l.winX+l.winW, l.winY+l.winH)
			sc.Scale(out, dst, baked, raw.rect, draw.Over, nil)
		}
		return out
	}
	if opts.Shadow {
		gwcDrawShadow(out, l)
	}
	win := image.NewRGBA(image.Rect(0, 0, l.winW, l.winH))
	if l.winW == baked.Rect.Dx() && l.winH == baked.Rect.Dy() {
		copy(win.Pix, baked.Pix)
	} else {
		sc.Scale(win, win.Rect, baked, baked.Rect, draw.Src, nil)
	}
	mask := gwcRoundMask(l.winW, l.winH, float64(l.radius))
	dst := image.Rect(l.winX, l.winY, l.winX+l.winW, l.winY+l.winH)
	draw.DrawMask(out, dst, win, image.Point{}, mask, image.Point{}, draw.Over)
	return out
}

// ---- bakeRedactions ----

var (
	gwcBakeMu  sync.Mutex
	gwcBakeKey [2]int
	gwcBakeImg *image.RGBA
)

// gwcBakeCached bakes the regions into a copy of the grab, keeping the
// latest result (one per raw × history entry).
func gwcBakeCached(raw *gwcRaw, regions []gwcRegion, snapID int) *image.RGBA {
	if raw == nil {
		return nil
	}
	if len(regions) == 0 {
		return raw.img
	}
	key := [2]int{raw.seq, snapID}
	gwcBakeMu.Lock()
	if gwcBakeImg != nil && gwcBakeKey == key {
		img := gwcBakeImg
		gwcBakeMu.Unlock()
		return img
	}
	gwcBakeMu.Unlock()
	img := gwcBake(raw, regions)
	gwcBakeMu.Lock()
	gwcBakeKey, gwcBakeImg = key, img
	gwcBakeMu.Unlock()
	return img
}

func gwcBake(raw *gwcRaw, regions []gwcRegion) *image.RGBA {
	out := image.NewRGBA(raw.img.Rect)
	copy(out.Pix, raw.img.Pix)
	sx := float64(raw.img.Rect.Dx()) / float64(raw.vw)
	if raw.native {
		sx = float64(raw.rect.Dx()) / float64(raw.vw)
	}
	block := max(4, gwcRound(9*sx))
	radius := float64(min(block, 6))
	for _, rg := range regions {
		r := gwcToImage(raw, rg)
		if r.Dx() < 1 || r.Dy() < 1 {
			continue
		}
		var fill image.Image
		switch rg.Style {
		case "solid":
			c := rg.Color
			if c == "" {
				c = gwcDefaultRedact
			}
			fill = image.NewUniform(gwcParseHex(c, color.NRGBA{16, 17, 20, 255}))
		default:
			cols := max(1, gwcRound(float64(r.Dx())/float64(block)))
			rows := max(1, gwcRound(float64(r.Dy())/float64(block)))
			small := image.NewRGBA(image.Rect(0, 0, cols, rows))
			gwcAverageDown(small, raw.img, r)
			big := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
			if rg.Style == "blur" {
				xdraw.BiLinear.Scale(big, big.Rect, small, small.Rect, draw.Src, nil)
			} else {
				xdraw.NearestNeighbor.Scale(big, big.Rect, small, small.Rect, draw.Src, nil)
			}
			fill = big
		}
		mask := gwcRoundMask(r.Dx(), r.Dy(), radius)
		draw.DrawMask(out, r, fill, image.Point{}, mask, image.Point{}, draw.Over)
	}
	return out
}

// gwcAverageDown fills each cell of small with the mean of its source
// block (a canvas downscale averages; a bilinear tap would alias).
func gwcAverageDown(small, src *image.RGBA, r image.Rectangle) {
	cols, rows := small.Rect.Dx(), small.Rect.Dy()
	for cy := 0; cy < rows; cy++ {
		y0 := r.Min.Y + cy*r.Dy()/rows
		y1 := max(y0+1, r.Min.Y+(cy+1)*r.Dy()/rows)
		for cx := 0; cx < cols; cx++ {
			x0 := r.Min.X + cx*r.Dx()/cols
			x1 := max(x0+1, r.Min.X+(cx+1)*r.Dx()/cols)
			var sr, sg, sb, sa, n int
			for y := y0; y < y1; y++ {
				i := src.PixOffset(x0, y)
				for x := x0; x < x1; x++ {
					sr += int(src.Pix[i])
					sg += int(src.Pix[i+1])
					sb += int(src.Pix[i+2])
					sa += int(src.Pix[i+3])
					i += 4
					n++
				}
			}
			if n == 0 {
				continue
			}
			j := small.PixOffset(cx, cy)
			small.Pix[j], small.Pix[j+1], small.Pix[j+2], small.Pix[j+3] = uint8(sr/n), uint8(sg/n), uint8(sb/n), uint8(sa/n)
		}
	}
}

// gwcFindOpaque is findOpaqueBounds: the box of the pixels whose alpha
// is at least thr (the window body inside the WindowServer shadow).
func gwcFindOpaque(img *image.RGBA, thr uint8) (image.Rectangle, bool) {
	b := img.Rect
	x0, y0, x1, y1 := b.Max.X, b.Max.Y, b.Min.X-1, b.Min.Y-1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		i := img.PixOffset(b.Min.X, y) + 3
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.Pix[i] >= thr {
				x0, x1 = min(x0, x), max(x1, x)
				y0, y1 = min(y0, y), max(y1, y)
			}
			i += 4
		}
	}
	if x1 < x0 || y1 < y0 {
		return image.Rectangle{}, false
	}
	return image.Rect(x0, y0, x1+1, y1+1), true
}
