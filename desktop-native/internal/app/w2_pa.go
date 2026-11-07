package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// w2PaPasteTarget is the runner's paste target: the first image
// placeholder that is still empty, else the first one taking several
// images, else — every single-image slot filled — the first image
// placeholder, whose image the paste replaces (PromptAppRunnerContent's
// handlePaste).
func w2PaPasteTarget(phs []api.QwPaPlaceholder, files map[string][]qwPaUpFile) *api.QwPaPlaceholder {
	var multi, first *api.QwPaPlaceholder
	for i := range phs {
		ph := &phs[i]
		if ph.Type != "image" {
			continue
		}
		if len(files[ph.ID]) == 0 {
			return ph
		}
		if first == nil {
			first = ph
		}
		if multi == nil && ph.Multiple {
			multi = ph
		}
	}
	if multi != nil {
		return multi
	}
	return first
}

// w2PaNumSanitize keeps what <input type="number"> lets one type:
// digits, a sign, a decimal point and an exponent.
func w2PaNumSanitize(s string) string {
	ok := true
	for _, r := range s {
		if !strings.ContainsRune("0123456789+-.eE", r) {
			ok = false
			break
		}
	}
	if ok {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune("0123456789+-.eE", r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// w2PaNumValue is the input's value as the form sends it: a Number,
// or "" when the text is empty or not a number (an invalid number
// input's value is "").
func w2PaNumValue(s string) any {
	s = strings.TrimSpace(s)
	f, err := strconv.ParseFloat(s, 64)
	if s == "" || err != nil {
		return ""
	}
	return f
}

// w2PaNumStep is stepUp/stepDown: step 1 from the value (0 when empty or
// invalid), clamped to min and max.
func w2PaNumStep(s string, dir float64, ph api.QwPaPlaceholder) string {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		v = 0
	}
	v += dir
	if ph.Min != nil && v < *ph.Min {
		v = *ph.Min
	}
	if ph.Max != nil && v > *ph.Max {
		v = *ph.Max
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// w2PaNumberInput is the number placeholder's <Input type="number"
// min max>: only number characters go in, ArrowUp/ArrowDown and the
// spin buttons (shown on hover, as Chromium's) step it within min/max.
func w2PaNumberInput(c *ui.Context, p *theme.Palette, v *string, ph api.QwPaPlaceholder, paste func(string) bool) {
	*v = w2PaNumSanitize(*v)
	box := ui.Box(c.Key("w2-num")).FillWidth()
	hov := box.Hovered()
	box.Children(func() {
		in := g5Input(c.Key("in"), p, v, ph.Placeholder).FillWidth().FontSize(13).LineHeight(1.5).OnPaste(paste).
			Padding(0, 26, 0, 9.75)
		end := x2CaretEnd(in) // x2_numstep.go
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Mods != 0 {
				return false
			}
			switch k.Key {
			case ui.KeyUp:
				*v = w2PaNumStep(k.Text(), 1, ph)
				k.SetText(*v) // x2_numstep.go: the caret goes to the end
				*end = true
				return true
			case ui.KeyDown:
				*v = w2PaNumStep(k.Text(), -1, ph)
				k.SetText(*v) // x2_numstep.go: the caret goes to the end
				*end = true
				return true
			}
			return false
		})
		if !hov { // Chromium shows the spin buttons on hover
			return
		}
		ui.Column(c.Key("spin")).Absolute().Top(4).Bottom(4).Right(6.5).Width(13).Children(func() {
			for i, dir := range []float64{1, -1} {
				icon, label := w2IChevronUp, "Increment"
				if dir < 0 {
					icon, label = w2IChevronDown, "Decrement"
				}
				b := ui.ButtonBase(c.Key("s" + itoa(i))).Grow(1).FillWidth().Radius(2).Justify(ui.Center).AlignItems(ui.Center).
					Label(label)
				if b.Hovered() {
					b.Background(p.Muted)
				}
				b.Children(func() { ui.Icon(c, icon).Size(9, 9).TextColor(p.MutedForeground) })
				if b.Clicked() {
					*v = w2PaNumStep(*v, dir, ph)
				}
			}
		})
	})
}
