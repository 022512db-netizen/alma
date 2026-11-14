package refs

import "testing"

func TestParseURI(t *testing.T) {
	for raw, want := range map[string]string{
		"alma://project/abc":             "alma://project/abc",
		"  ALMA://Project/abc  ":         "alma://project/abc",
		"alma://thread/t1":               "alma://thread/t1",
		"alma://thread/t1/message/s2":    "alma://thread/t1/message/s2",
		"alma://thread/t1/message":       "alma://thread/t1",
		"alma://message/t1/s2":           "alma://thread/t1/message/s2",
		"alma://file/w/a//b%20c.txt?x#y": "alma://file/w/a/b%20c.txt",
		"alma://snippet/a(b)!":           "alma://snippet/a%28b%29%21",
		"alma://snippet/%E4%B8%AD":       "alma://snippet/%E4%B8%AD",
		"alma://snippet/中":               "alma://snippet/%E4%B8%AD",
		"alma://snippet/%zz":             "alma://snippet/%25zz",
		"alma://snippet/%FF":             "alma://snippet/%25FF",
		"alma://model/p/a/b":             "alma://model/p/a/b",
		"alma://artifact/a/b/c":          "alma://artifact/a/b/c",
		"alma://snippet/a%2Fb":           "alma://snippet/a%2Fb",
		"alma://tasK/x":                  "alma://task/x",
	} {
		got, _, ok := ParseURI(raw)
		if !ok || got != want {
			t.Errorf("ParseURI(%q) = %q %v, want %q", raw, got, ok, want)
		}
	}
	for _, raw := range []string{"", "nope", "alma://", "alma://thread/new", "alma://thread", "alma://nope/x",
		"alma://snippet/a/b", "alma://model/p", "alma://artifact/a/b", "alma://message/t", "alma://skİll/x", "http://x"} {
		if got, _, ok := ParseURI(raw); ok {
			t.Errorf("ParseURI(%q) = %q, want null", raw, got)
		}
	}
}
