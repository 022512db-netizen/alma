package turns

import (
	"strings"
	"testing"
)

// TestWindowsICULocale: the user's locale, in the form icuTimeSamples keys.
func TestWindowsICULocale(t *testing.T) {
	t.Setenv("LANG", "xx_YY.UTF-8") // not read on Windows
	loc, ok := windowsICULocale()
	if !ok || loc == "" || loc == "xx_YY" || strings.Contains(loc, "-") {
		t.Fatalf("%q %v", loc, ok)
	}
	t.Logf("user locale %s: %q", loc, nodeTimeSamples())
}
