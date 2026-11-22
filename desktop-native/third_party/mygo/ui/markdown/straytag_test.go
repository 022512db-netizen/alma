package markdown

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A reply that closes a tag it never opened draws, rather than crashing
// the app (Discord: nb5p — "hello\n</summary>").
func TestStrayClosingTagsDraw(t *testing.T) {
	for _, src := range []string{
		"hello\n</summary>",
		"hello\n</summary>\n",
		"</summary>",
		"hello\n</details>",
		"</details>",
		"hello\n</summary>\n</details>",
		"<summary>x",
		"hello\n<details>",
		"<details>\n</summary>",
		"</b>",
		"hello\n</div>",
	} {
		t.Run(src, func(t *testing.T) {
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Width(500).Children(func() { View(c, src, nil) })
			}, 500, 300)
			for range 3 {
				tt.Frame()
			}
			if strings.HasPrefix(src, "hello") && !tt.HasText("hello") {
				t.Errorf("hello not shown; texts %q", tt.Texts())
			}
			for _, s := range tt.Texts() {
				if strings.Contains(s, "</") {
					t.Errorf("tag shows as text: %q", s)
				}
			}
		})
	}
	for _, src := range []string{"</summary>", "<summary></summary>", "</b>", "<b></b>"} {
		if hb := parseHTMLBlock(src, nil); len(hb.segs) != 0 {
			t.Errorf("%q: segs %q, want none", src, hb.segs)
		}
	}
	if hb := parseHTMLBlock("<summary>More</summary>", nil); len(hb.segs) != 1 || hb.segs[0].md != "<b>More</b>" {
		t.Errorf("summary with text: segs %q", hb.segs)
	}
}
