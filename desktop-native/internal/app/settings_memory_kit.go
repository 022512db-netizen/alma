package app

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The pieces MemorySettings.tsx / MemorySleepCard.tsx draw with that no
// shared kit has: the Radix Slider, Buttons whose icon carries its own
// mr-N, Progress, the tinted notice boxes and their Tailwind colors.

type memThumbRingKey struct{}

// memSlider is the shadcn Slider (h-1.5 track, size-4 → 13 thumb): it
// reports the new value, rounded to the step's precision as Radix does.
func memSlider(c *ui.Context, p *theme.Palette, value, lo, hi, step float64) (float64, bool) {
	if w3On() {
		return z6rSlider(c, value, lo, hi, step, "") // z6: the retro slider (z6r_slider.go)
	}
	v := value
	out, changed := value, false
	ui.Box(c).Height(4.875).FillWidth().Children(func() {
		s := ui.SliderBase(c, &v, lo, hi).Step(step).Absolute().Left(0).Right(0).Top(-4.0625).Height(13)
		w := s.Bounds().W
		pct := float32(0)
		if hi > lo {
			pct = float32((min(hi, max(lo, v)) - lo) / (hi - lo))
		}
		cx := pct*w + 6.5*(1-2*pct)
		px, py, over := s.PointerPosition()
		hov := over && px >= cx-6.5 && px <= cx+6.5 && py >= 0 && py <= 13
		ring := float32(0)
		if hov || s.FocusVisible() || s.Dragging() {
			ring = 1
		}
		ring = fadeValue(s, memThumbRingKey{}, ring, hoverDuration)
		s.Children(func() {
			ui.Box(c).Absolute().Left(0).Right(0).Top(4.0625).Height(4.875).Radius(2.4375).Clip().Background(p.Muted).Children(func() {
				ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Width(pct * w).Background(p.Primary)
			})
			th := ui.Box(c).Absolute().Left(cx-6.5).Top(0).Size(13, 13).Radius(6.5).Border(1, p.Primary).Background(p.Background).
				Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 1, 2, -1, ui.RGBA(0, 0, 0, 0.1))
			if ring > 0 {
				th.Shadow(0, 0, 0, 4, p.Ring.Alpha(0.5*ring))
			}
		})
		if s.Changed() {
			if step > 0 {
				d := 0
				ss := strconv.FormatFloat(step, 'f', -1, 64)
				if i := strings.IndexByte(ss, '.'); i >= 0 {
					d = len(ss) - i - 1
				}
				m := math.Pow(10, float64(d))
				v = math.Round(lo*m+math.Round((v-lo)/step)*step*m) / m
			}
			if v != value {
				out, changed = v, true
			}
		}
	})
	return out, changed
}

type memBtnVariant int

const (
	memBtnPrimary memBtnVariant = iota
	memBtnOutline
	memBtnGhost
	memBtnDestructive
)

// memBtnSm / memBtnDefault are Button size="sm" (h-8, gap-1.5) and the
// default size (h-9, gap-2); either shrinks its sides to px-2.5 with an
// icon (has-[>svg]).
type memBtnSize struct{ h, gap float32 }

var (
	memBtnSm      = memBtnSize{26, 4.875}
	memBtnDefault = memBtnSize{swControlH, 6.5}
)

// memButton is Button: v at size sz, holding icon (iconMr is its mr-N
// class, spin animates it) then label. Either may be empty.
func memButton(c *ui.Context, p *theme.Palette, v memBtnVariant, sz memBtnSize, icon *ui.SVG, iconMr float32, spin bool, label string, disabled bool) ui.Element {
	px := float32(11.7)
	if sz.h == 26 {
		px = 9.75
	}
	if icon != nil {
		px = 8.45
	}
	b := ui.ButtonBase(c).Height(sz.h).Padding(0, px).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).
		Label(label).Disabled(disabled).Shrink(0)
	hovered := b.Hovered() && !disabled
	fg := p.Foreground
	switch v {
	case memBtnPrimary:
		bg := p.Primary
		if hovered {
			bg = p.Primary.Alpha(0.9)
		}
		b.Background(bg).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
		fg = p.PrimaryForeground
	case memBtnDestructive:
		bg := p.Destructive
		if hovered {
			bg = p.Destructive.Alpha(0.9)
		}
		b.Background(bg).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
		fg = ui.Hex("#ffffff")
	case memBtnOutline:
		if p.Dark {
			bg := p.Input.Alpha(0.3)
			if hovered {
				bg = p.Input.Alpha(0.5)
			}
			b.Background(bg).Border(1, p.Input)
		} else {
			b.Border(1, p.Border)
			if hovered {
				b.Background(hoverFill(p))
			}
		}
		b.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
	case memBtnGhost:
		if hovered {
			b.Background(p.Muted.Alpha(0.5))
		}
	}
	b.Transition(colorFade(hoverDuration))
	return b.Children(func() {
		if icon != nil {
			ic := ui.Icon(c, icon).Size(13, 13).TextColor(fg).Shrink(0)
			if spin {
				ic.Rotate(spinDeg(b, "spin", time.Second))
			}
			if label != "" {
				ic.Margin(0, sz.gap+iconMr, 0, 0)
			}
		}
		if label != "" {
			ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(fg).MaxLines(1)
		}
	})
}

