package app

import "testing"

func TestFa6CSSColor(t *testing.T) {
	for in, want := range map[string]string{
		"#abc":                  "#abc",
		"#FF0000":               "#ff0000",
		"Red":                   "#ff0000",
		"rgb(255, 0, 0)":        "#ff0000ff",
		"rgba(0,128,255,0.5)":   "#0080ff80",
		"rgb(100% 0% 0% / 50%)": "#ff000080",
		"rgb(300, -4, 12)":      "#ff000cff",
		"hsl(0, 100%, 50%)":     "hsl(0, 100%, 50%)",
		"rgb(1, 2)":             "rgb(1, 2)",
	} {
		if got := fa6CSSColor(in); got != want {
			t.Errorf("fa6CSSColor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFa6CapOptions(t *testing.T) {
	prefs := gwcDefaults()
	prefs.Redact = false
	f, tr, s := false, true, func(v string) *string { return &v }
	big, frac := 999.0, 12.6

	o := fa6CapOptions(prefs, fa6CapRequest{})
	if !o.Redact || o.Padding != prefs.Padding || o.Background != prefs.Background {
		t.Errorf("empty request: %+v", o)
	}
	o = fa6CapOptions(prefs, fa6CapRequest{Redact: &f, Shadow: &tr, Padding: &big, Background: s("transparent")})
	if o.Redact || !o.Shadow || o.Padding != gwcMaxPadding || o.Background.Kind != "transparent" {
		t.Errorf("full request: %+v", o)
	}
	if o = fa6CapOptions(prefs, fa6CapRequest{Padding: &frac, Background: s("rgb(255,0,0)")}); o.Padding != 13 || o.Background.Kind != "solid" || o.Background.Color != "#ff0000ff" {
		t.Errorf("solid: %+v", o)
	}
	if o = fa6CapOptions(prefs, fa6CapRequest{Background: s("wallpaper")}); o.Background.Kind != "wallpaper" {
		t.Errorf("wallpaper: %+v", o)
	}
}

func TestFa6SessionEnv(t *testing.T) {
	env := map[string]string{"DISPLAY": ":1", "XAUTHORITY": "/run/user/1000/gdm/Xauthority", "HOME": "/home/u"}
	get := func(k string) string { return env[k] }
	if got := fa6SessionEnv("darwin", get); got != nil {
		t.Errorf("darwin: %v, want nil", got)
	}
	got := fa6SessionEnv("linux", get)
	if len(got) != 2 || got["DISPLAY"] != ":1" || got["XAUTHORITY"] != "/run/user/1000/gdm/Xauthority" {
		t.Errorf("linux: %v", got)
	}
	if got := fa6SessionEnv("linux", func(k string) string { return map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}[k] }); got != nil {
		t.Errorf("no display: %v, want nil", got)
	}
}
