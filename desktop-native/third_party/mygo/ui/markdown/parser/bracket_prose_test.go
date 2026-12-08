package parser

import (
	"strings"
	"testing"
)

// Escaped brackets around prose are brackets, as CommonMark reads them,
// not TeX: Codex writes its memory citations so, and they showed as math
// italic with the spaces gone (X: @Tomyu_2034). TeX in them stays math.
func TestEscapedBracketProse(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`MEMORY.md:40-47|note=\[Causal probes and preservation requirements\]`,
			"<p>MEMORY.md:40-47|note=[Causal probes and preservation requirements]</p>"},
		{`MEMORY.md:48-51|note=\[Storage and delivery constraints\]`,
			"<p>MEMORY.md:48-51|note=[Storage and delivery constraints]</p>"},
		{"MEMORY.md:40-47|note=\\[Causal probes and preservation requirements\\]\nMEMORY.md:48-51|note=\\[Storage and delivery constraints\\]",
			"<p>MEMORY.md:40-47|note=[Causal probes and preservation requirements]\nMEMORY.md:48-51|note=[Storage and delivery constraints]</p>"},
		{`\[Storage and delivery constraints\]`, "<p>[Storage and delivery constraints]</p>"},
		{`see \(an aside in parens\) here`, "<p>see (an aside in parens) here</p>"},
		{`\[TODO\]`, "<p>[TODO]</p>"},
		{`备注 \[因果探针与保存要求\]`, "<p>备注 [因果探针与保存要求]</p>"},
		{`\[因果探针\]`, "<p>[因果探针]</p>"},
		{`\[メモリの制約\]`, "<p>[メモリの制約]</p>"},
		{`\[Причины и требования\]`, "<p>[Причины и требования]</p>"},
	} {
		d := New(Default)
		d.Set(c.src)
		got := d.HTML()
		if strings.Contains(got, "math") || !strings.Contains(got, c.want) {
			t.Errorf("%q: got %s, want %s", c.src, got, c.want)
		}
	}
	for _, c := range []struct{ src, want string }{
		{`\(x\)`, `<span class="math inline">x</span>`},
		{`a \(\alpha\) b`, `<span class="math inline">\alpha</span>`},
		{`\(dx dy\)`, `<span class="math inline">dx dy</span>`},
		{`\(sin x\)`, `<span class="math inline">sin x</span>`},
		{`\(O(n log n)\)`, `<span class="math inline">O(n log n)</span>`},
		{`so \[x^2 + y^2\] holds`, `<span class="math display">x^2 + y^2</span>`},
		{`\[ a = b \]`, `class="math display"`},
		{`\[x^2 + y^2\]`, `class="math display"`},
		{"\\[\nx^2 + y^2\n\\]", `class="math display"`},
		{`\[\text{Storage and delivery}\]`, `class="math display"`},
		{`\[速度 = 距离 / 时间\]`, `class="math display"`},
		{`$$x$$`, `class="math display"`},
	} {
		d := New(Default)
		d.Set(c.src)
		if got := d.HTML(); !strings.Contains(got, c.want) {
			t.Errorf("%q: got %s, want %s", c.src, got, c.want)
		}
	}
}

// Streamed, the citations end as the whole text parses.
func TestEscapedBracketProseStreamed(t *testing.T) {
	src := "Notes:\n\nMEMORY.md:40-47|note=\\[Causal probes and preservation requirements\\]\nMEMORY.md:48-51|note=\\[Storage and delivery constraints\\]\n\n\\[Storage and delivery constraints\\]\n\nand \\[x^2\\] too.\n"
	whole := New(Default)
	whole.Set(src)
	want := whole.HTML()
	for size := 1; size <= 7; size++ {
		d := New(Default)
		d.SetStreaming(true)
		for i := 0; i < len(src); i += size {
			d.Append(src[i:min(i+size, len(src))])
			_ = d.HTML()
		}
		d.SetStreaming(false)
		if got := d.HTML(); got != want {
			t.Errorf("streamed in %d-byte chunks:\n got %s\nwant %s", size, got, want)
		}
	}
}
