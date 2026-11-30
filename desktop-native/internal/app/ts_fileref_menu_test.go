package app

import "testing"

func TestTsFileRefLink(t *testing.T) {
	for _, c := range []struct {
		url, raw string
		ok       bool
	}{
		{"alma-fileref:src/main.ts", "src/main.ts", true},
		{"alma-fileref:README.md:3", "README.md:3", true},
		{"file:///tmp/a%20b.apk", "/tmp/a b.apk", true},
		{"./notes.md", "./notes.md", true},
		{"https://example.test/a.pdf", "", false},
		{"mailto:a@example.test", "", false},
		{"#heading", "", false},
		{"alma-fileref:  ", "", false},
	} {
		raw, ok := tsFileRefLink(c.url)
		if ok != c.ok || ok && raw != c.raw {
			t.Errorf("%q: got %q %v, want %q %v", c.url, raw, ok, c.raw, c.ok)
		}
	}
}
