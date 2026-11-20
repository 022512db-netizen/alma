package app

import (
	"bytes"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// An update several versions ahead lists every version's notes under its
// version (Discord: tangcuyu); a single version's notes keep no heading,
// the dialog names the version already.
func TestUpdNotesShowVersionHeadingsWhenSeveral(t *testing.T) {
	p := theme.Light()
	render := func(notes string) *ui.Tester {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Width(364).Padding(16).Background(p.Background).Children(func() { cvUpdNotes(c, p, notes) })
		}, 400, 400)
		tt.Frame()
		return tt
	}
	tt := render("## 0.4.880\n\n### Bug Fixes\n- Fixed the theme editor.\n\n## 0.4.879\n\n### Features\n- Added New Project to Move to project.")
	for _, s := range []string{"0.4.880", "0.4.879", "Fixed the theme editor.", "Added New Project to Move to project."} {
		if _, ok := tt.Find(s); !ok {
			t.Fatalf("no %q in %q", s, tt.Texts())
		}
	}
	a, _ := tt.Find("0.4.880")
	b, _ := tt.Find("0.4.879")
	if !(a.Y < b.Y) {
		t.Fatalf("newest first: %v %v", a, b)
	}
	if dir := os.Getenv("ALMA_SHOTS"); dir != "" {
		var buf bytes.Buffer
		_ = png.Encode(&buf, tt.Image())
		_ = os.WriteFile(dir+"/upd-notes-versions.png", buf.Bytes(), 0o644)
	}
	one := render("## 0.4.880\n\n- Fixed the theme editor.")
	if _, ok := one.Find("0.4.880"); ok {
		t.Fatalf("a single version's notes show its heading: %q", one.Texts())
	}
}
