package attachments

import (
	"runtime"
	"testing"
)

func TestJSExtname(t *testing.T) {
	// From Node's path.extname.
	for in, want := range map[string]string{
		"..x": ".x", "...x": ".x", ".x": "", "a.": ".", "a..b": ".b", ".a.b": ".b",
		"..": "", "x": "", "a.b.c": ".c", "._x": "", "...": ".",
	} {
		if got := jsExtname(in); got != want {
			t.Errorf("jsExtname(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAttachmentName(t *testing.T) {
	cases := map[string]string{
		"":                      "attachment-h.bin",
		"..%2FMy%20Deck.PPTX":   "attachment-h.pptx",
		"%E0%A4%A":              "attachment-h.bin", // undecodable: taken as is
		"report.tar.gz":         "attachment-h.gz",
		"x.ABCDEFGHIJKLMNOPQRS": "attachment-h.abcdefghijk",
		"%2F":                   "attachment-h.bin", // basename "" → attachment.bin
		"na%C3%AFve.t%C3%A9xt":  "attachment-h.txt",
	}
	for in, want := range cases {
		got, ok := attachmentName("h", in)
		if !ok || got != want {
			t.Errorf("attachmentName(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
}

func TestDecodeURIComponent(t *testing.T) {
	for in, want := range map[string]string{"a%20b": "a b", "a+b": "a+b", "%E4%BD%A0": "你"} {
		if got, ok := decodeURIComponent(in); !ok || got != want {
			t.Errorf("%q → %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"%", "%G0", "%E4%BD", "%FF"} {
		if _, ok := decodeURIComponent(bad); ok {
			t.Errorf("%q decoded", bad)
		}
	}
}

func TestJSBasename(t *testing.T) {
	cases := map[string]string{"a/b": "b", "a/b/": "b", "/": "", "": "", "..": "..", "../../x.png": "x.png"}
	if runtime.GOOS == "windows" {
		cases[`a\b`] = "b"
	}
	for in, want := range cases {
		if got, ok := jsBasename(in); !ok || got != want {
			t.Errorf("jsBasename(%q) = %q, want %q", in, got, want)
		}
	}
}
