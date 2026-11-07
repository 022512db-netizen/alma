package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestZ4SheetImports(t *testing.T) {
	text := "@charset \"utf-8\";\n/* a comment */ @layer base, top;\n" +
		"@import url(\"b.css\") screen and (min-width: 1px);\n@import 'https://x.test/c.css';\n" +
		"@import url(d.css) layer(base) supports(display: grid) print;\n" +
		".box { color: red }\n@import \"late.css\";\n"
	got := z4SheetImports(text, "https://cdn.test/s/a.css")
	want := []z4Import{
		{Href: "https://cdn.test/s/b.css", Media: "screen and (min-width: 1px)"},
		{Href: "https://x.test/c.css"},
		{Href: "https://cdn.test/s/d.css", Media: "print"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("imports %+v", got)
	}
}

func TestZ4FetchSheetTree(t *testing.T) {
	// Another test may leave settings.network's proxy set: fetch directly.
	prev := fxNetProxy.Swap(nil)
	defer fxNetProxy.Store(prev)
	sheets := map[string]string{
		"/a.css": "@import \"b.css\" screen;\n@import url(c.css);\n.a { color: red }\n",
		"/b.css": "@import \"a.css\";\n.b { color: blue }\n", // a cycle back to a
		"/c.css": ".c { color: green }\n",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, ok := sheets[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/css")
		io.WriteString(w, s)
	}))
	defer srv.Close()
	texts, imports := z4FetchSheetTree([]string{srv.URL + "/a.css"}, "")
	if len(texts) != 3 || texts[srv.URL+"/c.css"] != sheets["/c.css"] {
		t.Fatalf("texts %v", texts)
	}
	want := map[string][]z4Import{
		srv.URL + "/a.css": {{Href: srv.URL + "/b.css", Media: "screen"}, {Href: srv.URL + "/c.css"}},
	}
	if !reflect.DeepEqual(imports, want) {
		t.Fatalf("imports %+v", imports)
	}
}
