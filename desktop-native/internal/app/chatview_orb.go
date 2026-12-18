package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// cvLoadingOrb is LoadingOrb kind="thinking" (components/ui/loading-orb.tsx):
// thinking-orbs' "solving" state at its 20px preset — a dotted globe whose
// slices turn like a puzzle cube's — drawn at cssSize CSS px, at 80%.
// Every frame paints from a stack array: no allocations.
func cvLoadingOrb(c *ui.Context, p *theme.Palette, cssSize float32) ui.Element {
	s := cssSize * 0.8125
	b := ui.Box(c).Size(s, s).Shrink(0).Opacity(0.8)
	if !d1Active(c) { // d1_ambient.go: 10 fps behind another app
		b.Draw(d1OrbDrawSlow[int(boolf(p.Dark))])
	} else if p.Dark {
		b.Draw(cvOrbDrawDark)
	} else {
		b.Draw(cvOrbDrawLight)
	}
	return b
}

func cvOrbDrawLight(pt *ui.Painter, r ui.Rect) { cvOrbDraw(pt, r, false, p3ClockTick) }
func cvOrbDrawDark(pt *ui.Painter, r ui.Rect)  { cvOrbDraw(pt, r, true, p3ClockTick) }

// The 20px rubik preset (qt.rubik[20]: speed 1.95, count 0.088, size 1.9)
// resolved over Ct.rubik.
const (
	cvOrbN       = 20.0 // the canvas the preset is designed at
	cvOrbSpeed   = 1.95
	cvOrbRings   = 4
	cvOrbLon     = 12
	cvOrbMoves   = 14
	cvOrbRBase   = 1.14
	cvOrbRDepth  = 3.23
	cvOrbRActive = 0.57
	cvOrbInkFar  = 0.62
	cvOrbInkSpan = 0.54
	cvOrbRMin    = 0.3
	cvOrbDots    = 30 // 1 + 8 + 12 + 8 + 1
	cvOrbStep    = 0.42
	cvOrbPause   = 1.2
)

type cvOrbMove struct {
	axis   int
	lo, hi float64
	ang    float64
}

var (
	cvOrbEpoch   = time.Now()
	cvOrbMoveSet = cvOrbMakeMoves()
	cvOrbRS      = math.Pow(cvOrbN/300, 0.6) // _(n, rsPow)
)

func cvOrbB(o, n float64) float64 {
	s := math.Sin(o*12.9898+n*78.233) * 43758.5453
	return s - math.Floor(s)
}

// cvOrbMakeMoves is mt(moveCount).
func cvOrbMakeMoves() [cvOrbMoves]cvOrbMove {
	var m [cvOrbMoves]cvOrbMove
	for i := range m {
		s := float64(i)
		axis := min(2, int(math.Floor(cvOrbB(s, 2.3)*3)))
		lo := -1 + 0.5*math.Min(3, math.Floor(cvOrbB(s, 5.9)*4))
		sign := -1.0
		if cvOrbB(s, 7.7) < 0.5 {
			sign = 1
		}
		m[i] = cvOrbMove{axis: axis, lo: lo, hi: lo + 0.5, ang: sign * math.Pi / 2}
	}
	return m
}

type cvOrbDot struct {
	x, y, z, r, white float64
}

func cvOrbDraw(pt *ui.Painter, r ui.Rect, dark bool, tick time.Duration) { // tick: d1_ambient.go
	pt.After(d1ClockNextAt(pt.Now(), tick)) // p3: on the shared 40ms clock grid with shimmer/spinner (p3_animclock.go)
	s := pt.Now().Sub(cvOrbEpoch).Seconds() * cvOrbSpeed
	scale := float64(r.W) / cvOrbN

	// $(yaw, pitch, cx, cy, scale)
	const half = cvOrbN / 2
	const rad = half * 0.82
	pitch := 0.35 + 0.1*math.Sin(s*0.9)
	sinN, cosN := math.Sin(pitch), math.Cos(pitch)
	sinO, cosO := math.Sin(s*0.55), math.Cos(s*0.55)

	// ft(s, moveCount, 0.42, 1.2): how far each move has turned.
	var amount [cvOrbMoves]float64
	active := -1
	total := 2*cvOrbMoves*cvOrbStep + cvOrbPause
	e := math.Mod(s, total)
	if e < 2*cvOrbMoves*cvOrbStep {
		l := int(math.Floor(e / cvOrbStep))
		v := (e - float64(l)*cvOrbStep) / cvOrbStep
		x := 1 - math.Pow(1-math.Min(1, v/0.7), 3)
		if l < cvOrbMoves {
			for g := 0; g < l; g++ {
				amount[g] = 1
			}
			amount[l], active = x, l
		} else {
			g := 2*cvOrbMoves - 1 - l
			for u := 0; u < g; u++ {
				amount[u] = 1
			}
			amount[g], active = 1-x, g
		}
	}

	var dots [cvOrbDots]cvOrbDot
	n := 0
	for k := 0; k <= cvOrbRings; k++ {
		D := -math.Pi/2 + float64(k)/cvOrbRings*math.Pi
		ci, di := math.Cos(D), math.Sin(D)
		cnt := max(1, int(math.Round(math.Abs(ci)*cvOrbLon)))
		for q := 0; q < cnt && n < cvOrbDots; q++ {
			f := float64(q) / float64(cnt) * 2 * math.Pi
			a, t, z := ci*math.Cos(f), di, ci*math.Sin(f)
			hot := false
			// gt: apply the turned moves to the point.
			for m := range cvOrbMoveSet {
				if amount[m] <= 0 {
					continue
				}
				mv := &cvOrbMoveSet[m]
				v := z
				switch mv.axis {
				case 0:
					v = a
				case 1:
					v = t
				}
				if v < mv.lo || v >= mv.hi {
					continue
				}
				if m == active {
					hot = true
				}
				ang := mv.ang * amount[m]
				cs, sn := math.Cos(ang), math.Sin(ang)
				switch mv.axis {
				case 0:
					t, z = t*cs-z*sn, t*sn+z*cs
				case 1:
					a, z = a*cs+z*sn, -a*sn+z*cs
				default:
					a, t = a*cs-t*sn, a*sn+t*cs
				}
			}
			g := a*cosO + z*sinO
			u := -a*sinO + z*cosO
			h := t*cosN - u*sinN
			R := t*sinN + u*cosN
			I := (R + 1) / 2
			rr := cvOrbRBase + cvOrbRDepth*I
			w := cvOrbInkFar - cvOrbInkSpan*I
			if hot {
				rr += cvOrbRActive
				w -= 0.14
			}
			dots[n] = cvOrbDot{x: half + g*rad, y: half - h*rad, z: R, r: rr * cvOrbRS, white: w}
			n++
		}
	}
	// q(): far to near.
	for i := 1; i < n; i++ {
		for j := i; j > 0 && dots[j].z < dots[j-1].z; j-- {
			dots[j], dots[j-1] = dots[j-1], dots[j]
		}
	}
	for i := 0; i < n; i++ {
		d := &dots[i]
		w := math.Min(1, math.Max(0, d.white))
		if dark {
			w = 1 - w
		}
		g := uint8(math.Round(w * 255))
		rad := math.Max(cvOrbRMin, d.r) * scale
		cx, cy := float64(r.X)+d.x*scale, float64(r.Y)+d.y*scale
		// Where it is, not snapped: a dot a pixel or two across (X: @enocxzlw).
		pt.FillCircle(float32(cx), float32(cy), float32(rad), ui.RGB(g, g, g))
	}
}
