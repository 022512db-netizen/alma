package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMsIsSVGBlock(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 100"><rect x="10" y="10" width="80" height="80" fill="#e74c3c"/><text x="120" y="55">Hi</text></svg>`
	for _, c := range []struct {
		lang, code string
		want       bool
	}{
		{"svg", svg, true},
		{"SVG", svg, true},
		{"xml", `<?xml version="1.0"?>` + "\n<!-- logo -->\n" + svg, true},
		{"html", svg, true},
		{"html", "<!doctype html><html><body>" + svg + "</body></html>", false},
		{"xml", "<note><to>x</to></note>", false},
		{"go", svg, false},
	} {
		if got := msIsSVGBlock(c.lang, c.code); got != c.want {
			t.Errorf("msIsSVGBlock(%q, %.30q) = %v, want %v", c.lang, c.code, got, c.want)
		}
	}
	s, err := ui.ParseSVG([]byte(svg))
	if err != nil {
		t.Fatal(err)
	}
	if w, h := s.Size(); w != 200 || h != 100 {
		t.Fatalf("size %vx%v", w, h)
	}
}
