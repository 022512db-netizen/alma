package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A plugin theme tile's "Plugin" badge keeps a line's gap above the
// swatches: placed absolutely, it sat on their top edge.
func TestPluginCardBadgeGap(t *testing.T) {
	p := theme.Dark()
	th := api.PluginTheme{ID: "m", DisplayName: "Catppuccin Mocha", Author: "Alma Team",
		PreviewColors: []string{"#1e1e2e", "#cba6f7", "#f5c2e7", "#313244", "#45475a", "#cdd6f4"}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().FillHeight().Padding(20).Background(p.Background).Children(func() {
			ui.Box(c).Width(240).Children(func() { tcPluginCard(c.Key("card"), p, th, false) })
		})
	}, 300, 160)
	tt.Frame()
	if dir := os.Getenv("ALMA_SETTINGS_SHOTS"); dir != "" {
		var b bytes.Buffer
		_ = png.Encode(&b, tt.Image())
		_ = os.WriteFile(filepath.Join(dir, "tc-plugin-card.png"), b.Bytes(), 0o644)
	}
	badge, ok := tt.Find("Plugin")
	// the name's line, not the card that carries it as its label
	var name ui.Rect
	for _, r := range tt.FindAll("Catppuccin Mocha") {
		if r.H < 30 {
			name = r
		}
	}
	if !ok || name.H == 0 {
		t.Fatalf("texts: %q", tt.Texts())
	}
	// badge text, its bottom padding, the gap, 13px swatches, their gap
	want := float32(sgChipPadY + sgSwatchY + 13 + sgSwatchY)
	if got := name.Y - (badge.Y + badge.H); got < want-0.5 {
		t.Fatalf("badge text bottom to name: %.1f, want >= %.1f (badge %+v, name %+v)", got, want, badge, name)
	}
}
