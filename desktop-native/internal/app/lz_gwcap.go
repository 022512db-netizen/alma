package app

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	_ "image/png"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Window capture (gwcap*.go) refinements of the 1:1 pass.

// lzCapThumbFS holds the preset swatches (w-7 h-7 bg-cover), made from
// gwcap_assets at 64px: they decode in a moment, so the swatches show on
// the dialog's first frame, as the browser's cached url()s do, instead
// of after the 2560px photographs decode.
//
//go:embed lz_gwcap_thumbs/*.png
var lzCapThumbFS embed.FS

var lzCapThumbSet = sync.OnceValue(func() map[string]*ui.Bitmap {
	m := map[string]*ui.Bitmap{}
	for _, id := range gwcPresetIDs {
		b, err := lzCapThumbFS.ReadFile("lz_gwcap_thumbs/" + id + ".png")
		if err != nil {
			continue
		}
		img, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			continue
		}
		m[id] = ui.NewBitmap(img)
	}
	return m
})

// lzCapThumbs is a fresh map of the preset swatches, for gwcState.thumbs.
func lzCapThumbs() map[string]*ui.Bitmap {
	src := lzCapThumbSet()
	m := make(map[string]*ui.Bitmap, len(src))
	for k, v := range src {
		m[k] = v
	}
	return m
}

// lzCapPipette is the custom swatch's Pipette, text-white/80
// mix-blend-difference over the swatch's solid colour: 20% of it plus
// 80% of its difference from white.
func lzCapPipette(bg ui.Color) ui.Color {
	ch := func(v uint8) uint8 {
		f := 0.2*float32(v) + 0.8*float32(255-v)
		return uint8(min(255, f+0.5))
	}
	return ui.RGBA(ch(bg.R), ch(bg.G), ch(bg.B), 1)
}

// lzCapBoxes are collectRedactionCandidates' elements as the last frame
// showed them: images (img) first, then the blocks of text (p, li, pre,
// h*, td, textarea), which TextBoxes gives a box each.
func lzCapBoxes(c *ui.Context) []ui.Rect {
	return x2CapBoxes(c) // x2_capblocks.go: the content blocks first
}

// lzCapRegionTip is the regions' title: "Click to redact" over a
// suggestion, "Click to remove redaction" over an applied one, shown as
// the toolbar's titles are, above the region.
func (a *App) lzCapRegionTip(c *ui.Context, frame ui.Element, st *gwcState, g gwcGeo) {
	key := st.hoverRegion
	if st.mode != "redact" || key == "" || st.drag.kind != 0 || st.raw == nil || !g.ok {
		return
	}
	var rg gwcRegion
	found := false
	switch {
	case strings.HasPrefix(key, "u:"):
		var i int
		fmt.Sscanf(key[2:], "%d", &i)
		if s := st.snap(); i >= 0 && i < len(s.custom) {
			rg, found = s.custom[i], true
		}
	default:
		for _, cd := range st.raw.cands {
			if cd.Key == key[2:] {
				rg, found = cd.gwcRegion, true
				break
			}
		}
	}
	if !found {
		return
	}
	label := i18n.T("capture.regionRemove", "Click to remove redaction")
	if strings.HasPrefix(key, "c:") {
		label = i18n.T("capture.regionSuggestion", "Click to redact")
	}
	f := st.toFrame(g, rg)
	var anchor ui.Element
	frame.Children(func() {
		anchor = ui.Box(c.Key("lz-cap-tip")).Absolute().Left(f.X).Top(f.Y).Size(f.W, f.H).PassThrough()
	})
	t := c.Theme()
	fill, text := t.Inverse, t.InverseText
	if fill == ui.Transparent {
		fill = t.Text
	}
	if text == ui.Transparent {
		text = t.Background
	}
	ui.TooltipBase(c, frame, func(tip ui.Element) {
		tip.MaxWidth(t.Space(80)).Padding(t.Space(1.25), t.Space(2)).Radius(t.Space(1.25)).
			Background(fill).TextColor(text).FontSize(t.FontSize - 1)
		tip.Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, 0.2))
		tip.Children(func() { ui.Text(c, label) })
		tip.AttachTo(anchor, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, t.Space(1.5), 0)
	})
}

// lzToastCards are the toasts, which sonner keeps over every dialog: while
// the capture dialog shows they go into an overlay of their own, above
// its backdrop.
func (a *App) lzToastCards(c *ui.Context, p *theme.Palette) {
	if st := gwcStates[a]; st == nil || !st.open || st.grab.active {
		a.toastCards(c, p)
		return
	}
	ui.Overlay(c, func() {
		ui.Box(c.Key("lz-toasts")).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough().Children(func() {
			a.toastCards(c, p)
		})
	})
}
