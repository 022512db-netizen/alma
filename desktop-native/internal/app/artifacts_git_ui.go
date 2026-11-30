package app

// The small shadcn pieces the Commit and Changes tabs are built from, at
// the main window's density (1rem = 13 DIPs): buttons, the Radix
// checkbox, spinners, status letters, relative dates and byte sizes.

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The git views' tints: Tailwind's families (400 lighter for a dark
// theme, 600/700 deeper for a light one), taken down to quiet,
// low-chroma tones so status letters, counts and diff rows don't shout.
var (
	artGYellow500  = ui.Hex("#bfa36f")
	artGGray400    = ui.Hex("#9a9da4")
	artGGray500    = ui.Hex("#74777e")
	artGGreen500   = ui.Hex("#74a688")
	artGRed500     = ui.Hex("#c47e7e")
	artGBlue500    = ui.Hex("#7491b0")
	artGBlue400    = ui.Hex("#93abc6")
	artGOrange500  = ui.Hex("#c38f68")
	artGEmerald400 = ui.Hex("#94c2a8")
	artGEmerald500 = ui.Hex("#74a688")
	artGEmerald600 = ui.Hex("#558a6c")
	artGEmerald700 = ui.Hex("#436f57")
	artGSky400     = ui.Hex("#94b5c9")
	artGSky600     = ui.Hex("#557d96")
	artGRose400    = ui.Hex("#d49a9a")
	artGRose500    = ui.Hex("#c47e7e")
	artGRose600    = ui.Hex("#a96365")
	artGRose700    = ui.Hex("#8d5053")
	artGViolet400  = ui.Hex("#aba0c8")
	artGViolet600  = ui.Hex("#76699b")
	artGAmber500   = ui.Hex("#c49a62")
)

// artGStatus is GitFileItem's statusIcons / statusColors.
func artGStatus(status string) (string, ui.Color) {
	switch status {
	case "modified":
		return "M", artGYellow500
	case "added":
		return "A", artGGreen500
	case "deleted":
		return "D", artGRed500
	case "renamed":
		return "R", artGBlue500
	case "copied":
		return "C", artGBlue500
	case "untracked":
		return "?", artGGray400
	case "ignored":
		return "!", artGGray500
	case "conflicted":
		return "U", artGOrange500
	}
	return "?", artGGray400
}

type artGBtnKind int

const (
	artGPrimary artGBtnKind = iota
	artGOutline
	artGGhost
)

// artGBtn is Button with text and an optional leading icon: h tall, px
// sides, rounded-xl, text-sm font-medium (or text-xs when small),
// transition-all, disabled:opacity-50.
func artGBtn(c *ui.Context, p *theme.Palette, k artGBtnKind, h, px float32, small bool, icon *ui.SVG, spin bool, label string, disabled bool) ui.Element {
	return artGBtnG(c, p, k, h, px, 6.5, small, icon, spin, label, disabled)
}

// artGBtnG is artGBtn with its icon-to-label gap.
func artGBtnG(c *ui.Context, p *theme.Palette, k artGBtnKind, h, px, gap float32, small bool, icon *ui.SVG, spin bool, label string, disabled bool) ui.Element {
	b := ui.ButtonBase(c).Height(h).Padding(0, px).Radius(radiusXl).Justify(ui.Center).AlignItems(ui.Center).Gap(gap).
		Label(label).Disabled(disabled).Shrink(0)
	polDenBtn(b, h, label == "")
	hov := b.Hovered() && !disabled
	fg := p.Foreground
	switch k {
	case artGPrimary:
		bg := p.Primary
		if hov {
			bg = p.Primary.Alpha(0.9)
		}
		b.Background(bg).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
		fg = p.PrimaryForeground
	case artGOutline:
		artGOutlineBg(p, b, hov)
	case artGGhost:
		if hov {
			b.Background(p.Muted.Alpha(0.5))
		}
	}
	b.Transition(colorFade(hoverDuration))
	fs, lh := float32(textSm), float32(lhSm)
	if small {
		fs, lh = textXs, lhXs
	}
	return b.Children(func() {
		if icon != nil {
			artGIcon(c, icon, 11.375, fg, spin)
		}
		ui.Text(c, label).FontSize(fs).FontWeight(500).LineHeight(lh).TextColor(fg).NoWrap()
	})
}

// artGOutlineBg is variant="outline": a border, bg-accent on hover; in
// dark, bg-input/30 and border-input, bg-input/50 on hover.
func artGOutlineBg(p *theme.Palette, b ui.Element, hov bool) {
	if p.Dark {
		bg := p.Input.Alpha(0.3)
		if hov {
			bg = p.Input.Alpha(0.5)
		}
		b.Background(bg).Border(1, p.Input)
	} else {
		b.Border(1, p.Border)
		if hov {
			b.Background(hoverFill(p))
		}
	}
	b.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
}

// artGIconBtn is a ghost icon-only Button: w×h, rounded-xl, the icon at
// isz in fg, hover bg-muted/50.
func artGIconBtn(c *ui.Context, p *theme.Palette, w, h float32, icon *ui.SVG, isz float32, fg ui.Color, spin bool, label string, disabled bool) ui.Element {
	b := ui.ButtonBase(c).Size(w, h).Radius(radiusXl).Justify(ui.Center).AlignItems(ui.Center).
		Label(label).Tooltip(label).Disabled(disabled).Shrink(0)
	if b.Hovered() && !disabled {
		b.Background(rowHover(p))
	}
	b.Transition(colorFade(hoverDuration))
	return b.Children(func() { artGIcon(c, icon, isz, fg, spin) })
}

// artGIcon is a lucide icon; spinning, Loader2's animate-spin.
func artGIcon(c *ui.Context, icon *ui.SVG, size float32, fg ui.Color, spin bool) ui.Element {
	if spin {
		icon = artGILoader2
	}
	ic := ui.Icon(c, icon).Size(size, size).TextColor(fg).Shrink(0)
	if spin {
		ic.TransformOrigin(0.5, 0.5).Rotate(spinDeg(ic, "spin", time.Second))
	}
	return ic
}

// artGCheckbox is the Radix Checkbox at size-3.5: rounded 4px,
// border-foreground/50 (dark bg-input/30), checked bg-primary with its
// check. It reports a click.
func artGCheckbox(c *ui.Context, p *theme.Palette, on, disabled bool, label string) bool {
	return artGCheckbox3(c, p, on, false, disabled, label)
}

// artGIMinus is Lucide's minus, the mark of a mixed checkbox.
var artGIMinus = lucide(`<path d="M5 12h14"></path>`)

// artGCheckbox3 is artGCheckbox that can be mixed, standing for a group
// of which some are on: filled, with a minus for the check.
func artGCheckbox3(c *ui.Context, p *theme.Palette, on, mixed, disabled bool, label string) bool {
	b := ui.ButtonBase(c).Size(11.375, 11.375).Radius(4).Justify(ui.Center).AlignItems(ui.Center).Shrink(0).
		Label(label).Disabled(disabled).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05)).Role(ui.RoleCheckBox)
	if mixed {
		b.Mixed()
	} else {
		b.Checked(on)
	}
	if on || mixed {
		b.Background(p.Primary).Border(1, p.Primary)
	} else {
		b.Border(1, p.Foreground.Alpha(0.5))
		if p.Dark {
			b.Background(p.Input.Alpha(0.3))
		}
	}
	b.Children(func() {
		switch {
		case mixed:
			ui.Icon(c, artGIMinus).Size(9.75, 9.75).TextColor(p.PrimaryForeground)
		case on:
			ui.Icon(c, artGICheck).Size(9.75, 9.75).TextColor(p.PrimaryForeground)
		}
	})
	return b.Clicked() && !disabled
}

