package app

// A reply's ```svg block (or ```xml holding an <svg>) shows the image, with
// its source a click away, where the thread's artifacts live in the
// workspace and the block is not lifted into an artifact chip — it showed
// only its XML (Discord: Lifesign).

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// msSvgBlockMaxH caps a tall image's height in the chat.
const msSvgBlockMaxH = 480

type msSvgState struct {
	svg    *ui.SVG
	failed bool
	code   bool // the source shows instead of the image
}

var msSvgStates = map[*msgMdBlock]*msSvgState{}

// msIsSVGBlock reports whether a block of language lang holding code is an
// SVG image.
func msIsSVGBlock(lang, code string) bool {
	l := strings.ToLower(strings.TrimSpace(lang))
	return l == "svg" || ((l == "xml" || l == "html") && strings.HasPrefix(strings.TrimSpace(msStripProlog(code)), "<svg"))
}

// msStripProlog drops an XML declaration, doctype and leading comments.
func msStripProlog(s string) string {
	s = strings.TrimSpace(s)
	for {
		switch {
		case strings.HasPrefix(s, "<?"):
			i := strings.Index(s, "?>")
			if i < 0 {
				return s
			}
			s = strings.TrimSpace(s[i+2:])
		case strings.HasPrefix(s, "<!--"):
			i := strings.Index(s, "-->")
			if i < 0 {
				return s
			}
			s = strings.TrimSpace(s[i+3:])
		case strings.HasPrefix(s, "<!"):
			i := strings.Index(s, ">")
			if i < 0 {
				return s
			}
			s = strings.TrimSpace(s[i+1:])
		default:
			return s
		}
	}
}

// msSvgBlock renders lang's blocks: an SVG as its image, anything else as
// fallback (or the plain code block) does.
func (a *App) msSvgBlock(dark bool, fallback func(c *ui.Context, b *markdown.CodeBlockView)) func(c *ui.Context, b *markdown.CodeBlockView) {
	return func(c *ui.Context, b *markdown.CodeBlockView) {
		code := b.Code()
		if b.Open || !msIsSVGBlock(b.Language, code) {
			if fallback != nil {
				fallback(c, b)
			} else {
				a.codeBlock(c, b)
			}
			return
		}
		bs := mdBlockState("svg", code)
		st := msSvgStates[bs]
		if st == nil {
			st = &msSvgState{}
			if s, err := ui.ParseSVG([]byte(code)); err == nil {
				if w, h := s.Size(); w > 0 && h > 0 {
					st.svg = s
				}
			}
			st.failed = st.svg == nil
			msSvgStates[bs] = st
		}
		if st.failed {
			a.codeBlock(c, b)
			return
		}
		p := paletteLight
		if dark {
			p = paletteDark
		}
		if st.code { // the plain code block, with Preview beside its Copy
			ui.Column(c).AlignSelf(ui.Stretch).Children(func() {
				a.codeBlock(c, b)
				ui.Row(c).Absolute().Top(3.75).Right(3.25 + 19.5 + 3.25).Children(func() {
					if merToolBtn(c, p, msgIcImage, i18n.T("artifact.viewMode.preview", "Preview"), false) {
						st.code = false
					}
				})
			})
			return
		}
		box := ui.Column(c).AlignSelf(ui.Stretch).Background(p.Background).Border(1, p.Border).Radius(radiusXl).Clip()
		hover := box.Hovered()
		box.Children(func() {
			w, h := st.svg.Size()
			ui.Row(c).Padding(13).Justify(ui.Center).Children(func() {
				iw := w
				if h > msSvgBlockMaxH {
					iw = w * msSvgBlockMaxH / h
				}
				ui.Image(c, st.svg).Width(iw).Shrink(1).MinWidth(0).AspectRatio(w / h).Fit(ui.Contain)
			})
			bar := ui.Row(c).Absolute().Top(6.5).Right(6.5).Gap(1.625).Padding(1.625).AlignItems(ui.Center).
				Background(p.Background.Alpha(0.8)).Border(1, p.Border).Radius(radiusMd).BackdropBlur(2)
			if !hover {
				bar.Opacity(0)
			}
			bar.Children(func() {
				if merToolBtn(c, p, luCode, i18n.T("artifact.viewMode.code", "Code"), false) {
					st.code = true
				}
				copied := !bs.copiedAt.IsZero() && c.Now().Sub(bs.copiedAt) < 2*time.Second
				ci := luCopy
				if copied {
					ci = luCheck
				}
				if merToolBtn(c, p, ci, i18n.T("common.copy", "Copy"), false) {
					c.WriteClipboard(strings.TrimSuffix(code, "\n"))
					bs.copiedAt = c.Now()
					c.After(2 * time.Second)
				}
			})
		})
	}
}
