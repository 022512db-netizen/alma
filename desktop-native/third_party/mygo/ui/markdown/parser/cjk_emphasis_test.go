package parser

import (
	"strings"
	"testing"
)

func strongs(src string) (n int, text string) {
	d := New(Default)
	d.Set(src)
	for j := 1; j < d.Len(); j++ {
		if d.Block(j).Kind != Paragraph {
			continue
		}
		for _, in := range d.Inlines(j) {
			if in.Kind == Strong {
				n++
			}
		}
		text += PlainText(d.Inlines(j))
	}
	return
}

// Chinese puts no space around bold: a run whose inside edge is
// punctuation and whose outside neighbour is a letter is still bold
// (CommonMark left the asterisks in).
func TestCJKStrong(t *testing.T) {
	for _, c := range []struct {
		src  string
		want int
	}{
		{"**完整测试套件：**我的这一轮还在 mac1 上排队", 1},
		{"**Windows 实机：**ssh 到 windows-pc 一连就被重置", 1},
		{"这是**“引用”**的内容", 1},
		{"见**（注一）**和**下注。**这是", 2},
		{"**下注。**这是**另一句。**然后", 2},
		{"中文**粗体**中文", 1},
		{"**English:** stays bold", 1},
		{"a**b:**c stays literal in Latin text", 0},
		{"5 * 3 * 2", 0},
		{"中文 ** 不是粗体 ** 中文", 0},
	} {
		n, text := strongs(c.src)
		if n != c.want {
			t.Errorf("%q: %d strong, want %d (text %q)", c.src, n, c.want, text)
		}
		if c.want > 0 && strings.Contains(text, "**") {
			t.Errorf("%q: asterisks left in %q", c.src, text)
		}
	}
}

// Underscores keep CommonMark's rule: snake_case in CJK text stays text.
func TestCJKUnderscoreUnchanged(t *testing.T) {
	d := New(Default)
	d.Set("变量名是 foo_bar_baz，不是强调")
	for _, in := range d.Inlines(1) {
		if in.Kind == Emphasis || in.Kind == Strong {
			t.Fatalf("underscore emphasis in %q", PlainText(d.Inlines(1)))
		}
	}
}
