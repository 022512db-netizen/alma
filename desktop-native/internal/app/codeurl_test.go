package app

import (
	"reflect"
	"testing"
)

// The same cases are in ios-native AlmaTests/CodeURLTests.swift and
// android-native CodeUrlTest.kt.
func TestCodeURL(t *testing.T) {
	for code, want := range map[string]string{
		"http://10.0.0.111:8788/":     "http://10.0.0.111:8788/",
		"http://my.local:8788/":       "http://my.local:8788/",
		"https://example.com/a?b=1#c": "https://example.com/a?b=1#c",
		" http://localhost:3000 ":     "http://localhost:3000",
		"my.local:8788":               "http://my.local:8788",
		"my.local:8788/api?x=1":       "http://my.local:8788/api?x=1",
		"localhost:3000":              "http://localhost:3000",
		"LOCALHOST:3000":              "http://LOCALHOST:3000",
		"127.0.0.1:5173":              "http://127.0.0.1:5173",
		"10.0.0.111:8788":             "http://10.0.0.111:8788",
		"10.36.64.187:9090":           "http://10.36.64.187:9090",
		"[::1]:8080":                  "http://[::1]:8080",
		"nas.home.arpa:5000":          "http://nas.home.arpa:5000",
		"router.lan:80":               "http://router.lan:80",
		"api.internal:8443/health":    "http://api.internal:8443/health",
		"app.localhost:3000":          "http://app.localhost:3000",
		"curl http://x":               "",
		"~/path/to/file":              "",
		"app.py:3":                    "",
		"main.rs:12:4":                "",
		"src/app.ts:10":               "",
		"example.com:8080":            "",
		"0.0.0.0:8788":                "",
		"*:8788":                      "",
		"localhost":                   "",
		"localhost:0":                 "",
		"localhost:70000":             "",
		"999.1.1.1:80":                "",
		"my.local":                    "",
		"my.local:8788 and more":      "",
		"http://":                     "",
		"ftp://my.local/":             "",
		"PID 71516":                   "",
		"http://my.local:8788/\nnext": "",
	} {
		if got := codeURL(code); got != want {
			t.Errorf("codeURL(%q) = %q, want %q", code, got, want)
		}
	}
}

func TestCodeURLWords(t *testing.T) {
	text := "Serving on http://localhost:3000/ (LAN: my.local:8788, 10.0.0.111:8788).\nbind 0.0.0.0:8788 *:8788 app.py:3 \"http://x.test/a\""
	var got []string
	for _, w := range codeURLWords(text) {
		got = append(got, text[w.start:w.end]+" → "+w.url)
	}
	want := []string{
		"http://localhost:3000/ → http://localhost:3000/",
		"my.local:8788 → http://my.local:8788",
		"10.0.0.111:8788 → http://10.0.0.111:8788",
		"http://x.test/a → http://x.test/a",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("words = %q\nwant    %q", got, want)
	}
	if codeURLWords("no addresses here") != nil {
		t.Error("words in plain text")
	}
}
