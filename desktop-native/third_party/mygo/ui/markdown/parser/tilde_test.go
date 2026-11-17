package parser

import "testing"

func strikes(ext Extensions, src string) int {
	d := New(ext)
	d.Set(src)
	n := 0
	for j := 1; j < d.Len(); j++ {
		if d.Block(j).Kind != Paragraph {
			continue
		}
		for _, in := range d.Inlines(j) {
			if in.Kind == Strikethrough {
				n++
			}
		}
	}
	return n
}

func TestDoubleTildeStrike(t *testing.T) {
	two := Default | ExtDoubleTildeStrike
	for _, c := range []struct {
		src          string
		plain, twoOn int
	}{
		{"Install the skill as ~/folder-a/skills/x, then follow the guide (~/folder-a/guide.md).", 1, 0},
		{"~~gone~~ stays", 1, 1},
		{"~one~ and ~~two~~", 2, 1},
		{"~~~x~~~", 0, 0},
	} {
		if got := strikes(Default, c.src); got != c.plain {
			t.Errorf("Default %q: %d strikes, want %d", c.src, got, c.plain)
		}
		if got := strikes(two, c.src); got != c.twoOn {
			t.Errorf("DoubleTilde %q: %d strikes, want %d", c.src, got, c.twoOn)
		}
	}
	d := New(two)
	d.Set("as ~/a/x, then read (~/a/guide.md).")
	if got := PlainText(d.Inlines(1)); got != "as ~/a/x, then read (~/a/guide.md)." {
		t.Errorf("text %q", got)
	}
}
