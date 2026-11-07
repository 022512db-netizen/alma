package transfer

import (
	"runtime"
	"testing"
)

func TestZ3FileURLPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		for raw, want := range map[string]string{
			"file:///C:/a/b.txt":        `C:\a\b.txt`,
			"file://localhost/C:/a%20b": `C:\a b`,
			"file://server/share/x.txt": `\\server\share\x.txt`,
			"file:///C:/a%5Cb":          "",
			"file:///C:/a%2Fb":          "",
			"https://example.com/C:/x":  "",
		} {
			got, ok := fileURLPath(raw)
			if got != want || ok != (want != "") {
				t.Errorf("%s: got %q %v want %q", raw, got, ok, want)
			}
		}
		return
	}
	for raw, want := range map[string]string{
		"file:///tmp/a%20b.txt":        "/tmp/a b.txt",
		"file://localhost/tmp/a":       "/tmp/a",
		"file://LocalHost./tmp/a":      "/tmp/a",
		"file://foo.localhost/tmp/a":   "/tmp/a",
		"file://127.0.0.2/tmp/a":       "/tmp/a",
		"file://[::1]/tmp/a":           "/tmp/a",
		"file://server/tmp/a":          "",
		"file://192.168.1.2/tmp/a":     "",
		"file://localhost.example/tmp": "",
		"file:///tmp/a%2Fb":            "",
		"file:///tmp/a%00b":            "",
		"file:///tmp/a%5Cb":            `/tmp/a\b`,
		"file:relative":                "",
		"http://localhost/tmp/a":       "",
	} {
		got, ok := fileURLPath(raw)
		if got != want || ok != (want != "") {
			t.Errorf("%s: got %q %v want %q", raw, got, ok, want)
		}
	}
}
