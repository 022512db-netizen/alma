package app

import (
	"os"
	"path/filepath"
	"testing"
)

// A Markdown link naming a file opens it (T3Code #37064); other links
// don't pass for files.
func TestMxFileLinkPath(t *testing.T) {
	for in, want := range map[string]string{
		"file:///Users/me/report.pdf":       "/Users/me/report.pdf",
		"file:///Users/me/My%20Report.pdf":  "/Users/me/My Report.pdf",
		"file://localhost/tmp/a.txt":        "/tmp/a.txt",
		"file:///Users/me/lab/README.md#L7": "/Users/me/lab/README.md",
		"file:///Users/me/a.go#L10-L20":     "/Users/me/a.go",
		"file:///Users/me/a.go?plain=1#L3":  "/Users/me/a.go",
		"file:///Users/me/C%23%20notes.md":  "/Users/me/C# notes.md",
		"file:///C:/work/a.go":              "C:/work/a.go",
		"src/app.ts":                        "src/app.ts",
		"./notes.md:12":                     "./notes.md:12",
		"src/app.ts#L40":                    "src/app.ts",
		"/tmp/out/report.pdf":               "/tmp/out/report.pdf",
		"https://example.com/a.pdf":         "",
		"javascript:alert(1)":               "",
		"tel:12345":                         "",
		"README":                            "",
		"#heading":                          "",
		"vscode://file/x.ts":                "",
	} {
		if got := mxFileLinkPath(in); got != want {
			t.Errorf("mxFileLinkPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// A link to a folder on this computer opens the folder; before, a click
// did nothing and Open Link handed the bare path to the system, which
// macOS refused with error -50 (Discord: Lifesign).
func TestMxDirLink(t *testing.T) {
	home, _ := os.UserHomeDir()
	for in, want := range map[string]string{
		"/Users/me/sessions":              "/Users/me/sessions",
		"file:///Users/me/My%20Sessions/": "/Users/me/My Sessions/",
		"file://localhost/tmp/x":          "/tmp/x",
		"file:///C:/work":                 "C:/work",
		"~/sessions":                      filepath.Join(home, "sessions"),
		"sessions/today":                  "",
		"https://example.com/a":           "",
		"vscode://file/x":                 "",
		"":                                "",
	} {
		if got := mxDirLinkCandidate(in); got != want {
			t.Errorf("mxDirLinkCandidate(%q) = %q, want %q", in, got, want)
		}
	}

	a := &App{}
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := a.mxLocalDirLink(dir); got != dir {
		t.Errorf("mxLocalDirLink(dir) = %q, want %q", got, dir)
	}
	if got := a.mxLocalDirLink("file://" + dir + "/"); got != dir+"/" {
		t.Errorf("mxLocalDirLink(file URL) = %q, want %q", got, dir+"/")
	}
	if got := a.mxLocalDirLink(file); got != "" {
		t.Errorf("a file is no folder link: %q", got)
	}
	if got := a.mxLocalDirLink(filepath.Join(dir, "missing")); got != "" {
		t.Errorf("a missing folder is no folder link: %q", got)
	}

	var opened string
	mxOpenDirHook = func(p string) { opened = p }
	defer func() { mxOpenDirHook = nil }()
	items := mxDirLinkMenu(dir)
	if len(items) != 2 {
		t.Fatalf("menu = %d items, want 2", len(items))
	}
	items[0].Run()
	if opened != dir {
		t.Errorf("menu opened %q, want %q", opened, dir)
	}
}
