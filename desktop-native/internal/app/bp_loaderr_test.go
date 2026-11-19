package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func TestBpOwnErrorPage(t *testing.T) {
	refused := &mygo.LoadError{URL: "http://100.101.102.103:3000/", Code: -1004, Description: "Could not connect to the server."}
	cases := []struct {
		name      string
		goos      string
		e         *mygo.LoadError
		committed string
		want      bool
	}{
		{"macOS, never committed", "darwin", refused, "about:blank", true},
		{"macOS, from another page", "darwin", refused, "https://example.com/", true},
		{"failed after commit keeps the page", "darwin", refused, refused.URL, false},
		{"WebView2 draws its own", "windows", refused, "", false},
		{"WebKitGTK draws its own", "linux", refused, "", false},
		{"certificate question reloads", "darwin", &mygo.LoadError{URL: "https://nas.tail1.ts.net/", Code: -1202}, "", false},
		{"not a web address", "darwin", &mygo.LoadError{URL: "file:///x", Code: -1100}, "", false},
	}
	for _, c := range cases {
		if got := bpOwnErrorPage(c.goos, c.e, c.committed); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestBpLoadErrHTML(t *testing.T) {
	doc := bpLoadErrHTML(&mygo.LoadError{URL: `http://100.64.0.1:8080/?q=</script><b>"x"`, Code: -1004, Description: "Could not connect to the server."})
	for _, want := range []string{"Could not connect to the server. (-1004)", "100.64.0.1:8080", `location.href="http://100.64.0.1:8080/?q=\u003c/script\u003e\u003cb\u003e\"x\""`} {
		if !strings.Contains(doc, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(doc, "<b>") || strings.Count(doc, "</script>") != 1 {
		t.Errorf("URL not escaped:\n%s", doc)
	}
}
