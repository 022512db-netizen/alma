package app

// charts/pie-chart.tsx and charts/bar-chart.tsx: the pieChart and barChart
// generative UI cards, drawn natively.

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// bpgChartColors is CHART_COLORS.
var bpgChartColors = []ui.Color{
	ui.Hex("#3b82f6"), ui.Hex("#8b5cf6"), ui.Hex("#ec4899"), ui.Hex("#f59e0b"),
	ui.Hex("#10b981"), ui.Hex("#06b6d4"), ui.Hex("#f97316"),
}

// bpgPie is a pie's geometry and tooltips, derived once per input.
type bpgPie struct {
	stops []ui.GradientStop
	ends  []float64 // each slice's end, in fractions of the turn
	tips  []string
}

// bpgBar is a bar chart's geometry and labels, derived once per input.
type bpgBar struct {
	ticks          [6]string
	barW           float32
	xs, ys, hs     []float32
	labels, values []string
}

// bpgPieOf derives slices as PieChart does: clockwise from the top.
func bpgPieOf(in *bpgInput) *bpgPie {
	total := 0.0
	for _, d := range in.data {
		total += d.value
	}
	if total == 0 {
		total = 1
	}
	pg := &bpgPie{}
	cum := 0.0
	for i, d := range in.data {
		col := bpgChartColors[i%len(bpgChartColors)]
		start := cum
		cum += d.value / total
		pg.stops = append(pg.stops, ui.GradientStop{Color: col, At: float32(start)}, ui.GradientStop{Color: col, At: float32(cum)})
		pg.ends = append(pg.ends, cum)
		pg.tips = append(pg.tips, fmt.Sprintf("%s: %s (%.1f%%)", d.label, d.text, d.value/total*100))
	}
	return pg
}

// The bar chart's fixed SVG frame: 500×250, padding t20 r20 b50 l60.
const (
	bpgBarW, bpgBarH   = 500, 250
	bpgPadT, bpgPadL   = 20, 60
	bpgPlotW, bpgPlotH = 420, 180
	bpgBarGap          = 8
)

func bpgBarOf(in *bpgInput) *bpgBar {
	n := len(in.data)
	maxV := 0.0
	for _, d := range in.data {
		maxV = math.Max(maxV, d.value)
	}
	niceMax := math.Ceil(maxV/5) * 5
	if niceMax == 0 || math.IsNaN(niceMax) {
		niceMax = 5
	}
	b := &bpgBar{barW: float32(math.Max(10, (bpgPlotW-bpgBarGap*float64(n-1))/float64(n)))}
	for i := range b.ticks {
		b.ticks[i] = bpgNum(math.Round(niceMax / 5 * float64(i)))
	}
	for i, d := range in.data {
		h := float32(d.value / niceMax * bpgPlotH)
		b.xs = append(b.xs, bpgPadL+float32(i)*(b.barW+bpgBarGap))
		b.ys = append(b.ys, bpgPadT+bpgPlotH-h)
		b.hs = append(b.hs, h)
		l := d.label
		if _, more := clipChars(l, 10); more {
			l, _ = clipChars(l, 9)
			l += "…"
		}
		b.labels = append(b.labels, l)
		b.values = append(b.values, d.text)
	}
	return b
}

// bpgGrid is the bar chart's gridlines: currentColor at 0.1, dashed 4 4
// but the baseline.
var bpgGrid = func() *ui.SVG {
	s := `<svg xmlns="http://www.w3.org/2000/svg" width="500" height="250" viewBox="0 0 500 250">`
	for i := 0; i <= 5; i++ {
		y := bpgPadT + bpgPlotH - i*36
		dash := ` stroke-dasharray="4 4"`
		if i == 0 {
			dash = ""
		}
		s += fmt.Sprintf(`<line x1="60" y1="%d" x2="480" y2="%d" stroke="currentColor" stroke-opacity="0.1"%s/>`, y, y, dash)
	}
	svg, _ := ui.ParseSVG([]byte(s + `</svg>`))
	return svg
}()

// bpgCard is the charts' card: my-3 rounded-xl border-border/60
// bg-background p-6 shadow-sm, with the mb-4 title and description.
func bpgCard(c *ui.Context, p *theme.Palette, in *bpgInput, maxW float32, body func()) {
	e := ui.Column(c).Margin(9.75, 0).Padding(19.5).Radius(12.125).Border(1, p.Border.Alpha(0.6)).
		Background(p.Background).Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.1))
	if maxW > 0 {
		e = e.MaxWidth(maxW)
	}
	e.Children(func() {
		ui.Column(c).Margin(0, 0, 13, 0).Children(func() {
			ui.Text(c, in.title).FontSize(14.625).LineHeight(22.75 / 14.625).FontWeight(700).TextColor(p.Foreground)
			ui.Text(c, in.desc).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
		})
		if len(in.data) == 0 {
			ui.Text(c, i18n.T("common.noData", "No data available")).Padding(26, 0).FontSize(13).LineHeight(1.4).
				TextColor(p.MutedForeground).TextAlign(ui.Center)
			return
		}
		body()
	})
}

