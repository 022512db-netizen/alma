package app

import (
	"bytes"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The composer's model chip drew blocks with a "*" for every custom
// provider, Magpie's gateway included, where the picker's header shows
// Magpie's mark; and the blocks' box gave up its width in a narrow chip, so
// the label ran over it.
func TestCmpModelChipLogo(t *testing.T) {
	for _, tc := range []struct {
		name       string
		w          int
		ptype, ico string
	}{
		{"magpie", 1200, "custom", provMagpieIconID},
		{"custom", 1200, "custom", ""},
		{"magpie-narrow", 760, "custom", provMagpieIconID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, ts := liveApp()
			ico := tc.ico
			a.cmp.models = []api.CmpModel{{ProviderID: "mg", ProviderName: "Magpie", ProviderType: tc.ptype, ProviderIcon: &ico,
				ID: "auto/deepseek-flash", Name: "auto/deepseek-flash"}}
			ts.data.Model = "mg:auto/deepseek-flash"
			tt := ui.NewTester(a.View, tc.w, 700)
			tt.SetDark(true)
			for i := 0; i < 4; i++ {
				tt.Frame()
				tt.Advance(500e6)
			}
			tt.Frame()
			chip, ok := tt.Find("Model: auto/deepseek-flash")
			if !ok {
				t.Fatalf("no model chip; texts: %q", tt.Texts())
			}
			if lb, ok := tt.Find("auto/deepseek-flash"); ok && lb.W > 0 {
				// padding 9.7 + the logo + its 5px gap
				if lb.X < chip.X+9.7+iconSize+4 {
					t.Errorf("label at x=%v runs over the logo (chip x=%v)", lb.X, chip.X)
				}
			}
			if dir := os.Getenv("ALMA_SETTINGS_SHOTS"); dir != "" {
				var b bytes.Buffer
				png.Encode(&b, tt.Image())
				os.WriteFile(dir+"/chip-"+tc.name+".png", b.Bytes(), 0o644)
			}
		})
	}
}
