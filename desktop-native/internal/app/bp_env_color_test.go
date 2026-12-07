package app

import "testing"

// A colour name stored for an environment (Discord: Been, "pink") must
// never reach ui.Hex, which panics on it and took the whole app down.
func TestBpEnvHex(t *testing.T) {
	for in, want := range map[string]string{
		"pink": "#e2559c", " Blue ": "#3b82f6", "#e5484d": "#e5484d", "#abc": "#abc",
		"": bpEnvColors[0], "hotpink": bpEnvColors[0], "#ggg": bpEnvColors[0], "rgb(1,2,3)": bpEnvColors[0], "#12345": bpEnvColors[0],
	} {
		if got := bpEnvHex(in); got != want {
			t.Errorf("bpEnvHex(%q) = %q, want %q", in, got, want)
		}
	}
	a := &App{settingsTree: map[string]any{"browser": map[string]any{"environments": []any{
		map[string]any{"id": "tu", "name": "TU", "color": "pink"},
	}}}}
	if c, ok := a.bpEnvColor("tu"); !ok || c.A == 0 {
		t.Fatalf("bpEnvColor(tu) = %v, %v", c, ok)
	}
}
