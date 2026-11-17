package htmlmd

import (
	"encoding/json"
	"os"
	"testing"
)

// The fixtures are Node's own output for each corpus case: htmlToMarkdown
// (Turndown + gfm + the tools' clean-up), document.title and body.innerHTML
// from domino. testdata/README says how to regenerate them.
type fixture struct {
	HTML  string `json:"html"`
	MD    string `json:"md"`
	Err   string `json:"err"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

func loadFixtures(t *testing.T, name string) []fixture {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var fx []fixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	return fx
}

func TestToMarkdownMatchesNode(t *testing.T) {
	for _, name := range []string{"turndown_fixtures.json", "pages_fixtures.json"} {
		for i, fx := range loadFixtures(t, name) {
			got, err := ToMarkdown(fx.HTML)
			if fx.Err != "" {
				if err == nil || err.Error() != fx.Err {
					t.Errorf("%s #%d %q: err %v, want %q", name, i, trunc(fx.HTML), err, fx.Err)
				}
				continue
			}
			if err != nil {
				t.Errorf("%s #%d %q: unexpected err %v", name, i, trunc(fx.HTML), err)
				continue
			}
			if got != fx.MD {
				t.Errorf("%s #%d %q:\n got %q\nwant %q", name, i, trunc(fx.HTML), got, fx.MD)
			}
		}
	}
}

func TestDocumentMatchesDomino(t *testing.T) {
	for _, name := range []string{"turndown_fixtures.json", "pages_fixtures.json"} {
		for i, fx := range loadFixtures(t, name) {
			doc := Parse(fx.HTML)
			if got := Title(doc); got != fx.Title {
				t.Errorf("%s #%d title %q, want %q", name, i, got, fx.Title)
			}
			body := ""
			if b := Body(doc); b != nil {
				body = InnerHTML(b)
			}
			if body != fx.Body {
				t.Errorf("%s #%d %q body:\n got %q\nwant %q", name, i, trunc(fx.HTML), body, fx.Body)
			}
		}
	}
}

func trunc(s string) string {
	if len(s) > 80 {
		return s[:80] + "…"
	}
	return s
}

func TestUTF16Prefix(t *testing.T) {
	for _, c := range []struct {
		s    string
		n    int
		want string
		ok   bool
	}{
		{"abc", 2, "ab", true},
		{"a😀b", 3, "a😀", true},
		{"a😀b", 2, "a", false},
		{"中文", 1, "中", true},
		{"ab", 5, "ab", true},
	} {
		got, ok := UTF16Prefix(c.s, c.n)
		if got != c.want || ok != c.ok {
			t.Errorf("UTF16Prefix(%q,%d) = %q,%v want %q,%v", c.s, c.n, got, ok, c.want, c.ok)
		}
	}
}
