package app

// Settings → User Interface → Reply Style (ui.replyStyle): "classic" sets
// a reply as before the article look (0.4.1488): the page's own 13px at
// its line height, in full ink, blocks .8em apart — the user's bubble and
// the reply one size, tighter and sharper (Discord: zkliang). Code blocks,
// tables and quotes keep their current look. No setting is "reading".

import (
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

const msgReplyStyleDefault = "reading"

// msgReplyStyle is the chosen style's name: "classic", else the default.
func msgReplyStyle(v any) string {
	if s, _ := v.(string); s == "classic" {
		return s
	}
	return msgReplyStyleDefault
}

func (a *App) msgClassicProse() bool {
	return msgReplyStyle(a.polSetting("ui", "replyStyle")) == "classic"
}

// msgClassicTheme turns th, msgProseTheme's look, back to the classic
// type and rhythm of base (a.md's theme).
func msgClassicTheme(th, base *markdown.Theme, p *theme.Palette) {
	th.FontSize, th.LineHeight = base.FontSize, base.LineHeight
	th.CodeLineHeight = base.CodeLineHeight
	th.ListPadding, th.NestedListIndent, th.NestedListSpacing = base.ListPadding, base.NestedListIndent, base.NestedListSpacing
	th.ListItemPadding = base.ListItemPadding
	th.Text, th.Strong, th.StrongWeight = base.Text, base.Strong, base.StrongWeight
	sizes := [6]float32{1.5, 1.3, 1.15, 1, 1, 1}
	for i := range th.Headings {
		th.Headings[i] = markdown.HeadingStyle{Size: sizes[i], Weight: 600, Color: p.Foreground, Top: 1.5, Bottom: .5, LineHeight: 1.3}
	}
	th.BlockSpacing, th.FigureSpacing = .8, 1
	bg, fg := fb1InlineCode(p, p.Foreground.Alpha(.9))
	fb1CodePill(th, bg, fg, base.FontSize*.88, 4.5, 1.25, 4)
	// The ems msgProseTheme sized for 15px, for this size.
	k := msgProseSize / base.FontSize
	th.CodeBlockPadding *= k
	th.TableHeaderSize = textSm / textBody
	th.TableFontSize = textSm / textBody
	th.TableLineHeight = lhSm
	th.TableCellPadding = [2]float32{th.TableCellPadding[0] * k, th.TableCellPadding[1] * k}
	th.QuotePadding *= k
}
