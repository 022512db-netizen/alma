package app

// LoadingOrb's other kinds (components/ui/loading-orb.tsx ORB_BY_KIND):
// searchingMemory → "searching" (globe), choosingSkills → "shaping"
// (morph), choosingTools → "connecting" (web), compacting → "weaving"
// (braid); thinking stays chatview_orb.go's "solving" (rubik). Each is
// thinking-orbs 0.2.0's painter at its 20px preset (resolvePreset(state,
// 20)), drawn on the shared animation clock like cvOrbDraw. Every frame
// paints from stack arrays: no allocations.

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// y2OrbKind is LoadingKind (followingThread has no caller here).
type y2OrbKind int

const (
	y2OrbThinking y2OrbKind = iota
	y2OrbSearchingMemory
	y2OrbChoosingSkills
	y2OrbChoosingTools
	y2OrbCompacting
	y2OrbKinds
)

type y2OrbPaint func(pt *ui.Painter, r ui.Rect, dark bool, tick time.Duration)

var y2OrbPainters = [y2OrbKinds]y2OrbPaint{
	y2OrbThinking:        cvOrbDraw,
	y2OrbSearchingMemory: y2OrbGlobe,
	y2OrbChoosingSkills:  y2OrbMorph,
	y2OrbChoosingTools:   y2OrbWeb,
	y2OrbCompacting:      y2OrbBraid,
}

// y2OrbDraws[kind][slow][dark]: funcs, not closures, so a frame allocates
// nothing; slow is d1_ambient.go's 10 fps clock behind another app.
var y2OrbDraws = func() (d [y2OrbKinds][2][2]func(pt *ui.Painter, r ui.Rect)) {
	for k := range d {
		paint := y2OrbPainters[k]
		for slow := range 2 {
			tick := p3ClockTick
			if slow == 1 {
				tick = time.Second / d1ClockInactiveFPS
			}
			for dark := range 2 {
				d[k][slow][dark] = func(pt *ui.Painter, r ui.Rect) { paint(pt, r, dark == 1, tick) }
			}
		}
	}
	return
}()

// y2LoadingOrb is <LoadingOrb kind cssSize> (cvLoadingOrb for any kind).
// cssSize is a px literal, not rem-scaled: cvLoadingOrb's 0.8125 is undone.
func y2LoadingOrb(c *ui.Context, p *theme.Palette, kind y2OrbKind, cssSize float32) ui.Element {
	if kind == y2OrbThinking {
		return cvLoadingOrb(c, p, cssSize/0.8125)
	}
	s := cssSize
	b := ui.Box(c).Size(s, s).Shrink(0).Opacity(0.8)
	b.Draw(y2OrbDraws[kind][int(boolf(!d1Active(c)))][int(boolf(p.Dark))])
	return b
}

// ---- shared pieces (thinking-orbs' B, V, tt, Mt, $, q, _) ----

const y2OrbN = 20.0 // the preset's canvas size

var y2OrbRS = math.Pow(y2OrbN/300, 0.6) // _(n, rsPow)

func y2OrbTime(pt *ui.Painter, tick time.Duration, speed float64) float64 {
	pt.After(d1ClockNextAt(pt.Now(), tick))
	return pt.Now().Sub(cvOrbEpoch).Seconds() * speed
}

// y2OrbNoise is V: smooth value noise.
func y2OrbNoise(o, n float64) float64 {
	s, a := math.Floor(o), math.Floor(n)
	t, e := o-s, n-a
	t, e = t*t*(3-2*t), e*e*(3-2*e)
	c, r, l, v := cvOrbB(s, a), cvOrbB(s+1, a), cvOrbB(s, a+1), cvOrbB(s+1, a+1)
	return c + (r-c)*t + (l-c)*e + (c-r-l+v)*t*e
}

// y2OrbFib is tt: point i of n on a Fibonacci sphere.
func y2OrbFib(i, n int) (x, y, z float64) {
	g := math.Pi * (3 - math.Sqrt(5))
	y = 1 - 2*(float64(i)+0.5)/float64(n)
	r := math.Sqrt(1 - y*y)
	e := float64(i) * g
	return r * math.Cos(e), y, r * math.Sin(e)
}

func y2OrbAngDiff(o, n float64) float64 { return math.Atan2(math.Sin(o-n), math.Cos(o-n)) }

// y2OrbProj is $(yaw, pitch, cx, cy, scale).
type y2OrbProj struct{ sy, cy, sp, cp, ox, oy, k float64 }

func y2OrbMakeProj(yaw, pitch, ox, oy, k float64) y2OrbProj {
	return y2OrbProj{math.Sin(yaw), math.Cos(yaw), math.Sin(pitch), math.Cos(pitch), ox, oy, k}
}

