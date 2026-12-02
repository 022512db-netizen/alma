package app

// A code block is one quiet surface: the code background, a hairline
// edge and rounded corners, with no header strip.
//   - with a language, its name sits small and muted in the top-left
//     corner above the code;
//   - the copy button floats in the top-right corner, hidden until the
//     block is hovered or the button has focus (opacity, 150ms ease); the
//     code keeps clear of it;
//   - useStickyButton: on a block taller than the message list, the copy
//     button pins 12px below the list's top while the block scrolls past,
//     bare (no background) and always shown;
//   - the button's tooltip is codeBlock.copyCode, codeBlock.copied for 2s
//     after a copy.

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// w5CodeState is nothing yet: the blocks' state lives in their elements.
type w5CodeState struct{}

// w5CodeBlock builds b in codeBlock's place and reports that it did.
func (a *App) w5CodeBlock(c *ui.Context, b *markdown.CodeBlockView) bool {
	p := paletteLight
	if a.mdDark {
		p = paletteDark
	}
	key := fmt.Sprintf("code:%p:%d", &a.md, b.Index)
	copied := !a.copiedAt[key].IsZero() && c.Now().Sub(a.copiedAt[key]) < 2*time.Second
	col := ui.Column(c).Background(p.CodeBlockBg).Border(1, p.CodeBlockEdge).Radius(radiusXl).Clip()
	// Sticky only when the block is taller than the list showing it.
	tall := false
	if ts := a.state(a.current); ts != nil {
		if _, _, vp := ts.list.Metrics(); vp > 0 && float64(col.Bounds().H) > vp {
			tall = true
		}
	}
	hov := col.Hovered()
	lang := b.Language != ""
	col.Children(func() {
		if lang {
			// The language: 11px muted, 9px from the top, on the code's
			// left edge; the code follows 3px below it.
			ui.Row(c).Padding(9, 13, 0, 13).Children(func() {
				ui.Text(c, b.Language).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground.Alpha(.85)).Unselectable()
			})
		}
		// p-[13px] all round, clear of the copy button on the right while
		// no language line lifts the code below it: Body pads em(0.25) on
		// top.
		top := float32(13 - 3.25)
		if lang {
			top = 0
		}
		body := ui.Column(c).Padding(top, 0, 0, 0)
		if !lang {
			body.PaddingEnd(32.5 - 13)
		}
		ui.MarkBlock(body, false) // z6: the <pre> (a capture candidate) holds that padding too
		body.Children(func() { b.Body(c).FontSize(textSm) })
		a.w5CodeCopy(c, p, b, key, copied, tall, hov, col)
	})
	return true
}

// w5CodeCopy is the copy button, in an overlay down the block's right
// edge, so that it can pin (Sticky) while the block scrolls past.
func (a *App) w5CodeCopy(c *ui.Context, p *theme.Palette, b *markdown.CodeBlockView, key string, copied, tall, hov bool, col ui.Element) {
	label := i18n.T("codeBlock.copyCode", "Copy code")
	icon := luCopy
	if copied {
		label, icon = i18n.T("codeBlock.copied", "Copied!"), luCheck
	}
	lane := ui.Column(c.Key("w5copy")).Absolute().Top(0).Bottom(0).Right(0).PassThrough()
	lane.Children(func() {
		// 4px in from the corner, the button's own 2px around it over
		// the code's background, which hides any code running under it.
		wrap := ui.Box(c).Margin(4, 4, 0, 0).Padding(2)
		if tall {
			wrap.Sticky(6)
		}
		stuck := tall && wrap.Bounds().Y > col.Bounds().Y+4.5
		g := ghostIcon{w: 22, radius: radiusSm, icon: 12.5, fg: p.MutedForeground, hoverFg: p.Foreground, hoverBg: p.MutedForeground.Alpha(.1)}
		if stuck {
			g.hoverBg = p.CodeBlockBg.Alpha(0)
		} else {
			wrap.Background(p.CodeBlockBg).Radius(radiusMd)
		}
		op := float32(0)
		if hov || stuck || copied || wrap.FocusWithin() {
			op = 1
		}
		// Fades in and out with the pointer (ease, 150ms).
		op = wrap.AnimateWith("op", op, 150*time.Millisecond, ui.CubicBezier(.25, .1, .25, 1))
		wrap.Opacity(op)
		wrap.Children(func() {
			btn := g.build(c, p, icon, label)
			if btn.Clicked() && !b.Open {
				c.WriteClipboard(strings.TrimSuffix(b.Code(), "\n"))
				a.copiedAt[key] = c.Now()
				c.After(2 * time.Second)
			}
		})
	})
}

func b2f(v bool) float32 {
	if v {
		return 1
	}
	return 0
}
