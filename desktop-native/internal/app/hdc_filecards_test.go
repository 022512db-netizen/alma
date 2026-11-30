package app

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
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

// TestHdcSentFiles: the files `alma send` gave the user, read from the
// shell call as the agent wrote it.
func TestHdcSentFiles(t *testing.T) {
	call := func(cmd string) *herdr.ToolCall {
		return &herdr.ToolCall{Name: "Bash", Done: true, Input: map[string]any{"command": cmd}}
	}
	cases := []struct {
		cmd  string
		want []string
	}{
		{`alma send file "/Users/me/out/Magpie 赞助合作方案 2026（11 月版）.pdf" "更新后的版本"`, []string{"/Users/me/out/Magpie 赞助合作方案 2026（11 月版）.pdf"}},
		{`cd /tmp && ~/.local/bin/alma send photo '/tmp/a b.png'; alma send file /tmp/x\ y.zip`, []string{"/tmp/a b.png", "/tmp/x y.zip"}},
		{`alma send file --thread t1 /tmp/r.pdf`, []string{"/tmp/r.pdf"}},
		{`alma send file report.pdf`, nil},
		{`echo alma send file /tmp/r.pdf`, nil},
		{`alma mail send /tmp/r.pdf`, nil},
	}
	for _, tc := range cases {
		if got := hdcSentFiles(call(tc.cmd)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.cmd, got, tc.want)
		}
	}
	if got := hdcSentCalls(call(`alma send widget "/tmp/w/sales.html" Q3 sales && alma send file /tmp/r.pdf`)); !reflect.DeepEqual(got, []hdcSent{
		{path: "/tmp/w/sales.html", widget: true, title: "Q3 sales"}, {path: "/tmp/r.pdf"},
	}) {
		t.Errorf("a widget and a file: got %+v", got)
	}
	failed := call(`alma send file /tmp/r.pdf`)
	failed.IsError = true
	if got := hdcSentFiles(failed); got != nil {
		t.Errorf("a failed send: got %q", got)
	}
}