func (q *y2OrbProj) at(v, b, x float64) (px, py, pz float64) {
	g := v*q.cy + x*q.sy
	u := -v*q.sy + x*q.cy
	h := b*q.cp - u*q.sp
	return q.ox + g*q.k, q.oy - h*q.k, b*q.sp + u*q.cp
}

type y2OrbDot struct{ x, y, z, r, white, a float64 }

// y2OrbFill is q(): far to near, ink by depth, alpha a.
func y2OrbFill(pt *ui.Painter, box ui.Rect, dots []y2OrbDot, dark bool, rMin float64) {
	for i := 1; i < len(dots); i++ {
		for j := i; j > 0 && dots[j].z < dots[j-1].z; j-- {
			dots[j], dots[j-1] = dots[j-1], dots[j]
		}
	}
	scale := float64(box.W) / y2OrbN
	for i := range dots {
		d := &dots[i]
		if d.a < 0.02 {
			continue
		}
		w := math.Min(1, math.Max(0, d.white))
		if dark {
			w = 1 - w
		}
		g := uint8(math.Round(w * 255))
		rad := math.Max(rMin, d.r) * scale
		cx, cy := float64(box.X)+d.x*scale, float64(box.Y)+d.y*scale
		pt.Fill(ui.Rect{X: float32(cx - rad), Y: float32(cy - rad), W: float32(2 * rad), H: float32(2 * rad)},
			ui.RGBA(g, g, g, float32(math.Min(1, d.a))), float32(rad))
	}
}

// ---- searching: globe (scan meridian) ----

const (
	y2GlobeSpeed   = 2.665
	y2GlobeRings   = 6
	y2GlobeLon     = 14
	y2GlobeRBase   = 1.05
	y2GlobeRDepth  = 2.975
	y2GlobeRBoost  = 1.0
	y2GlobeInkFar  = 0.62
	y2GlobeInkSpan = 0.54
	y2GlobeScanMul = 4.335
	y2GlobeDim     = 0.45
	y2GlobeRMin    = 0.3
	y2GlobeDots    = 54 // 1 + 7 + 12 + 14 + 12 + 7 + 1
)

func y2OrbGlobe(pt *ui.Painter, box ui.Rect, dark bool, tick time.Duration) {
	s := y2OrbTime(pt, tick, y2GlobeSpeed)
	const half = y2OrbN / 2
	proj := y2OrbMakeProj(s*0.5, 0.4+0.06*math.Sin(s*0.35), half, half, half*0.82)
	scan := s * (0.5 + (1.7-0.5)*y2GlobeScanMul)
	var dots [y2GlobeDots]y2OrbDot
	n := 0
	for k := 0; k <= y2GlobeRings; k++ {
		ang := -math.Pi/2 + float64(k)/y2GlobeRings*math.Pi
		d, y := math.Cos(ang), math.Sin(ang)
		cnt := max(1, int(math.Round(math.Abs(d)*y2GlobeLon)))
		for f := 0; f < cnt && n < y2GlobeDots; f++ {
			P := float64(f) / float64(cnt) * 2 * math.Pi
			m, w, M := proj.at(d*math.Cos(P), y, d*math.Sin(P))
			S := (M + 1) / 2
			N := y2OrbAngDiff(P+s*0.5, scan)
			E := math.Exp(-(N*N)/0.18) * math.Max(0, M)
			dots[n] = y2OrbDot{x: m, y: w, z: M,
				r:     (y2GlobeRBase + y2GlobeRDepth*S + y2GlobeRBoost*E) * y2OrbRS,
				white: y2GlobeInkFar - y2GlobeInkSpan*S,
				a:     y2GlobeDim + (1-y2GlobeDim)*math.Min(1, E)}
			n++
		}
	}
	y2OrbFill(pt, box, dots[:n], dark, y2GlobeRMin)
}

// ---- shaping: morph (circle → triangle → square outline) ----

const (
	y2MorphSpeed  = 2.08
	y2MorphRDot   = 0.021231
	y2MorphDots   = 18 // Dt(iconD 0.53)
	y2MorphSpread = 1.45
	y2MorphRMin   = 0.25
	y2MorphSamp   = 160
	y2MorphHold   = 1.4
	y2MorphMove   = 0.9
)

var (
	y2MorphTri = [...][2]float64{{0, -0.26}, {0.24, 0.16}, {-0.24, 0.16}}
	y2MorphSq  = [...][2]float64{{0, -0.2}, {0.2, -0.2}, {0.2, 0.2}, {-0.2, 0.2}, {-0.2, -0.2}}
)

