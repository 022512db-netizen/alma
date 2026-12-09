package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Outputs open in full in the panel: documents, text and pictures; a page
// goes to the dock's browser, or shows as its source with no browser here;
// code, PDFs and archives stay with the editor (Discord: xiaoyumuxi).
func TestOutViewOpen(t *testing.T) {
	dir := t.TempDir()
	md := filepath.Join(dir, "report.md")
	if err := os.WriteFile(md, []byte("# Report\n\nbody"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &App{}
	cases := []struct {
		name string
		kind int
	}{
		{"report.md", outViewMarkdown}, {"NOTES.MARKDOWN", outViewMarkdown}, {"a.txt", outViewText},
		{"data.csv", outViewText}, {"shot.png", outViewImage}, {"p.JPEG", outViewImage},
		{"index.html", outViewText}, // no browser in a bare App: the page's source
		{"main.go", outViewNone}, {"spec.pdf", outViewNone}, {"out.zip", outViewNone},
	}
	for _, tc := range cases {
		var st outPanelSt
		ok := a.outViewOpen(&st, outFile{abs: filepath.Join(dir, tc.name), line: 3})
		if ok != (tc.kind != outViewNone) {
			t.Fatalf("%s: opened %v", tc.name, ok)
		}
		if ok && (st.viewKind != tc.kind || st.view == "" || st.viewLine != 3) {
			t.Fatalf("%s: kind %d view %q line %d", tc.name, st.viewKind, st.view, st.viewLine)
		}
	}
	var st outPanelSt
	if a.outViewOpen(&st, outFile{path: "remote.md"}) || st.view != "" {
		t.Fatal("a file not on this computer opened")
	}
	if !outHasAbs([]outFile{{abs: md}}, md) || outHasAbs(nil, md) {
		t.Fatal("outHasAbs")
	}
}

// The card's Preview opens the document in the panel, rendered; Back
// returns to the list.
func TestOutViewerInPanel(t *testing.T) {
	dir := t.TempDir()
	md := filepath.Join(dir, "handoff.md")
	if err := os.WriteFile(md, []byte("# Handoff notes\n\nThe **launch** checklist:\n\n- ship the build\n- reply to users\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := New()
	t.Cleanup(a.Close)
	p := theme.Light()
	st := &outPanelSt{}
	files := []outFile{{path: md, abs: md, rel: "handoff.md", at: time.Now(), content: "# Handoff notes"}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(300).Height(640).Children(func() {
			a.outPanel(c, p, st, files, nil, outOps{reveal: func(outFile) {}})
		})
	}, 300, 640)
	frames := func() {
		for range 30 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	artThumbShot(t, tt, "out-view-card")
	if err := tt.Click("Preview"); err != nil {
		t.Fatalf("no Preview on the card: %v (%s)", err, strings.Join(tt.Texts(), " | "))
	}
	frames()
	if st.view != md || st.viewKind != outViewMarkdown {
		t.Fatalf("view %q kind %d", st.view, st.viewKind)
	}
	frames()
	texts := strings.Join(tt.Texts(), " | ")
	if !tt.HasText("reply to users") || strings.Contains(texts, "# Handoff") {
		t.Fatalf("not rendered in the panel: %s", texts)
	}
	artThumbShot(t, tt, "out-view-md")
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	frames()
	if st.view != "" || !tt.HasText("Outputs") {
		t.Fatalf("Back did not return to the list: %s", strings.Join(tt.Texts(), " | "))
	}
}
