package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A CSV is split on the delimiter it uses, quotes kept whole, short rows
// padded; a TSV on tabs.
func TestUx23CsvParse(t *testing.T) {
	cases := []struct {
		text, ext string
		want      [][]string
	}{
		{"name,price\n\"Widget, large\",3\n", "csv", [][]string{{"name", "price"}, {"Widget, large", "3"}}},
		{"\ufeffname;price\nWidget;3,50\nGadget;12,00\n", "csv", [][]string{{"name", "price"}, {"Widget", "3,50"}, {"Gadget", "12,00"}}},
		{"a\tb, c\n1\t2\n", "tsv", [][]string{{"a", "b, c"}, {"1", "2"}}},
		{"a|b|c\n1|2\n", "csv", [][]string{{"a", "b", "c"}, {"1", "2", ""}}},
	}
	for _, tc := range cases {
		s := ux23ParseDelimited(tc.text, tc.ext, "f").sheets[0]
		if !slices.EqualFunc(s.rows, tc.want, slices.Equal) {
			t.Errorf("%q: %q", tc.text, s.rows)
		}
	}
}

// Opened, a CSV shows its cells in the table, and switching to Code shows
// the text instead.
func TestUx23CsvView(t *testing.T) {
	a := New()
	s := &artState{}
	s.files.view = artFileView{path: "data/prices.csv", kind: artKindText,
		content: &api.ArtFileContent{Content: "name;price\nWidget;3,50\n"}}
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(600).Height(400).Children(func() {
			if artIsDelimited(s.files.view.path) && !s.files.mdCode {
				a.ux23CsvView(c, p, s)
			}
		})
	}, 600, 400)
	tt.Frame()
	tt.Frame()
	for _, w := range []string{"Widget", "3,50", "price"} {
		if _, ok := tt.Find(w); !ok {
			t.Fatalf("the table does not show %q: %q", w, tt.Texts())
		}
	}
	if tt.HasText("Widget;3,50") {
		t.Fatal("the row shows unsplit")
	}
}
