package herdr

import "testing"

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

func TestSlVDMonitorVendorsFromTheIORegistry(t *testing.T) {
	// An LG monitor on Apple silicon, a Dell on an Intel Mac; the display
	// of a MacBook seen through UU Remote (0x5544) is in neither.
	out := []byte(`    | |   "DisplayAttributes" = {"SupportsSuspend"=No,"ProductAttributes"={"ManufacturerID"="GSM","ProductName"="LG HDR 4K","LegacyManufacturerID"=7789,"ProductID"=30471},"MaximumRefreshRate"=60}
    | |   "DisplayVendorID" = 4268
    | |   "ModuleDictionary" = {"ManufacturerID"=5348,"ProductID"=17460}`)
	vs := SlVDMonitorVendors(out)
	if !vs[7789] || !vs[4268] {
		t.Errorf("vendors = %v, want 7789 and 4268", vs)
	}
	if vs[5348] || vs[0x5544] {
		t.Errorf("vendors = %v: a Wi-Fi module or a virtual display taken for a monitor", vs)
	}
}
