package app

import (
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// starryard: with no other computer yet, adding one was only found under
// Herdr's "This computer". The Alma side shows its computer too, and its
// menu offers Add computer….
func TestRcHostBarBeforeAnyRemote(t *testing.T) {
	a, _ := liveApp()
	a.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", hdmRemote(), hdsPrefs{})
	tt := ui.NewTester(a.View, 1200, 760)
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
	name := hdsHostName(nil)
	r, ok := tt.Find(name)
	if !ok {
		t.Fatalf("no %q bar on the Alma side", name)
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
		if f, err := os.Create(dir + "/rc-hostbar-first.png"); err == nil {
			_ = png.Encode(f, tt.Image())
			f.Close()
		}
	}
	if _, ok := tt.Find("Add computer…"); !ok {
		t.Fatal("the computer menu has no Add computer…")
	}
}
