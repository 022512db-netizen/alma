package app

// The battle board (docs/legion.md, "The board"): the project as pointy-top
// hexes in axial coordinates, a region a directory. Three states read at a
// glance: an outline is untouched, a dashed outline is being changed by
// its owner, a fill is taken (changed and its tests pass). Hatching is a
// region no scout has read yet; a flag is an objective.

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const lgSqrt3 = 1.7320508

// lgHexDirs are the six axial neighbours, in edge order for a pointy-top
// hex whose corner i is at 30°+60°·i (edge i runs corner i → i+1).
var lgHexDirs = [6][2]int{{1, 0}, {0, 1}, {-1, 1}, {-1, 0}, {0, -1}, {1, -1}}

// lgHexCenter is cell (q, r)'s centre for hexes of radius size.
func lgHexCenter(q, r int, size float32) (float32, float32) {
	return size * lgSqrt3 * (float32(q) + float32(r)/2), size * 1.5 * float32(r)
}

// lgHexCorner is corner i of a hex at (x, y).
func lgHexCorner(x, y, size float32, i int) (float32, float32) {
	ang := math.Pi / 180 * float64(60*i-30)
	return x + size*float32(math.Cos(ang)), y + size*float32(math.Sin(ang))
}

// lgBoardFit is the hex size and offset that fit every cell in w×h.
func lgBoardFit(b *api.LegionBoard, w, h float32) (size, ox, oy float32) {
	minX, minY := float32(math.MaxFloat32), float32(math.MaxFloat32)
	maxX, maxY := float32(-math.MaxFloat32), float32(-math.MaxFloat32)
	n := 0
	for _, rg := range b.Regions {
		for _, cl := range rg.Cells {
			x, y := lgHexCenter(cl.Q, cl.R, 1)
			minX, maxX = min(minX, x), max(maxX, x)
			minY, maxY = min(minY, y), max(maxY, y)
			n++
		}
	}
	if n == 0 {
		return 0, 0, 0
	}
	// A unit hex spans √3 wide and 2 tall around its centre.
	bw := maxX - minX + lgSqrt3
	bh := maxY - minY + 2
	size = min(w/bw, h/bh, 22)
	ox = (w-bw*size)/2 - (minX-lgSqrt3/2)*size
	oy = (h-bh*size)/2 - (minY-1)*size
	return size, ox, oy
}

// lgOwnerTone is a member's tone on the board: the palette's foreground
// at a strength by its place in the squad, so the board stays monochrome.
func lgOwnerTone(members []api.LegionMember, owner string) float32 {
	for i, m := range members {
		if m.Callsign == owner {
			return []float32{.62, .44, .52, .36, .58, .40, .48, .32}[i%8]
		}
	}
	return .5
}

