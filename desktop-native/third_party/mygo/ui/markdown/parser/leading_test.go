package parser

import (
	"strings"
	"testing"
)

// shown is the text the paragraphs and headings of src show, a line
// ending for each break, the blocks one to a line.
func shown(ext Extensions, src string) string {
	d := New(ext)
	d.Set(src)
	var lines []string
	for j := 1; j < d.Len(); j++ {
		if k := d.Block(j).Kind; k != Paragraph && k != Heading {
			continue
		}
		var sb strings.Builder
		for _, in := range d.Inlines(j) {
			switch in.Kind {
			case Text, Code:
				sb.WriteString(in.Text)
			case SoftBreak, LineBreak:
				sb.WriteByte('\n')
			}
		}
		lines = append(lines, sb.String())
	}
	return strings.Join(lines, "\n")
}

func TestLeadingWhitespace(t *testing.T) {
	keep := Default | ExtLeadingWhitespace
	outline := "Plan\n   Step one\n   Step two\n        Detail a\n        Detail b"
	for _, c := range []struct{ src, want string }{
		{outline, outline},
		{strings.ReplaceAll(outline, "\n", "\r\n"), outline},
		{"   First line\nnext\n\n  New paragraph", "   First line\nnext\n  New paragraph"},
		{"Plan\n\tTabbed\n \t Mixed", "Plan\n    Tabbed\n     Mixed"},
		{"Plan  \n   After a hard break\\\n   and an escaped one", "Plan\n   After a hard break\n   and an escaped one"},
		// In a container, only the whitespace past its own indentation.
		{"- item\n  continued", "item\ncontinued"},
		{"- item\n    more", "item\n  more"},
		{"- item\n continued", "item\ncontinued"},
		{"- item\ncontinued", "item\ncontinued"},
		{"1. one\n      two", "one\n   two"},
		{"- item\n\tsplit tab", "item\n  split tab"},
		{"- [ ] task\n      under the task", "task\n    under the task"},
		{"> a\n>    b", "a\n   b"},
		{">    first", "   first"},
		{"> a\n   lazy", "a\nlazy"},
		{"> - item\n>     more", "item\n  more"},
		// Formatting after the indentation reads as without it.
		{"Plan\n   **bold** `code` [link](https://example.com)", "Plan\n   bold code link"},
		// Headings keep CommonMark's reading.
		{"  Title\n===", "Title"},
	} {
		if got := shown(keep, c.src); got != c.want {
			t.Errorf("%q shows %q, want %q", c.src, got, c.want)
		}
	}
	if got := shown(Default, outline); got != "Plan\nStep one\nStep two\nDetail a\nDetail b" {
		t.Errorf("without the extension, %q shows %q", outline, got)
	}
}

func TestLeadingWhitespaceKeepsBlocks(t *testing.T) {
	keep := Default | ExtLeadingWhitespace
	kinds := func(src string) (out []Kind) {
		d := New(keep)
		d.Set(src)
		for j := 1; j < d.Len(); j++ {
			out = append(out, d.Block(j).Kind)
		}
		return out
	}
	// Indented code after a blank line is still code.
	if k := kinds("Plan\n\n    code\n      deeper"); len(k) != 2 || k[0] != Paragraph || k[1] != CodeBlock {
		t.Fatalf("indented code reads as %v", k)
	}
	if k := kinds("```\n   code\n```"); len(k) != 1 || k[0] != CodeBlock {
		t.Fatalf("fenced code reads as %v", k)
	}
	// An indented table is a table.
	d := New(keep)
	d.Set("  a | b\n  --|--\n  1 | 2\n")
	if d.Len() < 2 || d.Block(1).Kind != Table || len(d.Block(1).Align) != 2 {
		t.Fatalf("indented table reads as %v", d.Block(1).Kind)
	}
	// An indented link reference definition defines.
	d = New(keep)
	d.Set("  [x]: https://example.com\n\nsee [x]\n")
	found := false
	for j := 1; j < d.Len(); j++ {
		if d.Block(j).Kind != Paragraph {
			continue
		}
		for _, in := range d.Inlines(j) {
			if in.Kind == Link && in.Dest == "https://example.com" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("an indented definition no link uses")
	}
	if got := shown(keep, "  [x]: https://example.com\n\nsee [x]\n"); got != "see x" {
		t.Fatalf("definition and its use show %q", got)
	}
}
