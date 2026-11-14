package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The picker's search forgives gaps and puts the best match first.
func TestUx26WsFilter(t *testing.T) {
	var l []api.CmpWorkspace
	for _, n := range []string{"my-t3code", "t3code", "cotton", "T3Code-old", "docs"} {
		l = append(l, api.CmpWorkspace{ID: n, Name: n, Path: "/Users/me/code/" + n})
	}
	names := func(q string) (out []string) {
		for _, w := range ux26WsFilter(l, q) {
			out = append(out, w.Name)
		}
		return
	}
	for q, want := range map[string]string{
		"t3code": "t3code,T3Code-old,my-t3code",
		"t3c":    "t3code,T3Code-old,my-t3code",
		"tcd":    "t3code,T3Code-old,my-t3code",
		"xyz":    "",
		"users":  "my-t3code,t3code,cotton,T3Code-old,docs", // by path, in the list's order
	} {
		got := ""
		for i, n := range names(q) {
			if i > 0 {
				got += ","
			}
			got += n
		}
		if got != want {
			t.Errorf("%q: %q, want %q", q, got, want)
		}
	}
	if len(ux26WsFilter(l, "")) != len(l) {
		t.Error("an empty query hides projects")
	}
	if ux26Score("aaaa-foo", "foo") >= ux26Score("xfoo", "foo") {
		t.Error("a word start doesn't rank above a substring")
	}
}