// lgBoard draws b h tall, as wide as its parent.
func lgBoard(c *ui.Context, p *theme.Palette, key string, b *api.LegionBoard, members []api.LegionMember, h float32) {
	if b == nil || len(b.Regions) == 0 {
		return
	}
	ui.Box(c.Key(key)).FillWidth().Height(h).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) {
		size, ox, oy := lgBoardFit(b, r.W, r.H)
		if size <= 0 {
			return
		}
		ox += r.X
		oy += r.Y
		owner := map[[2]int]int{}
		for i, rg := range b.Regions {
			for _, cl := range rg.Cells {
				owner[[2]int{cl.Q, cl.R}] = i
			}
		}
		in := size - .9 // a hairline gap between cells
		for i, rg := range b.Regions {
			tone := lgOwnerTone(members, rg.Owner)
			for _, cl := range rg.Cells {
				x, y := lgHexCenter(cl.Q, cl.R, size)
				x, y = x+ox, y+oy
				var hex ui.Path
				for k := 0; k < 6; k++ {
					cx, cy := lgHexCorner(x, y, in, k)
					if k == 0 {
						hex.MoveTo(cx, cy)
					} else {
						hex.LineTo(cx, cy)
					}
				}
				hex.Close()
				switch {
				case rg.State == "taken":
					pt.FillPath(&hex, p.Foreground.Alpha(tone))
				case rg.State == "active":
					pt.FillPath(&hex, p.Foreground.Alpha(.035+tone*.12*float32(rg.Progress)))
				default:
					pt.FillPath(&hex, p.Foreground.Alpha(.025))
				}
				if !rg.Scouted && rg.State != "taken" {
					// Fog: three diagonal strokes inside the inscribed circle.
					rin := in * lgSqrt3 / 2 * .8
					for _, d := range []float32{-.5, 0, .5} {
						off := d * rin
						half := float32(math.Sqrt(float64(rin*rin - off*off)))
						// The chord at 45°, offset along its normal.
						nx, ny := off*0.7071, -off*0.7071
						dx, dy := half*0.7071, half*0.7071
						pt.Line(x+nx-dx, y+ny-dy, x+nx+dx, y+ny+dy, .8, p.Foreground.Alpha(.14))
					}
				}
				// The region's border: the edges with a neighbour outside it.
				for k := 0; k < 6; k++ {
					d := lgHexDirs[k] // edge k (corner k → k+1) faces neighbour k
					if j, ok := owner[[2]int{cl.Q + d[0], cl.R + d[1]}]; ok && j == i {
						continue
					}
					x0, y0 := lgHexCorner(x, y, size, k)
					x1, y1 := lgHexCorner(x, y, size, (k+1)%6)
					var e ui.Path
					e.MoveTo(x0, y0).LineTo(x1, y1)
					switch rg.State {
					case "active":
						e.Dash(0, 3, 2.5)
						pt.StrokePath(&e, 1.4, p.Foreground.Alpha(.75))
					case "taken":
						pt.StrokePath(&e, 1, p.Foreground.Alpha(.5))
					default:
						pt.StrokePath(&e, 1, p.Foreground.Alpha(.2))
					}
				}
			}
			if len(rg.Cells) == 0 {
				continue
			}
			// The label and the flag at the region's middle cell.
			mid := rg.Cells[len(rg.Cells)/2]
			x, y := lgHexCenter(mid.Q, mid.R, size)
			x, y = x+ox, y+oy
			if rg.Objective != "" {
				fx, fy := x+size*.25, y-size*.55
				pt.Line(fx, fy, fx, fy+size*.75, 1, p.Foreground.Alpha(.8))
				var f ui.Path
				f.MoveTo(fx, fy).LineTo(fx+size*.42, fy+size*.16).LineTo(fx, fy+size*.32).Close()
				pt.FillPath(&f, p.Foreground.Alpha(.8))
			}
			if size >= 9 {
				name := lgRegionShort(rg.Dir)
				fs := min(size*.5, 10)
				col := p.Foreground.Alpha(.72)
				if rg.State == "taken" && tone > .4 {
					col = p.Background
				}
				pt.Text(x-float32(utf8.RuneCountInString(name))*fs*.29, y+size*.15, name, fs, col)
			}
		}
	})
}

// lgRegionShort is a region's label on the board: its last path part,
// cut to fit a hex.
func lgRegionShort(dir string) string {
	if dir == "" || dir == "." {
		return "·"
	}
	s := dir
	if i := strings.LastIndex(strings.TrimSuffix(s, "/"), "/"); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 8 {
		s = s[:7] + "…"
	}
	return s
}

// lgBoardLegend is the board's key under it: who has which region, with
// how far each one has got, and the fog and flags.
func lgBoardLegend(c *ui.Context, p *theme.Palette, b *api.LegionBoard) {
	if b == nil {
		return
	}
	fog, flags := 0, 0
	for _, rg := range b.Regions {
		if !rg.Scouted {
			fog++
		}
		if rg.Objective != "" {
			flags++
		}
	}
	ui.Row(c.Key("lg-legend")).FillWidth().Wrap().GapX(12).GapY(4).AlignItems(ui.Center).Children(func() {
		for i, rg := range b.Regions {
			if rg.Owner == "" {
				continue
			}
			line := lgCallsign(rg.Owner) + " · " + rg.Dir
			if rg.State == "taken" {
				line += " ✓"
			} else if rg.State == "active" && rg.Progress > 0 {
				line += " · " + strconv.Itoa(int(rg.Progress*100)) + "%"
			}
			ui.Text(c.Key("lgd-"+strconv.Itoa(i)), line).FontSize(11).LineHeight(1.4).TextColor(p.MutedForeground).NoWrap()
		}
		if fog > 0 {
			ui.Text(c.Key("lgd-fog"), i18n.T("legion.board.fog", "{{n}} not scouted", "n", strconv.Itoa(fog))).FontSize(11).LineHeight(1.4).TextColor(p.MutedForeground.Alpha(.8)).NoWrap()
		}
	})
}
