package app

import "testing"

func TestGd1LaunchTheme(t *testing.T) {
	for _, tc := range []struct{ js, want, bg string }{
		{`{"general":{"theme":"dark"}}`, "dark", gd1BgDark},
		{`{"general":{"theme":"light"}}`, "light", gd1BgLight},
		{`{"general":{"theme":"system"}}`, "system", "light-dark(#ffffff, #1d1e21)"},
		{`{"general":{}}`, "system", "light-dark(#ffffff, #1d1e21)"},
		{``, "system", "light-dark(#ffffff, #1d1e21)"},
		{`not json`, "system", "light-dark(#ffffff, #1d1e21)"},
	} {
		a := &App{themeSetting: "system"}
		a.Gd1LaunchTheme(tc.js)
		if a.themeSetting != tc.want || a.WindowBackground() != tc.bg {
			t.Errorf("%q: theme %q bg %q, want %q %q", tc.js, a.themeSetting, a.WindowBackground(), tc.want, tc.bg)
		}
	}
}
