package parser

import (
	"strings"
	"testing"
)

// tableMathDocs are tables whose cells hold inline math, as a model
// writes them: a reply streamed into the document must end as the same
// table the whole text parses to.
var tableMathDocs = []string{
	"前五项如下：\n\n| n | 序列 | 和 |\n|---|---|---|\n| 1 | $1,1,1,1,1,1$ | $6$ |\n| 2 | $1,2,1,2,1,2$ | $9$ |\n\n所以和是 $15$。\n",
	"前五项如下：\n| n | 序列 | 和 |\n| :-: | :-- | --: |\n| 1 | $1,1,1,1,1,1$ | $6$ |\n| 2 | $a_1 = 1$ | $\\sum a_i$ |\n",
	"| 序列 | 说明 |\n|------|------|\n| $1,1,1,1,1,1$ | 全是 1 |\n| $1,2,3$ | 递增 |\n",
	"Some $x$ text\n\n| $a$ | $b$ |\n| --- | --- |\n| $1,1$ | $2$ |\n",
}

func countKind(d *Document, k Kind) int {
	n := 0
	for i := 0; i < d.Len(); i++ {
		if d.Block(i).Kind == k {
			n++
		}
	}
	return n
}

func TestTableMathStreamed(t *testing.T) {
	ext := Default | ExtDollarMath
	for _, src := range tableMathDocs {
		whole := New(ext)
		whole.Set(src)
		if countKind(whole, Table) != 1 || !strings.Contains(whole.HTML(), `<span class="math inline">`) {
			t.Fatalf("%q: %d tables parsed whole, want 1:\n%s", src, countKind(whole, Table), whole.HTML())
		}
		want := whole.HTML()
		for size := 1; size <= 9; size++ {
			for _, viaSet := range []bool{false, true} {
				d := New(ext)
				d.SetStreaming(true)
				shown := ""
				for i := 0; i < len(src); i += size {
					j := min(i+size, len(src))
					if viaSet {
						shown = src[:j]
						d.Set(shown)
					} else {
						d.Append(src[i:j])
					}
					_ = d.HTML() // a frame reads it as it streams
				}
				if got := d.HTML(); got != want && strings.Count(got, "<table>") != 1 {
					t.Errorf("%q streamed in %d-byte chunks (Set %v), still streaming: no table:\n%s", src, size, viaSet, got)
				}
				d.SetStreaming(false)
				if got := d.HTML(); got != want {
					t.Errorf("%q streamed in %d-byte chunks (Set %v):\n got %s\nwant %s", src, size, viaSet, got, want)
				}
			}
		}
	}
}

// A single $ before a digit opens math when a dollar closes it before
// the next, as remark-math reads $1,1,1$; money stays text, also while
// it is being written.
func TestDollarMathDigits(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"$1,1,1,1,1,1$", `<p><span class="math inline">1,1,1,1,1,1</span></p>`},
		{"和是 $15$。", `<p>和是 <span class="math inline">15</span>。</p>`},
		{"| a |\n| - |\n| $1,1$ |", `<span class="math inline">1,1</span>`},
		{"costs $5 and $10 today", "<p>costs $5 and $10 today</p>"},
		{"from $5 to $x$", `<p>from $5 to <span class="math inline">x</span></p>`},
		{"$5/$10", "<p>$5/$10</p>"},
		{"$5-$10", "<p>$5-$10</p>"},
	} {
		d := New(Default | ExtDollarMath)
		d.Set(c.src)
		if got := d.HTML(); !strings.Contains(got, c.want) {
			t.Errorf("%q: got %s, want %s", c.src, got, c.want)
		}
	}
	d := New(Default | ExtDollarMath)
	d.SetStreaming(true)
	d.Set("it costs $5 and")
	if got := d.HTML(); strings.Contains(got, "math") {
		t.Errorf("money being written shows as math: %s", got)
	}
}
