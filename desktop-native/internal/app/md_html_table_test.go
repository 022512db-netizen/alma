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
)

// mdShot saves the tester's frame as name.png in $ALMA_MD_SHOTS, if set.
func mdShot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("ALMA_MD_SHOTS")
	if dir == "" {
		return
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, tt.Image()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".png"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// mdDock opens md as a .md file in the dock's Files tab.
func mdDock(md string) (*App, *ui.Tester) {
	a, _ := liveApp()
	a.sidebarShown = true
	s := a.artS()
	s.lastCurrent = "t1"
	s.wsID, s.threadID = "ws1", "t1"
	s.open, s.contentVisible = true, true
	s.tab = artTabFiles
	s.files.loaded, s.files.wrapLoaded = true, true
	s.explorerCollapsed = true
	tt := ui.NewTester(a.View, 1280, 900)
	s.files.view = artFileView{path: "reports/r.md", kind: artKindText, content: &api.ArtFileContent{Content: md}}
	mdSettle(tt)
	return a, tt
}

func mdSettle(tt *ui.Tester) {
	for range 20 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
}

// A table wider than the dock's preview scrolls sideways to its last
// column, as the Electron app's does, and over it the preview still
// scrolls down.
func TestMdPreviewWideTableScrolls(t *testing.T) {
	md := "# 宽表\n\n| 项目 | 一月 | 二月 | 三月 | 四月 | 五月 | 六月 | 七月 | 八月 | 九月 | 十月 | LASTCOL |\n|---|---|---|---|---|---|---|---|---|---|---|---|\n"
	for range 4 {
		md += "| 项目名称 | 100 | 200 | 300 | 400 | 500 | 600 | 700 | 800 | 900 | 1000 | ENDCELL |\n"
	}
	md += "\n" + strings.Repeat("para\n\n", 40)
	a, tt := mdDock(md)
	mdShot(t, tt, "table-before")
	cell, ok := tt.Find("项目名称")
	if !ok {
		t.Fatal("table not shown")
	}
	last, ok := tt.Find("LASTCOL")
	if !ok {
		t.Fatal("last column not laid out")
	}
	if last.X+last.W <= 1280 {
		t.Fatalf("last column at %+v already in view; the table is not wide enough to test", last)
	}
	x, y := cell.X+10, cell.Y+5
	tt.Move(x, y)
	tt.Scroll(x, y, 600, 0)
	mdSettle(tt)
	mdShot(t, tt, "table-after")
	moved, ok := tt.Find("LASTCOL")
	if !ok || moved.X >= last.X || moved.X+moved.W > 1280 {
		t.Fatalf("after scrolling sideways the last column is at %+v (was %+v), want it in view", moved, last)
	}
	s := a.artS()
	if s.files.mdScroll.Y != 0 {
		t.Fatalf("a sideways scroll moved the preview down to %v", s.files.mdScroll.Y)
	}
	cell, _ = tt.Find("项目名称")
	tt.Move(cell.X+10, cell.Y+5)
	tt.Scroll(cell.X+10, cell.Y+5, 0, 300)
	mdSettle(tt)
	if s.files.mdScroll.Y <= 0 {
		t.Fatal("scrolling down over the table did not scroll the preview")
	}
}

// A report's README-style HTML shows as content, not as its code.
func TestMdPreviewHTMLAsContent(t *testing.T) {
	md := "<div align=\"center\">\n" +
		"<img src=\"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==\" width=\"80\" alt=\"logo\">\n" +
		"<h1>Project Title</h1>\n" +
		"<p align=\"center\">A <b>bold</b> tagline<br>second line <a href=\"https://x.y\">link</a></p>\n" +
		"</div>\n\n" +
		"<div align=\"center\">\n\n**摘要**\n\n</div>\n\n" +
		"H<sub>2</sub>O and x<sup>2</sup> and <kbd>Ctrl</kbd> <span style=\"color:red\">red</span>\n\n" +
		"<details>\n<summary>详情</summary>\n\n更多内容\n\n</details>\n"
	_, tt := mdDock(md)
	mdShot(t, tt, "html-after")
	for _, s := range tt.Texts() {
		for _, tag := range []string{"<div", "</div", "<img", "<h1", "<p ", "<br", "<a ", "<sub", "<span"} {
			if strings.Contains(s, tag) {
				t.Errorf("HTML shows as code: %q", s)
			}
		}
	}
	for _, s := range []string{"Project Title", "tagline", "second line", "摘要", "详情"} {
		if !tt.HasText(s) {
			t.Errorf("%q not shown", s)
		}
	}
}
