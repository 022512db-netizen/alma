package app

import "testing"

func TestUX27BrWebLink(t *testing.T) {
	for u, want := range map[string]bool{"https://a.b": true, " HTTP://x": true, "mailto:a@b": false, "file:///x": false, "#h": false} {
		if brWebLink(u) != want {
			t.Errorf("%q: want %v", u, want)
		}
	}
}
