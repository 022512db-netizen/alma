package app

import (
	"bytes"
	"image/png"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The update dialog's What's New is markdown: 0.4.2937's notes carry
// before/after tables, numbered bold leads and section headings, which
// showed as "| Sandboxed server, ~485 terminals … | Before | After | | |
// --- |" runs of text.
func TestUpdNotesRenderMarkdownTables(t *testing.T) {
	src, err := os.ReadFile("testdata/relnotes_0.4.2937.md")
	if err != nil {
		t.Fatal(err)
	}
	notes := cvReleaseNotes("## 0.4.2938\n\n- Fixed the projects list.\n\n## 0.4.2937\n\n" + string(src))
	for _, dark := range []bool{false, true} {
		p := theme.Light()
		if dark {
			p = theme.Dark()
		}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Width(cvUpdPanelW).Padding(0, 16.25).Background(p.Background).Children(func() { cvUpdNotes(c, p, notes) })
		}, cvUpdPanelW, 1500)
		tt.SetDark(dark)
		tt.Frame()
		for _, s := range tt.Texts() {
			if strings.Contains(s, "---") || strings.HasPrefix(strings.TrimSpace(s), "|") {
				t.Fatalf("raw table markup shows: %q", s)
			}
		}
		for _, s := range []string{"0.4.2938", "0.4.2937", "CPU used in the first 10 s", "3.73 s", "Parsing a 12 KB SKILL.md", "Features"} {
			if _, ok := tt.Find(s); !ok {
				t.Fatalf("no %q in %q", s, tt.Texts())
			}
		}
		// A row's cells sit side by side, not run together in one line.
		label, _ := tt.Find("CPU used in the first 10 s")
		before, _ := tt.Find("3.73 s")
		if !(before.X > label.X+label.W-1) || before.Y > label.Y+label.H {
			t.Fatalf("cells not in a row: %v %v", label, before)
		}
		if dir := os.Getenv("ALMA_SHOTS"); dir != "" {
			var buf bytes.Buffer
			_ = png.Encode(&buf, tt.Image())
			name := "upd-notes-md-light.png"
			if dark {
				name = "upd-notes-md-dark.png"
			}
			_ = os.WriteFile(dir+"/"+name, buf.Bytes(), 0o644)
		}
	}
}

func TestUpdSectionsSplitAtVersions(t *testing.T) {
	secs := cvUpdSections("intro\n\n## 0.4.2\n\n- a\n\n```\n## 0.4.9\n```\n\n## v0.4.1\n- b")
	if len(secs) != 3 || secs[0].version != "" || secs[1].version != "0.4.2" || secs[2].version != "0.4.1" {
		t.Fatalf("%+v", secs)
	}
	if !strings.Contains(secs[1].body, "## 0.4.9") {
		t.Fatalf("a heading inside a fence split the notes: %+v", secs)
	}
}
