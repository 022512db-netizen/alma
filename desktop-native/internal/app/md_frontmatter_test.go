package app

import (
	"bytes"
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

const mdSkillDoc = "---\nname: pdf-tools\ndescription: \"Fill, merge and split PDFs | use when a *.pdf is attached\"\n---\n\n# PDF tools\n\nBody text.\n"

func TestMdFrontmatterMarkdown(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"table", mdSkillDoc,
			"| name | description |\n| --- | --- |\n| pdf\\-tools | Fill, merge and split PDFs \\| use when a \\*\\.pdf is attached |\n\n# PDF tools\n\nBody text.\n"},
		{"crlf", strings.ReplaceAll(mdSkillDoc, "\n", "\r\n"),
			"| name | description |\n| --- | --- |\n| pdf\\-tools | Fill, merge and split PDFs \\| use when a \\*\\.pdf is attached |\n\n# PDF tools\r\n\r\nBody text.\r\n"},
		{"nested falls back to yaml", "---\nname: x\ntags:\n  - a\n  - b\n---\nHi\n",
			"```yaml\nname: x\ntags:\n  - a\n  - b\n```\n\nHi\n"},
		{"block scalar falls back to yaml", "---\ndescription: >\n  long\n---\nHi\n",
			"```yaml\ndescription: >\n  long\n```\n\nHi\n"},
		{"empty front matter dropped", "---\n---\nHi\n", "Hi\n"},
		{"only front matter", "---\nname: a\n---", "| name |\n| --- |\n| a |\n\n"},
		{"no front matter", "# Title\n\n---\nname: x\n---\n", "# Title\n\n---\nname: x\n---\n"},
		{"leading rule, not metadata", "---\n\nSome prose\n\n---\nMore\n", "---\n\nSome prose\n\n---\nMore\n"},
		{"unclosed", "---\nname: x\nno end\n", "---\nname: x\nno end\n"},
		{"dashes not alone", "----\nname: x\n---\n", "----\nname: x\n---\n"},
	}
	for _, c := range cases {
		if got := mdFrontmatterMarkdown(c.in); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// TestMdFrontmatterPreview draws a SKILL.md in the Files preview: its
// front matter is a table of name and description, not a rule and a
// setext heading (Discord: Lifesign). With $ALMA_MD_FM_SHOTS set it also
// writes the preview there, light and dark.
func TestMdFrontmatterPreview(t *testing.T) {
	dir := os.Getenv("ALMA_MD_FM_SHOTS")
	for _, dark := range []bool{false, true} {
		a := New()
		s := a.artS()
		s.files.view = artFileView{path: "skills/pdf-tools/SKILL.md", kind: artKindText,
			content: &api.ArtFileContent{Content: mdSkillDoc}}
		p := theme.Light()
		if dark {
			p = theme.Dark()
		}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Background(p.Background).Grow(1).Children(func() {
				a.artMarkdownView(c, p, s)
			})
		}, 520, 300)
		tt.SetScale(2)
		tt.SetDark(dark)
		for range 20 {
			tt.Advance(30 * time.Millisecond)
			tt.Frame()
		}
		texts := strings.Join(tt.Texts(), "\n")
		for _, want := range []string{"name", "description", "pdf-tools", "Fill, merge and split PDFs | use when a *.pdf is attached", "PDF tools"} {
			if !strings.Contains(texts, want) {
				t.Errorf("dark=%v: no %q in %q", dark, want, texts)
			}
		}
		for _, bad := range []string{"---", "name: pdf-tools"} {
			if strings.Contains(texts, bad) {
				t.Errorf("dark=%v: raw front matter %q drawn: %q", dark, bad, texts)
			}
		}
		if dir == "" {
			continue
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "md-frontmatter-"+map[bool]string{false: "light", true: "dark"}[dark]+".png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