// bpChartPie is PieChart: a 240 box with the r=100 disc, the slice under
// the pointer as its tooltip, then the two-column legend.
func bpChartPie(c *ui.Context, p *theme.Palette, in *bpgInput) {
	bpgCard(c, p, in, 416, func() {
		if in.pie == nil {
			in.pie = bpgPieOf(in)
		}
		pg := in.pie
		ui.Row(c).Justify(ui.Center).Children(func() {
			ui.Box(c).Size(240, 240).Shrink(0).Padding(20).Children(func() {
				disc := ui.Box(c).Size(200, 200).Radius(100).ConicGradient(ui.ConicGradient{Stops: pg.stops})
				if x, y, ok := disc.PointerPosition(); ok {
					dx, dy := float64(x-100), float64(y-100)
					if dx*dx+dy*dy <= 100*100 {
						turn := math.Atan2(dx, -dy) / (2 * math.Pi)
						if turn < 0 {
							turn++
						}
						for i, end := range pg.ends {
							if turn <= end || i == len(pg.ends)-1 {
								disc.Tooltip(pg.tips[i])
								break
							}
						}
					}
				}
			})
		})
		ui.Column(c).Margin(13, 0, 0, 0).Gap(6.5).Children(func() {
			for r := 0; r < len(in.data); r += 2 {
				ui.Row(c.Key(r)).Gap(6.5).Children(func() {
					for i := r; i < r+2; i++ {
						cell := ui.Row(c.Key(i)).Grow(1).Basis(0).MinWidth(0).Gap(6.5).AlignItems(ui.Center)
						if i >= len(in.data) {
							cell.Children(func() {})
							continue
						}
						cell.Children(func() {
							ui.Box(c).Size(9.75, 9.75).Shrink(0).Radius(4.125).Background(bpgChartColors[i%len(bpgChartColors)])
							ui.Text(c, in.data[i].label).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).
								SingleLine().MinWidth(0).Ellipsis("…")
						})
					}
				})
			}
		})
	})
}

// bpChartBar is BarChart: the fixed 500×250 plot centred in the card, the
// hovered bar at 0.85 opacity with its value in a tooltip above it.
func bpChartBar(c *ui.Context, p *theme.Palette, in *bpgInput) {
	bpgCard(c, p, in, 0, func() {
		if in.bar == nil {
			in.bar = bpgBarOf(in)
		}
		b := in.bar
		ui.Row(c).Justify(ui.Center).Clip().Children(func() {
			plot := ui.Box(c).Size(bpgBarW, bpgBarH).Shrink(0)
			hit := -1
			if x, y, over := plot.PointerPosition(); over {
				for i := range b.xs {
					if x >= b.xs[i] && x <= b.xs[i]+b.barW && y >= min(b.ys[i], bpgPadT+bpgPlotH) && y <= bpgPadT+bpgPlotH+20 {
						hit = i
						break
					}
				}
			}
			if hit >= 0 {
				plot = plot.Cursor(ui.CursorPointer)
			}
			plot.Children(func() {
				ui.Image(c, bpgGrid).Absolute().Left(0).Top(0).Size(bpgBarW, bpgBarH).TextColor(p.Foreground)
				for i, t := range b.ticks {
					y := float32(bpgPadT + bpgPlotH - i*36)
					ui.Text(c.Key(i), t).Absolute().Right(bpgBarW - 52).Top(y - 6.5).FontSize(11).LineHeight(13.0 / 11).
						TextColor(p.MutedForeground).SingleLine()
				}
				for i := range b.xs {
					col := bpgChartColors[i%len(bpgChartColors)]
					if b.hs[i] > 0 {
						op := float32(1)
						if i == hit {
							op = 0.85
						}
						ui.Box(c.Key(100+i)).Absolute().Left(b.xs[i]).Top(b.ys[i]).Size(b.barW, b.hs[i]).
							Radius(min(4, b.hs[i]/2, b.barW/2)).Background(col).Opacity(op)
					}
					cx := b.xs[i] + b.barW/2
					ui.Text(c.Key(200+i), b.labels[i]).Absolute().Left(cx - 60).Width(120).Top(bpgPadT + bpgPlotH + 6).
						FontSize(11).LineHeight(13.0 / 11).TextColor(p.MutedForeground).TextAlign(ui.Center).SingleLine()
				}
				if hit >= 0 {
					// The SVG asks for hsl(var(--popover)) and hsl(var(--border)),
					// which Electron's hex tokens make invalid: it paints a black
					// box with no stroke, and the fill-foreground value on it (in
					// light, dark on black, as Electron shows it).
					cx := b.xs[hit] + b.barW/2
					y := b.ys[hit]
					fg := p.Foreground
					ui.Box(c.Key("tip")).Absolute().Left(cx-30).Top(y-28).Size(60, 22).Radius(4).Background(ui.Hex("#000000"))
					ui.Text(c.Key("tipv"), b.values[hit]).Absolute().Left(cx - 30).Width(60).Top(y - 25).FontSize(11).
						LineHeight(13.0 / 11).FontWeight(500).TextColor(fg).TextAlign(ui.Center).SingleLine()
				}
			})
		})
	})
}
