package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// TestCtShots writes a sent cite and a pending one in the composer, light
// and dark, into $ALMA_CITE_SHOTS (for design review); without it the
// test only draws them.
func TestCtShots(t *testing.T) {
	dir := os.Getenv("ALMA_CITE_SHOTS")
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	for _, mode := range []string{"light", "dark"} {
		for _, shot := range []string{"bubble", "composer"} {
			a, ts := ctScene(true)
			if shot == "composer" {
				ts.data.Messages = ts.data.Messages[:2]
				a.n3aS().pending["t1"] = ctSceneCite(ts)
				a.draft["t1"] = "What is this exactly? Windows updates?"
			}
			a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
			a.themeSetting = mode
			tt := ui.NewTester(a.View, 1100, 720)
			tt.SetScale(2)
			tt.SetDark(mode == "dark")
			for i := 0; i < 60; i++ {
				time.Sleep(2 * time.Millisecond)
				tt.Advance(8 * time.Millisecond)
				tt.Frame()
			}
			if dir == "" {
				continue
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, tt.Image()); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "after-"+shot+"-"+mode+".png"), buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
