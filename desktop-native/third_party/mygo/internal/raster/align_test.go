package raster_test

import (
	"image"
	"math/rand/v2"
	"testing"

	"github.com/egoist/mygo/internal/raster"
	"github.com/egoist/mygo/internal/scene"
)

// alma patch: ops that come and go shift those after them, which are
// paired up again: what is redrawn is what changed, and enough to be the
// frame drawn whole.

type node struct {
	op   scene.Op
	clip bool
	kids []*node
}

func randomNodes(r *rand.Rand, depth int) []*node {
	out := []*node{}
	for range 1 + r.IntN(5) {
		out = append(out, randomNode(r, depth))
	}
	return out
}

func randomNode(r *rand.Rand, depth int) *node {
	rect := scene.Rect{X: float32(r.IntN(90)), Y: float32(r.IntN(90)), W: float32(5 + r.IntN(40)), H: float32(5 + r.IntN(40))}
	if depth > 0 && r.IntN(3) == 0 {
		rect.W, rect.H = rect.W+30, rect.H+30
		return &node{op: scene.Op{Kind: scene.OpPushClip, Rect: rect}, clip: true, kids: randomNodes(r, depth-1)}
	}
	return &node{op: scene.Op{Kind: scene.OpFill, Rect: rect, Color: scene.Color{R: uint8(60 * r.IntN(4)), G: uint8(60 * r.IntN(4)), B: 90, A: uint8(128 + 127*r.IntN(2))}}}
}

func flatten(nodes []*node, ops []scene.Op) []scene.Op {
	for _, n := range nodes {
		ops = append(ops, n.op)
		if n.clip {
			ops = append(flatten(n.kids, ops), scene.Op{Kind: scene.OpPopClip})
		}
	}
	return ops
}

// edit changes a few of the nodes: some go, some come, some are others,
// and some clips go or come around what stays.
func edit(r *rand.Rand, nodes []*node, one int) []*node {
	out := []*node{}
	for _, n := range nodes {
		if n.clip {
			n = &node{op: n.op, clip: true, kids: edit(r, n.kids, one)}
		}
		switch r.IntN(one) {
		case 0:
		case 1:
			out = append(out, randomNode(r, 1), n)
		case 2:
			out = append(out, randomNode(r, 0))
		case 3:
			if n.clip {
				out = append(out, n.kids...)
			} else {
				out = append(out, &node{op: scene.Op{Kind: scene.OpPushClip, Rect: scene.Rect{X: 20, Y: 20, W: 50, H: 50}}, clip: true, kids: []*node{n}})
			}
		default:
			out = append(out, n)
		}
	}
	return out
}

func TestDamageOfShiftedOps(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	of := func(nodes []*node) *scene.Scene {
		return &scene.Scene{Width: 128, Height: 128, Scale: 1, Clear: scene.Color{R: 255, G: 255, B: 255, A: 255}, Ops: flatten(nodes, nil)}
	}
	whole := func(s *scene.Scene) *raster.Image {
		img := raster.NewImage(128, 128)
		raster.Render(img, s)
		return img
	}
	shifted := 0
	for round := range 5000 {
		was := []*node{}
		for range 1 + r.IntN(8) {
			was = append(was, randomNodes(r, 3)...)
		}
		a, b := of(was), of(edit(r, was, 6+r.IntN(40)))
		if len(a.Ops) != len(b.Ops) {
			shifted++
		}
		var d scene.Differ
		d.Diff(a)
		d.Remember(a)
		damage, known := d.Diff(b)
		if !known {
			t.Fatal("the damage is not known")
		}
		for j := range b.Ops {
			if i, ok := d.Match(j); ok && len(a.Ops) != len(b.Ops) && a.Ops[i] != b.Ops[j] {
				t.Fatalf("round %d: op %d stands for %d, which draws something else", round, j, i)
			}
		}
		got, want := whole(a), whole(b)
		for _, c := range damage {
			for y := c.Min.Y; y < c.Max.Y; y++ {
				at := y*want.Stride + 4*c.Min.X
				copy(got.Pix[at:at+4*c.Dx()], want.Pix[at:at+4*c.Dx()])
			}
		}
		for y := range 128 {
			for x := range 128 {
				at := y*want.Stride + 4*x
				if [4]byte(got.Pix[at:at+4]) != [4]byte(want.Pix[at:at+4]) {
					t.Fatalf("round %d: pixel %d,%d is not redrawn; damage %v", round, x, y, damage)
				}
			}
		}
	}
	if shifted < 1000 {
		t.Errorf("only %d of the scenes have ops that came or went", shifted)
	}
}

// One row more in a list, and a label changed far below it, redraw the row
// and the label, not what lies between.
func TestDamageOfOneMoreOp(t *testing.T) {
	rows := func(extra bool, label uint8) *scene.Scene {
		s := &scene.Scene{Width: 2000, Height: 2000, Scale: 1}
		add := func(op scene.Op) { s.Ops = append(s.Ops, op) }
		add(scene.Op{Kind: scene.OpPushClip, Rect: scene.Rect{W: 500, H: 2000}})
		for i := range 40 {
			add(scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 10, Y: float32(40 * i), W: 400, H: 30}, Color: scene.Color{R: uint8(i), A: 255}})
			if extra && i == 7 {
				add(scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 440, Y: float32(40*i + 10), W: 10, H: 10}, Color: scene.Color{G: 200, A: 255}})
			}
		}
		add(scene.Op{Kind: scene.OpPopClip})
		add(scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 500, W: 1500, H: 2000}, Color: scene.Color{B: 40, A: 255}})
		add(scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 600, Y: 1800, W: 100, H: 20}, Color: scene.Color{B: label, A: 255}})
		return s
	}
	var d scene.Differ
	a := rows(false, 100)
	d.Diff(a)
	d.Remember(a)
	damage, known := d.Diff(rows(true, 200))
	if want := []image.Rectangle{image.Rect(440, 290, 450, 300), image.Rect(600, 1800, 700, 1820)}; !known || len(damage) != 2 || damage[0] != want[0] || damage[1] != want[1] {
		t.Errorf("damage %v, want %v", damage, want)
	}
}