// artGCentered is the panels' centered state column: p-4, gap-3, items
// centered, text-muted-foreground.
func artGCentered(c *ui.Context, fn func()) {
	ui.Column(c).Grow(1).FillWidth().Padding(13).Gap(9.75).AlignItems(ui.Center).Justify(ui.Center).Children(fn)
}

// artGLoading is a Loader2 with its caption, as the panels' loading rows.
func artGLoading(c *ui.Context, p *theme.Palette, label string) {
	ui.Row(c).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Padding(13, 0).Children(func() {
		artGIcon(c, artGILoader2, 13, p.MutedForeground, true).Margin(0, 6.5, 0, 0)
		ui.Text(c, label).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
	})
}

// artGTimeAgo is date-fns formatDistanceToNow(date, {addSuffix: true}).
func artGTimeAgo(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	suffix := func(s string) string {
		if d < 0 {
			return "in " + s
		}
		return s + " ago"
	}
	if d < 0 {
		d = -d
	}
	secs := d.Seconds()
	mins := int(math.Round(secs / 60))
	switch {
	case mins < 1:
		return suffix("less than a minute")
	case mins < 2:
		return suffix("1 minute")
	case mins < 45:
		return suffix(fmt.Sprintf("%d minutes", mins))
	case mins < 90:
		return suffix("about 1 hour")
	case mins < 1440:
		return suffix(fmt.Sprintf("about %d hours", int(math.Round(float64(mins)/60))))
	case mins < 2520:
		return suffix("1 day")
	case mins < 43200:
		return suffix(fmt.Sprintf("%d days", int(math.Round(float64(mins)/1440))))
	case mins < 86400:
		n := int(math.Round(float64(mins) / 43200))
		return suffix(fmt.Sprintf("about %d month%s", n, artGPlural(n)))
	}
	months := artGMonths(t, now)
	if months < 12 {
		n := int(math.Round(float64(mins) / 43200))
		return suffix(fmt.Sprintf("%d months", n))
	}
	years := months / 12
	rem := months % 12
	switch {
	case rem < 3:
		return suffix(fmt.Sprintf("about %d year%s", years, artGPlural(years)))
	case rem < 9:
		return suffix(fmt.Sprintf("over %d year%s", years, artGPlural(years)))
	}
	return suffix(fmt.Sprintf("almost %d years", years+1))
}

// artGMonths is date-fns differenceInMonths, at least 1.
func artGMonths(t, now time.Time) int {
	a, b := t, now
	if a.After(b) {
		a, b = b, a
	}
	m := (b.Year()-a.Year())*12 + int(b.Month()-a.Month())
	if b.Day() < a.Day() {
		m--
	}
	if m < 1 {
		m = 1
	}
	return m
}

func artGPlural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// artGParseTime reads the server's ISO dates.
func artGParseTime(s string) time.Time {
	for _, f := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05 -0700", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// artGFormatBytes is formatBytes: one decimal, base 1024.
func artGFormatBytes(n int) string {
	if n == 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB"}
	i := int(math.Floor(math.Log(float64(n)) / math.Log(1024)))
	if i >= len(units) {
		i = len(units) - 1
	}
	v := float64(n) / math.Pow(1024, float64(i))
	s := fmt.Sprintf("%.1f", v)
	// parseFloat drops a trailing .0.
	s = strings.TrimSuffix(s, ".0")
	return s + " " + units[i]
}

// artGSplitPath splits a path into its file name and directory.
func artGSplitPath(path string) (name, dir string) {
	i := strings.LastIndex(path, "/")
	if i < 0 {
		return path, ""
	}
	return path[i+1:], path[:i]
}
