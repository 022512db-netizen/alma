package app

import "testing"

// A Markdown link naming a file opens it (T3Code #37064); other links
// don't pass for files.
func TestMxFileLinkPath(t *testing.T) {
	for in, want := range map[string]string{
		"file:///Users/me/report.pdf":       "/Users/me/report.pdf",
		"file:///Users/me/My%20Report.pdf":  "/Users/me/My Report.pdf",
		"file://localhost/tmp/a.txt":        "/tmp/a.txt",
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