// y2MorphPoly is at(): a closed polyline walked by arc length t ∈ [0,1).
func y2MorphPoly(o [][2]float64, t float64) (float64, float64) {
	n := len(o)
	var seg [5]float64
	total := 0.0
	for i := 0; i < n; i++ {
		e, c := o[i], o[(i+1)%n]
		seg[i] = math.Hypot(c[0]-e[0], c[1]-e[1])
		total += seg[i]
	}
	e, c := t*total, 0
	for e > seg[c] && c < n-1 {
		e -= seg[c]
		c++
	}
	r, l := o[c], o[(c+1)%n]
	v := 0.0
	if seg[c] != 0 {
		v = math.Min(1, e/seg[c])
	}
	return r[0] + (l[0]-r[0])*v, r[1] + (l[1]-r[1])*v
}

func y2MorphShape(i int, t float64) (float64, float64) {
	switch i {
	case 0:
		a := -math.Pi/2 + t*2*math.Pi
		return math.Cos(a) * 0.24, math.Sin(a) * 0.24
	case 1:
		return y2MorphPoly(y2MorphTri[:], t)
	}
	return y2MorphPoly(y2MorphSq[:], t)
}

func y2OrbMorph(pt *ui.Painter, box ui.Rect, dark bool, tick time.Duration) {
	s := y2OrbTime(pt, tick, y2MorphSpeed)
	const span = y2MorphHold + y2MorphMove
	c := math.Mod(s, span*3)
	r := int(math.Floor(c / span))
	l := c - float64(r)*span
	v := 0.0
	if l > y2MorphHold {
		x := (l - y2MorphHold) / y2MorphMove
		v = x * x * (3 - 2*x)
	}
	var h [y2MorphSamp][2]float64
	for m := range h {
		w := float64(m) / y2MorphSamp
		ax, ay := y2MorphShape(r, w)
		bx, by := y2MorphShape((r+1)%3, w)
		h[m] = [2]float64{(ax + (bx-ax)*v) * y2MorphSpread, (ay + (by-ay)*v) * y2MorphSpread}
	}
	var R [y2MorphSamp]float64
	k := 0.0
	for m := range h {
		w, M := h[m], h[(m+1)%y2MorphSamp]
		R[m] = math.Hypot(M[0]-w[0], M[1]-w[1])
		k += R[m]
	}
	rad := math.Max(0.35, y2MorphRDot*1.35*y2MorphSpread*y2OrbN)
	d := 1 + 0.02*math.Sin(l*3.1)
	const p = y2OrbN / 2
	var dots [y2MorphDots]y2OrbDot
	f, P := 0, 0.0
	for m := range dots {
		w := float64(m) / y2MorphDots * k
		for P+R[f] < w && f < y2MorphSamp-1 {
			P += R[f]
			f++
		}
		M, S := h[f], h[(f+1)%y2MorphSamp]
		N := 0.0
		if R[f] != 0 {
			N = math.Min(1, (w-P)/R[f])
		}
		E, I := (M[0]+(S[0]-M[0])*N)*d, (M[1]+(S[1]-M[1])*N)*d
		dots[m] = y2OrbDot{x: p + E*y2OrbN, y: p + I*y2OrbN, r: rad, white: 0.1, a: 1}
	}
	y2OrbFill(pt, box, dots[:], dark, y2MorphRMin)
}

// ---- connecting: web (constellation, a packet on the edges) ----

const (
	y2WebSpeed   = 6.63
	y2WebNodes   = 8
	y2WebThr     = 0.72
	y2WebSignals = 1
	y2WebNodeR   = 2.128
	y2WebNodeRD  = 2.736
	y2WebLineW   = 0.8
	y2WebRMin    = 0.3
)

