package app

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The form controls the Network and User Interface sections share: the
// shadcn Input and NumberField, the Radix Slider and the native <select>.

// netSFields is the per-window state of the bound inputs: each one's
// draft text and whether it had the focus last frame, by settings path.
type netSFields struct {
	drafts  map[string]*string
	focused map[string]bool
}

func (f *netSFields) draft(path string) *string {
	if f.drafts == nil {
		f.drafts = map[string]*string{}
		f.focused = map[string]bool{}
	}
	d := f.drafts[path]
	if d == nil {
		d = new(string)
		f.drafts[path] = d
	}
	return d
}

func netSState(s *settingsWindow) *netSFields { return pageState[netSFields](s, "netS-fields") }

// num reads a number setting.
func (s *settingsWindow) num(path string) float64 {
	switch v := s.get(path).(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	}
	return 0
}

// netSUnset clears a dotted path of the local copy: it reads as unset (the
// default) and goes to the server as null. Deleting the key would send a
// section without it, and the server's deep merge keeps a key a section
// leaves out, so a field emptied by hand came back with its old value on
// the next sync (X: @gpt666666).
func (s *settingsWindow) netSUnset(path string) {
	keys := strings.Split(path, ".")
	m := s.local
	for _, k := range keys[:len(keys)-1] {
		sub, ok := m[k].(map[string]any)
		if !ok {
			return
		}
		m = sub
	}
	if _, ok := m[keys[len(keys)-1]]; ok {
		m[keys[len(keys)-1]] = nil
	}
}

type netSRingKey struct{}

// netSInputStyle is Input's look: h-9 at the density (29.25), 1px
// border-input, 12px corners, px-3, text-sm, shadow-xs, a transparent
// field (dark: input/30), placeholder muted-foreground/60, and the
// focus-visible border-ring + 3px ring/50 (transition 150ms).
func netSInputStyle(in ui.Element, p *theme.Palette) ui.Element {
	in.Height(swControlH).Padding(0, sgStep10).Radius(swCardRadius).
		FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).
		PlaceholderColor(p.MutedForeground.Alpha(0.6))
	bg := ui.Transparent
	if p.Dark {
		bg = p.Input.Alpha(0.3)
	}
	in.Background(bg)
	border := p.Input
	ring := float32(0)
	if in.Focused() {
		border, ring = p.Ring, 3
	}
	ring = fadeValue(in, netSRingKey{}, ring, hoverDuration)
	in.Border(1, fadeColor(in, fgKey{}, border, hoverDuration))
	if ring > 0.01 {
		in.Shadow(0, 0, 0, ring, p.Ring.Alpha(0.5))
	}
	return in
}

// netSInput is an Input bound to a string setting. empty reports what an
// emptied field stores: unset removes the key (the `|| undefined`
// fields), otherwise "" is kept.
func (s *settingsWindow) netSInput(c *ui.Context, p *theme.Palette, path, placeholder string, password, unset bool) ui.Element {
	f := netSState(s)
	d := f.draft(path)
	in := ui.TextInputBase(c.Key("in-"+path), d)
	if !in.Focused() {
		*d = s.str(path)
	}
	in.Placeholder(placeholder).Label(placeholder)
	if password {
		in.Password()
	}
	netSInputStyle(in, p)
	if in.Changed() {
		if *d == "" && unset {
			s.netSUnset(path)
		} else {
			s.set(path, *d)
		}
	}
	return in
}

// netSNumber is NumberField bound to a number setting, shown as
// value/scale (the LLM timeouts show seconds and store ms). The text is a
// draft: a complete in-range number applies live, blur and Enter clamp it
// (or put the value back when it is empty). It reports a commit.
func (s *settingsWindow) netSNumber(c *ui.Context, p *theme.Palette, path, label, placeholder string, lo, hi, scale float64) ui.Element {
	f := netSState(s)
	d := f.draft(path)
	val := math.Round(s.num(path) / scale)
	shown := strconv.FormatFloat(val, 'f', -1, 64)
	in := ui.TextInputBase(c.Key("num-"+path), d)
	focused := in.Focused()
	if !focused && !f.focused[path] {
		*d = shown
	}
	if placeholder != "" {
		in.Placeholder(placeholder)
	}
	in.Label(label)
	netSInputStyle(in, p)
	fa2NumberStep(in, lo, hi, fa2NetStep(path), false, func(n float64) { s.set(path, n*scale) }) // fa2_numstep.go
	parse := func() (float64, bool) {
		t := strings.TrimSpace(*d)
		if t == "" {
			return 0, false
		}
		// A whole integer: "8080.5", "1e3" or "80abc" is no number here,
		// where parseInt would take 8080, 1 or 80 without a word.
		n, err := strconv.ParseInt(t, 10, 64)
		if err != nil {
			return 0, false
		}
		return float64(n), true
	}
	if in.Changed() {
		if n, ok := parse(); ok && n >= lo && n <= hi && n != val {
			s.set(path, n*scale)
		}
	}
	commit := in.Submitted() || (f.focused[path] && !focused)
	f.focused[path] = focused
	if commit {
		n, ok := parse()
		if !ok {
			*d = shown
		} else {
			n = min(hi, max(lo, n))
			*d = strconv.FormatFloat(n, 'f', -1, 64)
			if n != val {
				s.set(path, n*scale)
			}
		}
	}
	return in
}

