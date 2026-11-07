package app

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// mrBrailleFrames is WorkingIndicator's FRAMES, ora's "dots": seven of
// eight braille dots lit, the missing one going round.
var mrBrailleFrames = [...]string{"⣾", "⣽", "⣻", "⢿", "⡿", "⣟", "⣯", "⣷"}

// mrBrailleGlyphs caches each frame's glyphs, shaped once.
var mrBrailleGlyphs [len(mrBrailleFrames)][]ui.Glyph

// mrBrailleFont is font-mono text-[12px].
var mrBrailleFont = ui.Font{Family: theme.FontMono, Size: 12}

// mrBrailleSize is h-3 w-3.
const mrBrailleSize = 9.75

// mrBrailleFrame is the frame shown n since the clock's epoch with ticks
// of tick: it advances on every other tick.
func mrBrailleFrame(n int64, tick time.Duration) int {
	return int((n / int64(2*tick)) % int64(len(mrBrailleFrames)))
}

// mrBrailleSpinner is WorkingIndicator: an inline-flex h-3 w-3 box,
// centring one font-mono 12px leading-none glyph in muted-foreground/60,
// the frame stepping every other tick of the shared animation clock
// (p3_animclock.go) and repainting without building the view.
func mrBrailleSpinner(c *ui.Context) ui.Element {
	tick := d1ClockTickOf(c) // d1_ambient.go: 10 fps behind another app
	return ui.Box(c).Size(mrBrailleSize, mrBrailleSize).Shrink(0).Label(i18n.T("common.working", "Working")).Draw(func(pt *ui.Painter, r ui.Rect) {
		step := int64(2 * tick)
		n := p3ClockSince(pt.Now())
		pt.After(time.Duration(step - n%step))
		i := mrBrailleFrame(n, tick)
		g := mrBrailleGlyphs[i]
		if g == nil {
			g = ui.Shape(mrBrailleFrames[i], mrBrailleFont)
			mrBrailleGlyphs[i] = g
		}
		if len(g) == 0 {
			return
		}
		var adv float32
		for _, gl := range g {
			adv = max(adv, gl.X+gl.Advance)
		}
		m := mrBrailleFont.Metrics()
		// leading-none: a 12px line box centred in the 9.75px box.
		top := r.Y + (r.H-mrBrailleFont.Size)/2
		base := top + (mrBrailleFont.Size-m.Ascent-m.Descent)/2 + m.Ascent
		col := pt.Theme().TextMuted
		pt.Glyphs(g, r.X+(r.W-adv)/2, base, col.Alpha(float32(col.A)/255*0.6))
	})
}
