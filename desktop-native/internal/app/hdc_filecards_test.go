package app

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestHdcReplyFiles: the files a reply hands over are the deliverables it
// names whole — in code, in a block of their own, on a line of their own —
// whatever their names have in them; the source files it cites are not.
func TestHdcReplyFiles(t *testing.T) {
	cwd := t.TempDir()
	out := t.TempDir()
	mk := func(p string) string {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pdf := mk(filepath.Join(out, "sponsor-deck", "Magpie 赞助合作方案 2026（11 月版）.pdf"))
	xlsx := mk(filepath.Join(out, "report (final).xlsx"))
	zip := mk(filepath.Join(out, "build.zip"))
	src := mk(filepath.Join(cwd, "src", "main.go"))
	notes := mk(filepath.Join(cwd, "notes.md"))
	_ = src
	_ = notes

	cases := []struct {
		name, text string
		want       []string
	}{
		{"inline code with spaces and Chinese", "更新后的 PDF 已经导出：\n\n`" + pdf + "`\n\n以后就用这一份。", []string{pdf}},
		{"fenced block of one path", "Here it is:\n\n```\n" + pdf + "\n```\n", []string{pdf}},
		{"bare line", "导出好了：\n" + xlsx + "。\n", []string{xlsx}},
		{"list item", "- " + zip + "\n- `" + xlsx + "`", []string{zip, xlsx}},
		{"source files stay links", "Changed `src/main.go` and `notes.md`.", nil},
		{"missing file", "`" + filepath.Join(out, "nope.pdf") + "`", nil},
		{"code block of many lines", "```\n" + pdf + "\n" + zip + "\n```", nil},
	}
	for _, tc := range cases {
		got := hdcReplyFiles(tc.text, cwd, "")
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}

	// The reply's own text links the path, so a click opens it too.
	linked, _ := hdcLinkFilePaths("`"+pdf+"`", cwd, "")
	if linked == "`"+pdf+"`" {
		t.Errorf("a path with spaces in code is not linked: %q", linked)
	}
}
