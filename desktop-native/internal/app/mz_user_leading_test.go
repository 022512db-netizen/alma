package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/markdown/parser"
)

// A sent message shows the spaces typed at the start of its lines (after
// T3Code #38079); replies keep CommonMark's reading.
func TestUserBubbleKeepsLeadingSpaces(t *testing.T) {
	shown := func(ext parser.Extensions, text string) string {
		d := parser.New(ext)
		d.Set(mzBreaks(mzTrimBlank(text)))
		var lines []string
		for j := 1; j < d.Len(); j++ {
			if d.Block(j).Kind != parser.Paragraph {
				continue
			}
			var sb strings.Builder
			for _, in := range d.Inlines(j) {
				switch in.Kind {
				case parser.Text, parser.Code:
					sb.WriteString(in.Text)
				case parser.SoftBreak, parser.LineBreak:
					sb.WriteByte('\n')
				}
			}
			lines = append(lines, sb.String())
		}
		return strings.Join(lines, "\n")
	}
	user := mzUserExtensions(parser.Default | parser.ExtDollarMath)
	outline := "Plan\n   Step one\n   Step two\n        Detail a\n        Detail b"
	if got := shown(user, outline); got != outline {
		t.Fatalf("user bubble shows %q, want %q", got, outline)
	}
	if got := shown(user, "\n\n   First line\nnext  \n"); got != "   First line\nnext" {
		t.Fatalf("first line shows %q", got)
	}
	// A first line indented as code reads as text, as before.
	if got := shown(user, "    code-like\n  next"); got != "code-like\n  next" {
		t.Fatalf("code-wide first line shows %q", got)
	}
	if got := shown(parser.Default, outline); got != "Plan\nStep one\nStep two\nDetail a\nDetail b" {
		t.Fatalf("a reply shows %q", got)
	}
	if ext := mzUserExtensions(0); ext&parser.Default != parser.Default || ext&parser.ExtLeadingWhitespace == 0 {
		t.Fatalf("mzUserExtensions(0) = %b", ext)
	}
}
