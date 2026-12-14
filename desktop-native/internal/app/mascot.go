package app

// Alma herself on the sidebar's Alma card: the line-art character the
// phones show (ios-native/Mascot, a WebGL page there), drawn here from the
// same layers: her portrait without eyes, each eye as white, iris and lid,
// and a mouth stroked live. She breathes, blinks (now and then twice),
// glances about and tilts her head; while her conversation is working she
// looks up in thought, her head rocking, and when a turn ends she smiles for a moment
// (Discord: Alex).
//
// Coordinates are the art's own, 1254 a side (rig.json), whatever size
// the layers are kept at.

import (
	"embed"
	"math"
	"math/rand"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

//go:embed mascot_assets/*.png
var mascotFS embed.FS

const mascotArt = 1254

type mascotEye struct {
	x, y, w, h  float32 // the eye's box in the art
	ix, iy, ry  float32 // the iris's centre and vertical radius
	white, iris *ui.Bitmap
	lid         *ui.Bitmap
	left        bool
}

var (
	mascotOnce sync.Once
	mascotBase *ui.Bitmap
	mascotEyes [2]mascotEye
)

func mascotLoad() bool {
	mascotOnce.Do(func() {
		load := func(n string) *ui.Bitmap {
			b, err := mascotFS.ReadFile("mascot_assets/" + n + ".png")
			if err != nil {
				return nil
			}
			bm, _ := ui.DecodeBitmap(b)
			return bm
		}
		mascotBase = load("base")
		mascotEyes = [2]mascotEye{
			{x: 376, y: 524, w: 186, h: 179, ix: 491, iy: 622, ry: 56, left: true},
			{x: 678, y: 522, w: 171, h: 181, ix: 748, iy: 622, ry: 56},
		}
		for i, k := range []string{"L", "R"} {
			e := &mascotEyes[i]
			e.white, e.iris, e.lid = load("eye-"+k+"-white"), load("eye-"+k+"-iris"), load("eye-"+k+"-lid")
		}
	})
	if mascotBase == nil {
		return false
	}
	for _, e := range mascotEyes {
		if e.white == nil || e.iris == nil || e.lid == nil {
			return false
		}
	}
	return true
}

// mascotSpring eases a value toward its target, critically damped unless
// zeta < 1, as the page's Spring.
type mascotSpring struct{ v, t, vel, k, c float64 }

func newMascotSpring(v, response, zeta float64) mascotSpring {
	s := mascotSpring{v: v, t: v}
	s.set(response, zeta)
	return s
}

func (s *mascotSpring) set(response, zeta float64) {
	s.k = math.Pow(2*math.Pi/response, 2)
	s.c = 4 * math.Pi * zeta / response
}

func (s *mascotSpring) step(dt float64) {
	// small fixed substeps: a stiff blink spring would fly off on one big step
	n := int(math.Ceil(dt * 480))
	if n < 1 {
		return
	}
	h := dt / float64(n)
	for range n {
		a := s.k*(s.t-s.v) - s.c*s.vel
		s.vel += a * h
		s.v += s.vel * h
	}
}

type mascotMood int

const (
	mascotIdle mascotMood = iota
	mascotThink
	mascotHappy
)

// mascotState is one figure's motion between frames.
type mascotState struct {
	last, t0                time.Time
	rng                     *rand.Rand
	yaw, pitch, roll        mascotSpring
	eyeX, eyeY, open, smile mascotSpring
	nextBlink, blinkPhase   float64
	double     bool
	gazeX, gazeY, nextGaze float64
	working    bool
	sway       bool // continuous gentle idle sway only while actively working/hovered
	dormant    bool // true when unfocused or idle past mascotIdleSleep: no new blinks/glances
	wasFocused bool
	wakeAt     time.Time
	happyUntil float64
}

func newMascotState(now time.Time) *mascotState {
	return &mascotState{
		last: now, t0: now, wakeAt: now, rng: rand.New(rand.NewSource(now.UnixNano())),
		yaw: newMascotSpring(0, 0.55, 1), pitch: newMascotSpring(0, 0.55, 1), roll: newMascotSpring(0, 0.7, 1),
		eyeX: newMascotSpring(0, 0.12, 1), eyeY: newMascotSpring(0, 0.12, 1),
		open: newMascotSpring(1, 0.06, 1), smile: newMascotSpring(0, 0.25, 1),
		nextBlink: 1.5, blinkPhase: -1, nextGaze: 2,
	}
}

// setWorking tells her whether her conversation is working; a turn that
// ends leaves her smiling for a moment.
func (m *mascotState) setWorking(on bool, now time.Time) {
	if m.working && !on {
		m.happyUntil = now.Sub(m.t0).Seconds() + 2.4
	}
	m.working = on
}

func (m *mascotState) setSway(on bool) { m.sway = on }

// setDormant pauses spontaneous blinks and glances (Discord: Shovelry) so the
// mascot settles cleanly to neutral and stops scheduling Painter.After wakes.
func (m *mascotState) setDormant(on bool, now time.Time) {
	if m.dormant == on {
		return
	}
	m.dormant = on
	if !on {
		t := now.Sub(m.t0).Seconds()
		m.last = now
		if m.nextBlink <= t {
			m.nextBlink = t + 1.5 + m.rng.Float64()*2.5
		}
		if m.nextGaze <= t {
			m.nextGaze = t + 2.0 + m.rng.Float64()*3.0
		}
	}
}

func (m *mascotState) activeMood(now time.Time) bool {
	return m.working || now.Sub(m.t0).Seconds() < m.happyUntil
}

func (m *mascotState) mood(t float64) mascotMood {
	switch {
	case m.working:
		return mascotThink
	case t < m.happyUntil:
		return mascotHappy
	}
	return mascotIdle
}

// advance moves her to now, as the page's behave and frame do.
func (m *mascotState) advance(now time.Time) {
	dt := min(now.Sub(m.last).Seconds(), 0.1)
	m.last = now
	if dt <= 0 {
		return
	}
	t := now.Sub(m.t0).Seconds()
	mood := m.mood(t)
	if m.dormant && mood == mascotIdle {
		m.gazeX, m.gazeY = 0, 0
	} else if t > m.nextGaze {
		if m.rng.Float64() < 0.45 {
			m.gazeX, m.gazeY = (m.rng.Float64()*2-1)*0.7, (m.rng.Float64()*2-1)*0.35
			m.nextGaze = t + 0.9 + m.rng.Float64()*1.2
		} else {
			m.gazeX, m.gazeY = 0, 0
			m.nextGaze = t + 2 + m.rng.Float64()*3
		}
	}
	gx, gy, roll, smile := m.gazeX, m.gazeY, 0.0, 0.0
	switch mood {
	case mascotThink:
		// up and away in thought, her head rocking gently as she works it
		// out, so the figure itself says she is busy (Discord: WuSix)
		gx, gy, roll = -0.7, -0.9, 0.05+math.Sin(t*3.2)*0.06
	case mascotHappy:
		smile, roll = 1, math.Sin(t*2.2)*0.05
	default:
		if m.sway {
			roll = math.Sin(t*0.21) * 0.02
		}
	}
	m.eyeX.t, m.eyeY.t = gx, gy
	if m.sway || mood != mascotIdle {
		m.yaw.t = gx*0.62 + math.Sin(t*0.37)*0.04
		m.pitch.t = gy*0.45 + math.Sin(t*0.29+1)*0.03
	} else {
		m.yaw.t = gx * 0.62
		m.pitch.t = gy * 0.45
	}
	m.roll.t = roll
	m.smile.t = smile
	// blink: lids snap shut fast and open a bit slower; sometimes twice
	if mood == mascotHappy {
		m.open.t = 0
	} else {
		if !m.dormant && m.blinkPhase < 0 && t > m.nextBlink {
			m.blinkPhase, m.double = 0, m.rng.Float64() < 0.18
		}
		if m.blinkPhase >= 0 {
			m.blinkPhase += dt
			if m.blinkPhase < 0.07 {
				m.open.t = 0
				m.open.set(0.05, 1)
			} else {
				m.open.t = 1
				m.open.set(0.11, 1)
			}
			if m.blinkPhase > 0.22 {
				m.blinkPhase = -1
				if m.double && !m.dormant {
					m.double = false
					m.nextBlink = t + 0.08
				} else {
					m.double = false
					m.nextBlink = t + 2.2 + m.rng.Float64()*3.5
				}
			}
		} else {
			m.open.t = 1
		}
	}
	for _, s := range []*mascotSpring{&m.yaw, &m.pitch, &m.roll, &m.eyeX, &m.eyeY, &m.open, &m.smile} {
		s.step(dt)
	}
}

// settled tells whether nothing of her is still moving toward where it
// is going: no blink under way and every spring at rest.
func (m *mascotState) settled() bool {
	if m.blinkPhase >= 0 {
		return false
	}
	for _, s := range []*mascotSpring{&m.yaw, &m.pitch, &m.roll, &m.eyeX, &m.eyeY, &m.open, &m.smile} {
		if math.Abs(s.t-s.v) > 0.002 || math.Abs(s.vel) > 0.01 {
			return false
		}
	}
	return true
}

// untilNext is how long until she next does something on her own: a
// blink, a glance, or the end of a smile.
func (m *mascotState) untilNext(now time.Time) time.Duration {
	t := now.Sub(m.t0).Seconds()
	next := min(m.nextBlink, m.nextGaze)
	if m.happyUntil > t {
		next = min(next, m.happyUntil)
	}
	return max(time.Duration((next-t)*float64(time.Second)), 16*time.Millisecond)
}

// mascotPose is where the art lands this frame: breath, head tilt and turn,
// then scaled into the disc.
type mascotPose struct {
	breath, roll float64 // roll in radians
	dx, dy       float64 // the head's turn, in the art's units
	fx, fy, s    float64 // the art's top left on screen and DIPs per unit
}

// at maps a point of the art to the screen, with the face's extra parallax
// (features sit in front of the portrait and travel further as she turns).
func (q mascotPose) at(x, y, parallax float64) (float32, float32) {
	y = mascotArt - (mascotArt-y)*(1+0.006*q.breath)
	const nx, ny = 625, 930
	c, s := math.Cos(q.roll), math.Sin(q.roll)
	rx, ry := nx+c*(x-nx)-s*(y-ny), ny+s*(x-nx)+c*(y-ny)
	rx += q.dx * (1 + parallax)
	ry += q.dy * (1 + parallax)
	return float32(q.fx + rx*q.s), float32(q.fy + ry*q.s)
}

func (q mascotPose) transform(parallax float64) ui.Transform {
	return ui.Translation(0, -mascotArt).Then(ui.Scaling(1, float32(1+0.006*q.breath))).Then(ui.Translation(0, mascotArt)).
		Then(ui.Translation(-625, -930)).Then(ui.Rotation(float32(q.roll * 180 / math.Pi))).Then(ui.Translation(625, 930)).
		Then(ui.Translation(float32(q.dx*(1+parallax)), float32(q.dy*(1+parallax)))).
		Then(ui.Scaling(float32(q.s), float32(q.s))).Then(ui.Translation(float32(q.fx), float32(q.fy)))
}

const mascotFaceParallax = 1.2

// paint draws her into the disc r on disc (her backdrop), as MascotBadge
// does: a close crop, a touch smaller than the disc, set a little low.
func (m *mascotState) paint(pt *ui.Painter, r ui.Rect, disc ui.Color) {
	size := float64(min(r.W, r.H))
	cx, cy := float64(r.X+r.W/2), float64(r.Y+r.H/2)
	pt.Fill(ui.Rect{X: float32(cx - size/2), Y: float32(cy - size/2), W: float32(size), H: float32(size)}, disc, float32(size/2))
	fig := size * 0.98
	q := mascotPose{
		breath: (math.Sin(m.last.Sub(m.t0).Seconds()*2*math.Pi/4.2) + 1) / 2,
		roll:   m.roll.v,
		dx:     m.yaw.v * 0.32 * 26,
		dy:     m.pitch.v * 0.22 * 16,
		fx:     cx - fig/2,
		fy:     cy - size/2 + (size-fig)/2 + size*0.042,
		s:      fig / mascotArt,
	}
	disk := ui.Rect{X: float32(cx - size/2), Y: float32(cy - size/2), W: float32(size), H: float32(size)}
	pt.Clip(disk, float32(size/2), func() {
		pt.Transform(q.transform(0), 0, 0, func() {
			pt.ImageRegion(mascotBase, ui.Rect{}, ui.Rect{W: mascotArt, H: mascotArt}, ui.ImageOptions{})
		})
		open := max(0, min(1, m.open.v))
		ex, ey := float32(m.eyeX.v), float32(m.eyeY.v)
		ink := ui.RGB(0, 0, 0)
		for _, e := range mascotEyes {
			pivot := e.iy + e.ry*0.42 // lids meet low, like a real blink
			if open > 0.18 {
				pt.Transform(q.transform(mascotFaceParallax), 0, 0, func() {
					pt.Transform(ui.Scaling(1, float32(open)), 0, pivot, func() {
						box := ui.Rect{X: e.x, Y: e.y, W: e.w, H: e.h}
						pt.ImageRegion(e.white, ui.Rect{}, box, ui.ImageOptions{})
						pt.ImageRegion(e.iris, ui.Rect{}, ui.Rect{X: e.x + ex*9, Y: e.y + ey*6, W: e.w, H: e.h}, ui.ImageOptions{})
						pt.ImageRegion(e.lid, ui.Rect{}, box, ui.ImageOptions{})
					})
				})
			}
			if open < 0.45 {
				// the closed lid: one ink stroke, ∪ when blinking, ∩ when smiling
				k := 1 - max(0, (open-0.18)/0.27)
				const rx = 50 // the iris's radius across
				l, rr, y := float64(e.ix)-rx-26, float64(e.ix)+rx+22, float64(pivot)-4
				bow := 16.0
				if m.smile.v > 0.5 {
					bow = -34
				}
				path := ui.Path{}
				x0, y0 := q.at(l, y-bow*0.2, mascotFaceParallax)
				qx, qy := q.at(float64(e.ix), y+bow, mascotFaceParallax)
				x1, y1 := q.at(rr, y-bow*0.2, mascotFaceParallax)
				path.MoveTo(x0, y0).QuadTo(qx, qy, x1, y1)
				pt.StrokePath(&path, float32(11*q.s), ink.Alpha(float32(min(1, k*1.2))))
			}
		}
		m.paintMouth(pt, q, ink)
	})
}

func (m *mascotState) paintMouth(pt *ui.Painter, q mascotPose, ink ui.Color) {
	const mx, my, w = 624, 778, 30
	smile := m.smile.v
	hw := w/2 + smile*4
	path := ui.Path{}
	for i := 0; i <= 24; i++ {
		u := float64(i)/12 - 1
		y := my - smile*3 + (1-u*u)*(6*smile)
		x, yy := q.at(mx+u*hw, y, mascotFaceParallax)
		if i == 0 {
			path.MoveTo(x, yy)
		} else {
			path.LineTo(x, yy)
		}
	}
	pt.StrokePath(&path, float32(7*q.s), ink)
}
