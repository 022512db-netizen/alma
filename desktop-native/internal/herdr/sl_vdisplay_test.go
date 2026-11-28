package herdr

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestSlVDSizeTakesThePhonesShape(t *testing.T) {
	for _, c := range []struct {
		name         string
		pw, ph       float64
		wantW, wantH int
	}{
		{"iPhone upright", 393, 852, 786, 1704},
		{"half-folded Duo, keyboard up: tall and narrow", 400, 1100, 744, 2048},
		{"a phone on its side", 852, 393, 1704, 786},
		{"small: the short edge is held at 720", 300, 600, 720, 1440},
		{"tablet: the short edge is held at 1200", 1024, 1366, 1200, 1600},
	} {
		w, h := SlVDSize(c.pw, c.ph)
		if w != c.wantW || h != c.wantH {
			t.Errorf("%s: SlVDSize(%v,%v) = %d×%d, want %d×%d", c.name, c.pw, c.ph, w, h, c.wantW, c.wantH)
		}
		if w%2 != 0 || h%2 != 0 || w > slVDMaxPixels/2 || h > slVDMaxPixels/2 {
			t.Errorf("%s: %d×%d: odd or over the limit", c.name, w, h)
		}
		if !SlVDSameShape(w, h, c.pw, c.ph) {
			t.Errorf("%s: %d×%d is not the phone's shape", c.name, w, h)
		}
	}
	if w, h := SlVDSize(0, 800); w != 0 || h != 0 {
		t.Errorf("no phone size: %d×%d, want none", w, h)
	}
}

func TestSlVDSameShape(t *testing.T) {
	if !SlVDSameShape(786, 1704, 393, 852) {
		t.Error("the same shape")
	}
	if SlVDSameShape(786, 1704, 852, 393) {
		t.Error("turned: not the same shape")
	}
	if SlVDSameShape(786, 1704, 400, 1100) {
		t.Error("folded with the keyboard up: not the same shape")
	}
}

func TestSlVDBesideGoesLeftOfTheMainDisplay(t *testing.T) {
	x, y := SlVDBeside(0, 0, 786, 1704, 0)
	if x != -786 || y != 0 {
		t.Errorf("slot 0 = %d,%d, want -786,0", x, y)
	}
	// The one taking over sits above it, off the top-left corner: the two
	// never overlap, whichever is taller.
	x, y = SlVDBeside(0, 0, 1040, 480, 1)
	if x != -1040 || y != -480 {
		t.Errorf("slot 1 = %d,%d, want -1040,-480", x, y)
	}
}

// TestSlVDChangesOnlyItsOwnDisplay holds sl_vdisplay_darwin.go to its
// hard rule (slVDisplay.place): every CoreGraphics call that changes a
// display names the display the helper made, d.id, and each sits behind
// d.ours(). Moving or setting another display (the Mac's own, another
// app's virtual one) is what broke UU Remote's display on HQ.
func TestSlVDChangesOnlyItsOwnDisplay(t *testing.T) {
	src, err := os.ReadFile("sl_vdisplay_darwin.go")
	if err != nil {
		t.Fatal(err)
	}
	calls := regexp.MustCompile(`slVD\.(setMode|configMode|origin)\(([^)]*)\)`).FindAllSubmatch(src, -1)
	if len(calls) == 0 {
		t.Fatal("no display changes found: the test no longer reads the file right")
	}
	for _, c := range calls {
		args := strings.Split(string(c[2]), ",")
		display := strings.TrimSpace(args[0])
		if c[1][0] != 's' { // configMode, origin: (cfg, display, …)
			display = strings.TrimSpace(args[1])
		}
		if display != "d.id" {
			t.Errorf("%s changes display %q, not the helper's own d.id", c[0], display)
		}
	}
	// And only from the guarded methods.
	for _, fn := range []string{"pick2x", "place"} {
		body := regexp.MustCompile(`(?s)func \(d \*slVDisplay\) ` + fn + `\(.*?\n}\n`).Find(src)
		if !strings.Contains(string(body), "if !d.ours() {") {
			t.Errorf("%s does not ask d.ours() first", fn)
		}
	}
	for _, other := range []string{"sl_vdisplay.go", "sl_vdisplay_other.go"} {
		if b, _ := os.ReadFile(other); regexp.MustCompile(`slVD\.(setMode|configMode|origin)\(`).Match(b) {
			t.Errorf("%s changes a display", other)
		}
	}
	// Nothing anywhere else in the file, either: one change in pick2x,
	// two in place.
	if len(calls) != 3 {
		t.Errorf("%d display changes, want 3 (pick2x's mode, place's mode and origin): a new one must go behind d.ours() too", len(calls))
	}
}
