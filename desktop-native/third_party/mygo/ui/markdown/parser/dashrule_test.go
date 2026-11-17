package parser

import (
	"slices"
	"strings"
	"testing"
)

// kinds lists the top-level blocks of src, a heading with its level.
func kinds(ext Extensions, src string) string {
	d := New(ext)
	d.Set(src)
	var out []string
	for j := 1; j < d.Len(); j++ {
		b := d.Block(j)
		if b.Parent != 0 {
			continue
		}
		switch b.Kind {
		case Paragraph:
			out = append(out, "p")
		case Heading:
			out = append(out, "h"+string(rune('0'+b.Level)))
		case ThematicBreak:
			out = append(out, "hr")
		case List:
			out = append(out, "list")
		default:
			out = append(out, "?")
		}
	}
	return strings.Join(out, " ")
}

func TestDashRules(t *testing.T) {
	rules := Default | ExtDashRules
	for _, c := range []struct{ src, plain, rules string }{
		{"text\n---\nmore", "h2 p", "p hr p"},
		{"text  \n---\nmore", "h2 p", "p hr p"},
		{"text\n-----   \nmore", "h2 p", "p hr p"},
		{"text\n   ---", "h2", "p hr"},
		{"text\nline two\n---", "h2", "p hr"},
		// Short of a rule, or of =, the line underlines as before.
		{"text\n--", "h2", "h2"},
		{"text\n===", "h1", "h1"},
		// Already rules in CommonMark.
		{"text\n***\nmore", "p hr p", "p hr p"},
		{"text\n- - -\nmore", "p hr p", "p hr p"},
		{"text\n\n---", "p hr", "p hr"},
		{"---\ntext", "hr p", "hr p"},
		{"- item\n\n---", "list hr", "list hr"},
	} {
		if got := kinds(Default, c.src); got != c.plain {
			t.Errorf("Default: %q reads %q, want %q", c.src, got, c.plain)
		}
		if got := kinds(rules, c.src); got != c.rules {
			t.Errorf("ExtDashRules: %q reads %q, want %q", c.src, got, c.rules)
		}
	}
	// In a quote, the rule stays in it.
	d := New(rules)
	d.Set("> text\n> ---")
	var got []Kind
	for j := 1; j < d.Len(); j++ {
		got = append(got, d.Block(j).Kind)
	}
	if want := []Kind{Quote, Paragraph, ThematicBreak}; !slices.Equal(got, want) {
		t.Errorf("quoted rule reads %v, want %v", got, want)
	}
}