type netSThumbRingKey struct{}

// netSSlider is the Radix Slider: a 4.875 (h-1.5) bg-muted rounded track
// with its bg-primary range, and a 13px bg-background thumb with a
// border-primary 1px edge and shadow-sm that the 4px ring/50 rings on
// hover (transition 150ms). The thumb overflows the track, kept in bounds
// as Radix does: its center runs from 6.5 to W-6.5. It reports a change.
func netSSlider(c *ui.Context, p *theme.Palette, key, label string, value *float64, lo, hi, step float64) bool {
	if w3On() { // z6: the retro slider (z6r_slider.go)
		v, changed := z6rSlider(c.Key("slider-"+key), *value, lo, hi, step, label)
		*value = v
		return changed
	}
	changed := false
	ui.Box(c.Key("slider-" + key)).Height(4.875).Children(func() {
		sl := ui.SliderBase(c.Key("base"), value, lo, hi).Step(step).Label(label).
			Absolute().Left(0).Right(0).Top(-4.0625).Height(13)
		frac := float32((*value - lo) / (hi - lo))
		frac = min(1, max(0, frac))
		sl.Draw(func(pt *ui.Painter, r ui.Rect) {
			tr := ui.Rect{X: r.X, Y: r.Y + 4.0625, W: r.W, H: 4.875}
			pt.Fill(tr, p.Muted, 2.4375)
			if frac > 0 {
				pt.Fill(ui.Rect{X: tr.X, Y: tr.Y, W: tr.W * frac, H: tr.H}, p.Primary, 2.4375)
			}
		})
		changed = sl.Changed()
		sl.Children(func() {
			w := sl.Bounds().W
			x := frac*w + 6.5 - frac*13
			th := ui.Box(c.Key("thumb")).Absolute().Left(x-6.5).Top(0).Size(13, 13).Radius(6.5).
				Background(p.Background).Border(1, p.Primary).
				Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 1, 2, -1, ui.RGBA(0, 0, 0, 0.1))
			ring := float32(0)
			if th.Hovered() || sl.Dragging() || sl.FocusVisible() {
				ring = 4
			}
			ring = fadeValue(th, netSThumbRingKey{}, ring, hoverDuration)
			if ring > 0.01 {
				th.Shadow(0, 0, 0, ring, p.Ring.Alpha(0.5))
			}
		})
	})
	return changed
}

// netSScale is the slider's flex justify-between text-xs muted scale,
// mt-1.
func netSScale(c *ui.Context, p *theme.Palette, labels ...string) {
	ui.Row(c).Justify(ui.SpaceBetween).Margin(sgStep4, 0, 0, 0).Children(func() {
		for _, l := range labels {
			ui.Text(c, l).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
		}
	})
}

// netSNativeSelect is a plain <select class="w-full px-3 py-2 border
// border-gray-300 rounded-md">: Chromium's 33px menu-list button with its
// 13px text and bold chevron, opening the system pop-up menu.
func netSNativeSelect(c *ui.Context, p *theme.Palette, id, value string, opts []selOpt) (string, bool) {
	cur := value
	for _, o := range opts {
		if o.value == value {
			cur = o.label
		}
	}
	border := ui.Hex("#d1d5db")
	if p.Dark {
		border = ui.Hex("#4b5563")
	}
	picked, ok := "", false
	b := ui.ButtonBase(c.Key("nsel-"+id)).Height(33).Padding(sgStep2, sgStep2, 0, sgStep12).Radius(swCardRadius).
		Border(1, border).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(sgStep6).Label(cur)
	if p.Dark {
		b.Background(ui.Hex("#3b3b3b"))
	} else {
		b.Background(ui.Hex("#ffffff"))
	}
	b.Children(func() {
		ui.Text(c, cur).FontSize(13).LineHeight(1.2).TextColor(p.Foreground).MaxLines(1).Grow(1).TextAlign(ui.Start)
		ui.Icon(c, siNetChevron).Size(14, 14).TextColor(p.Foreground)
	})
	b.Menu(func(m *ui.Menu) {
		for _, o := range opts {
			if m.Item(o.label).Checked(o.value == value).Chosen() {
				picked, ok = o.value, true
			}
		}
	})
	return picked, ok
}
