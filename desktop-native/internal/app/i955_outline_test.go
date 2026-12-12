package app

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// i955Doc is a long plan: sections of many paragraphs, so that the
// preview builds only the blocks near the view (lazy.go).
func i955Doc(sections, paras int) string {
	var b strings.Builder
	b.WriteString("# Plan\n\n")
	for i := 1; i <= sections; i++ {
		fmt.Fprintf(&b, "## Section %d\n\n", i)
		for j := range paras {
			fmt.Fprintf(&b, "Paragraph %d of section %d.\n\n", j, i)
		}
		if i == 2 {
			b.WriteString("### Detail\n\nMore.\n\n")
		}
	}
	return b.String()
}

func i955Preview(t *testing.T, doc string, w int) (*App, *artState, *ui.Tester) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	a := New()
	s := a.artS()
	s.files.view = artFileView{path: "docs/plan.md", kind: artKindText, content: &api.ArtFileContent{Content: doc}}
	tt := ui.NewTester(func(c *ui.Context) {
		p := theme.Light()
		if i955Dark {
			p = theme.Dark()
		}
		ui.Column(c).Background(p.Background).Grow(1).Children(func() {
			a.artMarkdownView(c, p, s)
		})
	}, w, 500)
	i955Settle(tt)
	return a, s, tt
}

// i955Dark draws the preview in the dark palette, for its screenshot.
var i955Dark bool

func i955Settle(tt *ui.Tester) {
	for range 12 {
		tt.Advance(30 * time.Millisecond)
		tt.Frame()
	}
}

// i955Head returns where the document draws heading text (left of the
// outline), and where the outline lists it.
func i955Head(tt *ui.Tester, text string, w float32) (doc, toc ui.Rect, inDoc, inToc bool) {
	for _, r := range tt.FindAll(text) {
		if r.X >= w-mdoWidth {
			toc, inToc = r, true
		} else {
			doc, inDoc = r, true
		}
	}
	return
}

// TestI955Outline: a long markdown file shows its outline beside it; a
// click on a heading, built or not yet, brings it to the top and marks it;
// scrolling moves the mark; a short file, or a narrow preview, has none
// (yetone/alma-releases#955).
func TestI955Outline(t *testing.T) {
	const w = 900
	_, s, tt := i955Preview(t, i955Doc(6, 40), w)
	o := &s.files.mdo
	if len(o.heads) != 8 {
		t.Fatalf("outline %+v", o.heads)
	}
	if !o.shown() {
		t.Fatal("no outline beside a long document")
	}
	if dir := os.Getenv("ALMA_I955_SHOTS"); dir != "" {
		for _, dark := range []bool{false, true} {
			i955Dark = dark
			tt.SetDark(dark)
			i955Settle(tt)
			var buf bytes.Buffer
			png.Encode(&buf, tt.Image())
			os.WriteFile(filepath.Join(dir, fmt.Sprintf("outline-%v.png", dark)), buf.Bytes(), 0o644)
		}
		i955Dark = false
		tt.SetDark(false)
	}
	if _, _, _, ok := i955Head(tt, "Section 6", w); !ok {
		t.Fatalf("the outline lists no Section 6: %q", tt.Texts())
	}
	if o.cur != o.heads[0].Block {
		t.Fatalf("current %d at the top, want the first heading", o.cur)
	}

	// Section 6 is far below: not built until asked for.
	if _, _, inDoc, _ := i955Head(tt, "Section 6", w); inDoc {
		t.Fatal("Section 6 built at the top: the document is not windowed, the test proves less")
	}
	for _, target := range []string{"Section 6", "Section 2", "Section 4"} {
		_, toc, _, _ := i955Head(tt, target, w)
		tt.ClickAt(toc.X+4, toc.Y+toc.H/2)
		i955Settle(tt)
		doc, _, inDoc, _ := i955Head(tt, target, w)
		if !inDoc || doc.Y < 0 || doc.Y > 40 {
			t.Fatalf("%s at %+v (shown %v) after its click, want at the top", target, doc, inDoc)
		}
		if got := o.cur; got != i955Block(o, target) {
			t.Fatalf("%s clicked, current %d, want %d", target, got, i955Block(o, target))
		}
		if s.files.md.Anchor != "" {
			t.Fatalf("anchor %q left set: the next file would scroll there", s.files.md.Anchor)
		}
	}

	// Reading on into section 5 marks it.
	for range 40 {
		tt.Wheel(300, 250, 0, 120)
		tt.Advance(30 * time.Millisecond)
		tt.Frame()
		if o.cur != i955Block(o, "Section 4") {
			break
		}
	}
	i955Settle(tt)
	if o.cur != i955Block(o, "Section 5") {
		t.Fatalf("current %d after scrolling into section 5, want %d", o.cur, i955Block(o, "Section 5"))
	}

	// The button hides it, and that is kept.
	o.choice = -1
	i955Settle(tt)
	if _, _, _, ok := i955Head(tt, "Section 1", w); ok {
		t.Fatal("outline still shown once hidden")
	}

	_, s2, tt2 := i955Preview(t, "# A\n\n## B\n\ntext\n\n## C\n\nend\n", w)
	if s2.files.mdo.shown() {
		t.Fatalf("a short file shows an outline: %q", tt2.Texts())
	}
	_, s3, _ := i955Preview(t, i955Doc(6, 40), 400)
	if s3.files.mdo.shown() {
		t.Fatal("a narrow preview shows an outline")
	}
}

func i955Block(o *mdoState, text string) int {
	for _, h := range o.heads {
		if h.Text == text {
			return h.Block
		}
	}
	return -1
}
