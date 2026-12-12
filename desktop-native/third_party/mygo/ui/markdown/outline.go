package markdown

import "github.com/egoist/mygo/ui/markdown/parser"

// OutlineHeading is a heading of a document's top level, for an outline
// beside it (alma patch: a file preview's table of contents).
type OutlineHeading struct {
	// Block is the heading's block in the document, as Around is given it.
	Block int
	// Level is 1 to 6.
	Level int
	// Text is the heading as it reads; Slug is the Anchor that reaches it,
	// numbered as a repeated heading's is.
	Text, Slug string
}

// Outline returns the headings of d's top level, in order. Headings
// within quotes and lists are left out but still number the slugs.
func Outline(d *parser.Document) []OutlineHeading {
	top := map[int]bool{}
	for j := 1; j < d.Block(0).Next; j = d.Block(j).Next {
		top[j] = true
	}
	var out []OutlineHeading
	seen := map[string]int{}
	for i := 1; i < d.Len(); i++ {
		b := d.Block(i)
		if b.Kind != parser.Heading {
			continue
		}
		text := parser.PlainText(d.Inlines(i))
		slug := uniqueSlug(seen, Slug(text))
		if top[i] {
			out = append(out, OutlineHeading{Block: i, Level: b.Level, Text: text, Slug: slug})
		}
	}
	return out
}
