package xmas

import "testing"

func TestStrip(t *testing.T) {
	for in, want := range map[string]string{
		"":                               "",
		"Merry Christmas":                "Merry Christmas",
		Marker + "hey~":                  "hey~",
		"<span christmas></span>\n\nhey": "\n\nhey",
		"<--Christmas-->hey":             "hey",
		"<!--Christmas--> hey":           " hey",
		"a <span>christmas</span>":       "a <span>christmas</span>",
	} {
		if got := Strip(in); got != want {
			t.Errorf("Strip(%q) = %q, want %q", in, got, want)
		}
	}
}