// memSpinner is a spinning Loader2 of size s.
func memSpinner(c *ui.Context, s float32, col ui.Color) {
	box := ui.Box(c).Size(s, s).Shrink(0)
	box.Children(func() {
		ui.Icon(c, siMemLoader2).Size(s, s).TextColor(col).Rotate(spinDeg(box, "spin", time.Second))
	})
}

// memProgress is Progress className="h-2": a bg-primary/20 rounded-full
// track holding the bg-primary indicator.
func memProgress(c *ui.Context, p *theme.Palette, pct float64) {
	pct = math.Max(0, math.Min(100, pct))
	track := ui.Box(c).Height(6.5).FillWidth().Radius(3.25).Clip().Background(p.Primary.Alpha(0.2))
	w := track.Bounds().W
	track.Children(func() {
		ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Width(w * float32(pct) / 100).Background(p.Primary)
	})
}

// Tailwind v4 colors the memory pages use.
type memTint struct{ c500, c600, c700, c400 ui.Color }

var (
	memRed     = memTint{ui.Hex("#b37c77"), ui.Hex("#a46f67"), ui.Hex("#8f5e56"), ui.Hex("#c28e8b")}
	memAmber   = memTint{ui.Hex("#cba887"), ui.Hex("#b28a71"), ui.Hex("#966d5b"), ui.Hex("#d3bb93")}
	memEmerald = memTint{ui.Hex("#7da991"), ui.Hex("#668e79"), ui.Hex("#517765"), ui.Hex("#8dbba3")}
	memYellow  = memTint{ui.Hex("#c9b48b"), ui.Hex("#ae9371"), ui.Hex("#8f7156"), ui.Hex("#d6c499")}
)

// text-{c}-600 dark:text-{c}-400.
func (t memTint) text600(p *theme.Palette) ui.Color {
	if p.Dark {
		return t.c400
	}
	return t.c600
}

// text-{c}-700 dark:text-{c}-400.
func (t memTint) text700(p *theme.Palette) ui.Color {
	if p.Dark {
		return t.c400
	}
	return t.c700
}

// memErrorBox is the p-3 rounded-lg border-red-500/30 bg-red-500/10 box
// with an AlertTriangle and text-sm red text.
func memErrorBox(c *ui.Context, p *theme.Palette, msg string) {
	ui.Row(c).Padding(sgStep10).Radius(swCardRadius).Border(1, memRed.c500.Alpha(0.3)).Background(memRed.c500.Alpha(0.1)).
		Gap(sgStep6).AlignItems(ui.Start).Children(func() {
		ui.Icon(c, siMemTriangleAlert).Size(13, 13).TextColor(memRed.c500).Shrink(0).Margin(sgStep2, 0, 0, 0)
		ui.Text(c, msg).FontSize(textSm).LineHeight(lhSm).TextColor(memRed.text600(p)).Grow(1).Basis(0).MinWidth(0)
	})
}

// memPanel is the embedding card's mt-4 p-4 rounded-lg status panel.
func memPanel(c *ui.Context, bg, edge ui.Color, fn func()) {
	ui.Column(c).Margin(sgStep12, 0, 0, 0).Padding(sgStep12).Radius(swCardRadius).Background(bg).Border(1, edge).Children(fn)
}

// memDate is new Date(s).toLocaleString() in en-US.
func memDate(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		if ms, perr := strconv.ParseFloat(s, 64); perr == nil {
			t = time.UnixMilli(int64(ms))
		} else {
			return "Invalid Date"
		}
	}
	return fxSysDateTime(t.Local()) // system locale (fx_sysdates.go)
}

// memLast is s.slice(-n).
func memLast(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

// memNum reads a numeric setting, falling back to def.
func memNum(v any, def float64) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	}
	return def
}

// memAlertAction is AlertDialogAction: the default Button outside the
// settings shell (h-9 px-4, rounded-md, bg-primary).
func memAlertAction(c *ui.Context, p *theme.Palette, label string) ui.Element {
	b := ui.ButtonBase(c).Height(swControlH).Padding(0, sgStep12).Radius(12.125).Justify(ui.Center).AlignItems(ui.Center).Label(label)
	bg := p.Primary
	if b.Hovered() {
		bg = p.Primary.Alpha(0.9)
	}
	b.Background(bg).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05)).Transition(colorFade(hoverDuration))
	return b.Children(func() {
		ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.PrimaryForeground).MaxLines(1)
	})
}

// memToggle is the sleep card's flex items-center gap-1 text-xs
// text-muted-foreground hover:text-foreground disclosure button.
func memToggle(c *ui.Context, p *theme.Palette, key string, icons []*ui.SVG, label string) bool {
	b := ui.ButtonBase(c.Key(key)).Gap(sgStep4).AlignItems(ui.Center).AlignSelf(ui.Start).Label(label)
	fg := p.MutedForeground
	if b.Hovered() {
		fg = p.Foreground
	}
	fg = fadeColor(b, fgKey{}, fg, hoverDuration)
	b.Children(func() {
		for _, ic := range icons {
			ui.Icon(c, ic).Size(9.75, 9.75).TextColor(fg).Shrink(0)
		}
		ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(fg)
	})
	return b.Clicked()
}
