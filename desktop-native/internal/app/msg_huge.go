package app

// A message body of megabytes (a pasted log, a dumped file) is laid out
// as one paragraph after another by the text system, every line of it,
// and a long paragraph's line breaking grows faster than its length:
// 4.5 MB took the first frame minutes and every frame after it a third of
// a second (GitHub #392). The chat shows such a body's first msgRenderCap
// bytes, with a note under it and the whole text a click away as a file.

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// msgRenderCap is the most of one text the chat lays out.
const msgRenderCap = 64 << 10

// msgCapText returns the start of s the chat lays out, and whether that is
// less than s: s itself up to msgRenderCap bytes, else its first
// msgRenderCap bytes cut after a line when one ends in the second half of
// them, and never inside a character.
func msgCapText(s string) (string, bool) {
	if len(s) <= msgRenderCap {
		return s, false
	}
	cut := msgRenderCap
	if i := strings.LastIndexByte(s[:cut], '\n'); i >= cut/2 {
		cut = i + 1
	}
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

// msgHugeNote is the line under a cut text: how much of it shows, and
// Open full text, which writes it to a file and opens that in the
// system's app for it.
func (a *App) msgHugeNote(c *ui.Context, p *theme.Palette, fg ui.Color, key, shown, full string) {
	ui.Row(c.Key("huge:"+key)).Margin(6.5, 0, 0, 0).Gap(9.75).AlignItems(ui.Center).Wrap().Children(func() {
		ui.Text(c, i18n.T("chat.longMessage", "This message is long; showing the first {{shown}} of {{total}}.",
			"shown", w1FormatBytes(int64(len(shown))), "total", w1FormatBytes(int64(len(full))))).
			FontSize(textXs).LineHeight(lhXs).TextColor(fg)
		b := ui.Text(c, i18n.T("chat.openFullText", "Open full text")).FontSize(textXs).LineHeight(lhXs).
			FontWeight(500).TextColor(p.Primary).Underline().Cursor(ui.CursorPointer)
		// In the link colour, underlined: muted like the note beside it,
		// it read as more of the note and went unfound (Discord: Taichi94).
		if b.Hovered() {
			b.TextColor(p.Primary.Alpha(.8))
		}
		if b.Clicked() {
			go func() {
				path, err := msgWriteFullText(key, full)
				a.update(func() {
					if err != nil {
						a.showError(err.Error())
						return
					}
					_ = mygo.Shell.OpenPath(path)
				})
			}()
		}
	})
}

// msgWriteFullText writes text to a file of its own under the temporary
// directory, named for key, and returns its path.
func msgWriteFullText(key, text string) (string, error) {
	dir := filepath.Join(os.TempDir(), "alma-messages")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return r
		}
		return '-'
	}, key)
	path := filepath.Join(dir, name+".md")
	return path, os.WriteFile(path, []byte(text), 0o600)
}