func y2OrbWeb(pt *ui.Painter, box ui.Rect, dark bool, tick time.Duration) {
	s := y2OrbTime(pt, tick, y2WebSpeed)
	const half = y2OrbN / 2
	proj := y2OrbMakeProj(s*0.12, 0.32, half, half, half*0.8)
	var h [y2WebNodes][3]float64
	for i := range h {
		fi := float64(i)
		x, y, z := y2OrbFib(i, y2WebNodes)
		x += 0.3 * (y2OrbNoise(fi*0.31+9, s*0.24) - 0.5) * 2
		y += 0.3 * (y2OrbNoise(fi*0.53+27, s*0.21) - 0.5) * 2
		z += 0.3 * (y2OrbNoise(fi*0.77+55, s*0.27) - 0.5) * 2
		l := math.Sqrt(x*x + y*y + z*z)
		h[i] = [3]float64{x / l, y / l, z / l}
	}
	scale := float64(box.W) / y2OrbN
	lw := float32(math.Max(0.6, y2WebLineW*y2OrbRS) * scale)
	var seg [2][2]float32
	for i := 0; i < y2WebNodes; i++ {
		for j := i + 1; j < y2WebNodes; j++ {
			dx, dy, dz := h[i][0]-h[j][0], h[i][1]-h[j][1], h[i][2]-h[j][2]
			P := math.Sqrt(dx*dx + dy*dy + dz*dz)
			if P >= y2WebThr {
				continue
			}
			m, w, M := proj.at(h[i][0], h[i][1], h[i][2])
			S, N, E := proj.at(h[j][0], h[j][1], h[j][2])
			I := ((M+E)/2 + 1) / 2
			a := (1 - P/y2WebThr) * (0.3 + 0.55*I)
			if a < 0.02 {
				continue
			}
			g := uint8(math.Round(0.42 * 255))
			if dark {
				g = uint8(math.Round(0.58 * 255))
			}
			seg[0] = [2]float32{box.X + float32(m*scale), box.Y + float32(w*scale)}
			seg[1] = [2]float32{box.X + float32(S*scale), box.Y + float32(N*scale)}
			pt.StrokePolyline(seg[:], lw, ui.RGBA(g, g, g, float32(a)))
		}
	}
	var dots [y2WebNodes + y2WebSignals]y2OrbDot
	n := 0
	for i := range h {
		d, y, p := proj.at(h[i][0], h[i][1], h[i][2])
		f := (p + 1) / 2
		P := 1 + 0.25*math.Sin(s*1.4+float64(i)*2.7)
		dots[n] = y2OrbDot{x: d, y: y, z: p, r: (y2WebNodeR + y2WebNodeRD*f) * P * y2OrbRS, white: 0.55 - 0.45*f, a: 1}
		n++
	}
	for i := 0; i < y2WebSignals; i++ {
		fi := float64(i)
		d := math.Floor(s*0.55 + fi*7.31)
		y := int(math.Floor(cvOrbB(d, fi*3.1+1.7) * y2WebNodes))
		p := int(math.Floor(cvOrbB(d, fi*5.7+4.2) * y2WebNodes))
		if y == p {
			continue
		}
		f := s*0.55 + fi*7.31
		f -= math.Floor(f)
		X := h[y][0] + (h[p][0]-h[y][0])*f
		Y := h[y][1] + (h[p][1]-h[y][1])*f
		Z := h[y][2] + (h[p][2]-h[y][2])*f
		M := math.Max(1e-6, math.Sqrt(X*X+Y*Y+Z*Z))
		S, N, E := proj.at(X/M, Y/M, Z/M)
		I := (E + 1) / 2
		dots[n] = y2OrbDot{x: S, y: N, z: E, r: (y2WebNodeR*1.5 + y2WebNodeRD*I) * y2OrbRS, white: 0.05, a: 0.5 + 0.5*I}
		n++
	}
	y2OrbFill(pt, box, dots[:n], dark, y2WebRMin)
}

// ---- weaving: braid (three strands plait around a ghost sphere) ----

const (
	y2BraidSpeed  = 2.75
	y2BraidStrand = 6
	y2BraidTurns  = 3
	y2BraidGhosts = 17
	y2BraidRBase  = 1.632
	y2BraidRDepth = 2.448
	y2BraidRMin   = 0.3
)

func y2OrbBraid(pt *ui.Painter, box ui.Rect, dark bool, tick time.Duration) {
	s := y2OrbTime(pt, tick, y2BraidSpeed)
	const half = y2OrbN / 2
	const r = half * 0.76
	proj := y2OrbMakeProj(s*0.4, 0.3, half, half, 1)
	var dots [y2BraidGhosts + 3*y2BraidStrand]y2OrbDot
	n := 0
	for i := 0; i < y2BraidGhosts; i++ {
		x, y, z := y2OrbFib(i, y2BraidGhosts)
		k, D, Z := proj.at(x*r, y*r, z*r)
		d := (Z/r + 1) / 2
		dots[n] = y2OrbDot{x: k, y: D, z: Z, r: 0.8 * y2OrbRS, white: 0.78, a: 0.1 + 0.22*d}
		n++
	}
	for h := 0; h < 3; h++ {
		R := float64(h) / 3 * 2 * math.Pi
		for k := 0; k < y2BraidStrand; k++ {
			fr := float64(k)/y2BraidStrand + s*0.045
			D := ((fr-math.Floor(fr))*2 - 1) * 0.96
			i := math.Sqrt(math.Max(0, 1-D*D))
			d := math.Min(1, (1-math.Abs(D))/0.1)
			y := D*math.Pi*y2BraidTurns + R
			p := 1 + 0.075*math.Sin(D*math.Pi*y2BraidTurns*2+R*2+s*0.8)
			f := i * r * p
			P, m, w := proj.at(math.Cos(y)*f, D*r*p, math.Sin(y)*f)
			M := (w/r + 1) / 2
			dots[n] = y2OrbDot{x: P, y: m, z: w, r: (y2BraidRBase + y2BraidRDepth*M) * y2OrbRS,
				white: 0.55 - 0.45*M, a: d * (0.45 + 0.55*M)}
			n++
		}
	}
	y2OrbFill(pt, box, dots[:n], dark, y2BraidRMin)
}
