package app

// async-code-block.tsx's frame around a code block:
//   - with a language, a header (language icon and name, copy button) over
//     a hairline;
//   - without one, no header: the copy button sits in the corner on the
//     code background (p-2 rounded-bl), hidden until the block is hovered
//     (transition-opacity, 150ms), and the code keeps pr-10 clear of it;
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
			ui.Row(c).Height(27).PaddingStart(6.5).PaddingEnd(3.25).Gap(4.875).AlignItems(ui.Center).
				BorderWidth(0, 0, 1, 0).BorderColor(p.CodeBlockEdge).Children(func() {
				if ic := langIcon(b.Language); ic != nil {
					ui.Image(c, ic).Size(12, 12)
				}
				ui.Text(c, b.Language).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Unselectable()
				ui.Spacer(c)
				ui.Box(c).Size(19.5, 19.5) // the button's place: it draws above
			})
		}
		// pre p-4 (pr-10 without a header): Body pads em(0.25) on top.
		body := ui.Column(c).Padding(13-3.25, 0, 0, 0)
		if !lang {
			body.PaddingEnd(32.5 - 13)
		}
		ui.MarkBlock(body, false) // z6: the <pre> (a capture candidate) holds that padding too
		body.Children(func() { b.Body(c).FontSize(textSm) })
		a.w5CodeCopy(c, p, b, key, copied, lang, tall, hov, col)
	})
	return true
}

// w5CodeCopy is the copy button, in an overlay down the block's right
// edge, so that it can pin (Sticky) while the block scrolls past.
func (a *App) w5CodeCopy(c *ui.Context, p *theme.Palette, b *markdown.CodeBlockView, key string, copied, lang, tall, hov bool, col ui.Element) {
	label := i18n.T("codeBlock.copyCode", "Copy code")
	icon := luCopy
	if copied {
		label, icon = i18n.T("codeBlock.copied", "Copied!"), luCheck
	}
	lane := ui.Column(c.Key("w5copy")).Absolute().Top(0).Bottom(0).Right(0).PassThrough()
	lane.Children(func() {
		// The header's pr-1 py-1, or the corner's p-2.
		pad := float32(3.25)
		if !lang {
			pad = 0
		}
		wrap := ui.Box(c).Margin(pad, pad, 0, 0)
		if tall {
			wrap.Sticky(12 - 6.5*b2f(!lang))
		}
		stuck := tall && wrap.Bounds().Y > col.Bounds().Y+pad+.5
		g := ghostIcon{w: 19.5, radius: 3.25, icon: 11.375, fg: p.MutedForeground, hoverFg: p.Foreground, hoverBg: p.MutedForeground.Alpha(.1)}
		if stuck {
			g.hoverBg = p.CodeBlockBg.Alpha(0)
		}
		if !lang {
			wrap.Padding(6.5)
			if !stuck {
				wrap.Background(p.CodeBlockBg).Radius(0, 0, 0, 3.25)
			}
			op := float32(0)
			if hov || stuck {
				op = 1
			}
			op = wrap.AnimateWith("op", op, 150*time.Millisecond, ui.CubicBezier(.4, 0, .2, 1))
			wrap.Opacity(op)
			if op == 0 {
				wrap.PassThrough()
			}
		}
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
