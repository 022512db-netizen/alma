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

// TestIabGotoFailure: `alma iab goto` said "Navigated:" for a page that
// never opened (Discord: fan); now a failed load is its error, but not a
// page that is there.
func TestIabGotoFailure(t *testing.T) {
	refused := &mygo.LoadError{URL: "http://127.0.0.1:1/", Code: -1004, Description: "Could not connect to the server."}
	for _, c := range []struct {
		name, goos string
		e          *mygo.LoadError
		committed  bool
		want       string
	}{
		{"refused", "darwin", refused, false, "The page failed to load (http://127.0.0.1:1/): Could not connect to the server."},
		{"broke off after the page was there", "darwin", refused, true, ""},
		{"linux", "linux", refused, false, "The page failed to load (http://127.0.0.1:1/): Could not connect to the server."},
		{"edge's error page commits", "windows", &mygo.LoadError{URL: "http://nope.test/", Code: 13, Description: "navigation failed (COREWEBVIEW2_WEB_ERROR_STATUS 13)"}, true, "The page failed to load (http://nope.test/): The host name could not be found."},
		{"a 404 with a page of its own", "windows", &mygo.LoadError{URL: "http://a.test/x", Code: 0}, true, ""},
		{"none", "darwin", nil, false, ""},
	} {
		got := ""
		if e := bpLoadFailure(c.goos, c.e, c.committed); e != nil {
			got = bpLoadFailureText(c.goos, e)
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if got := bpLoadFailureText("darwin", bpViewErr("", nil)); got != "The page failed to load" {
		t.Errorf("no reason: %q", got)
	}
}

func TestIabGotoAddress(t *testing.T) {
	for in, want := range map[string]string{
		"https://example.com/a?b=1": "https://example.com/a?b=1",
		" example.com ":             "https://example.com",
		"localhost:3000/x":          "http://localhost:3000/x",
		"127.0.0.1:8080":            "http://127.0.0.1:8080",
		"//example.com/x":           "https://example.com/x",
		"/tmp/a b.html":             "file:///tmp/a%20b.html",
		"file:///tmp/a.html":        "file:///tmp/a.html",
		"data:text/html,<p>hi":      "data:text/html,<p>hi",
		"about:blank":               "about:blank",
	} {
		if got := brIabAddress(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
