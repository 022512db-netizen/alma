package app

import "testing"

func TestCcwExtra(t *testing.T) {
	for _, c := range []struct {
		w, maxW, l, r, el, er float32
	}{
		{1600, 0, 9.75, 51, 0, 0},     // full
		{800, 880, 9.75, 51, 0, 0},    // already fits
		{1600, 880, 10, 50, 350, 310}, // centred: content 360..1240
		{1000, 880, 10, 100, 50, 0},   // the rail's clearance is past the margin
		{0, 880, 10, 50, 0, 0},        // not laid out yet
	} {
		el, er := ccwExtra(c.w, c.maxW, c.l, c.r)
		if el != c.el || er != c.er {
			t.Errorf("ccwExtra(%v, %v, %v, %v) = %v, %v, want %v, %v", c.w, c.maxW, c.l, c.r, el, er, c.el, c.er)
		}
	}
}

// No Chat Width setting (and one this build does not know) is the reading
// column, standard; full is only what was chosen.
func TestCcwChoice(t *testing.T) {
	for v, want := range map[any]string{nil: "standard", "": "standard", "bogus": "standard", 3: "standard",
		"full": "full", "wide": "wide", "standard": "standard", "narrow": "narrow"} {
		if got := ccwChoice(v); got != want {
			t.Errorf("ccwChoice(%#v) = %q, want %q", v, got, want)
		}
	}
	if ccwWidths[ccwDefault] == 0 {
		t.Errorf("the default %q has no width", ccwDefault)
	}
	if settingsDefaults["ui.chatWidth"] != ccwDefault {
		t.Errorf("Restore defaults sets chatWidth to %v, want %q", settingsDefaults["ui.chatWidth"], ccwDefault)
	}
}
