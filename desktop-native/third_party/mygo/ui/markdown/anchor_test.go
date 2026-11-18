package markdown

import (
	"testing"

	"github.com/egoist/mygo/ui/markdown/parser"
)

// A link to a repeated heading reaches it as GitHub numbers it (after
// T3Code d6419d92a), at every streamed prefix that holds it.
func TestHeadingNamedRepeated(t *testing.T) {
	src := "# Setup\n\ntext\n\n## Setup\n\n### Setup-1\n\n## Setup\n\n[second](#setup-1)"
	st := newState()
	st.doc = parser.New(parser.Default)
	st.doc.Set(src)
	var heads []int
	for i := 1; i < st.doc.Len(); i++ {
		if st.doc.Block(i).Kind == parser.Heading {
			heads = append(heads, i)
		}
	}
	// github-slugger: setup, setup-1, then "setup-1" is taken, so the
	// third heading's own slug becomes setup-1-1; the last is setup-2.
	for name, want := range map[string]int{
		"setup":     heads[0],
		"setup-1":   heads[1],
		"Setup-1":   heads[1],
		"setup-1-1": heads[2],
		"setup-2":   heads[3],
		"setup-3":   -1,
	} {
		if got := st.headingNamed(name); got != want {
			t.Errorf("headingNamed(%q) = %d, want %d", name, got, want)
		}
	}
	// While the reply streams, the second Setup is reachable as soon as
	// it has come in.
	for end := 0; end <= len(src); end++ {
		st := newState()
		st.doc = parser.New(parser.Default)
		st.doc.Set(src[:end])
		got := st.headingNamed("setup-1")
		if end >= len("# Setup\n\ntext\n\n## Setup") {
			if got < 0 {
				t.Fatalf("prefix %q: #setup-1 not found", src[:end])
			}
		} else if got >= 0 {
			t.Fatalf("prefix %q: #setup-1 found too early", src[:end])
		}
	}
}

// A link whose anchor is percent-encoded, as a CJK heading's often is,
// reaches the heading.
func TestHeadingNamedEncoded(t *testing.T) {
	st := newState()
	st.doc = parser.New(parser.Default)
	st.doc.Set("# 简介\n\ntext\n\n## 安装 步骤\n\nmore")
	want := st.headingNamed("安装-步骤")
	if want < 0 {
		t.Fatal("no plain match")
	}
	if got := st.headingNamed("%E5%AE%89%E8%A3%85-%E6%AD%A5%E9%AA%A4"); got != want {
		t.Fatalf("encoded = %d, want %d", got, want)
	}
}
