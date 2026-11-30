package app

import (
	"bytes"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestMagpieLookShots renders the main window in both appearances, plain
// and with the More menu open and a row hovered, to hold against Magpie.
func TestMagpieLookShots(t *testing.T) {
	dir := os.Getenv("ALMA_SETTINGS_SHOTS")
	if dir == "" {
		t.Skip("ALMA_SETTINGS_SHOTS not set")
	}
	for _, dark := range []bool{false, true} {
		a, tt := narrowApp(t, 1280, false)
		now := time.Now().UTC()
		for i, title := range []string{"Refactor the sidebar", "Magpie design tokens", "Why is the face dark", "Release 0.4.1357"} {
			a.threads = append(a.threads, api.Thread{ID: "x" + string(rune('a'+i)), Title: title, UpdatedAt: now.Add(-time.Duration(i+1) * time.Hour).Format(time.RFC3339)})
		}
		tt.SetDark(dark)
		mode := "light"
		if dark {
			mode = "dark"
		}
		shot := func(name string) {
			for i := 0; i < 4; i++ {
				tt.Advance(300 * time.Millisecond)
				tt.Frame()
			}
			var b bytes.Buffer
			png.Encode(&b, tt.Image())
			os.WriteFile(dir+"/mg-"+name+"-"+mode+".png", b.Bytes(), 0o644)
		}
		shot("main")
		// The rest of the light look: the dock, a picker, the palette.
		a.artToggle()
		shot("dock")
		a.artToggle()
		if r, ok := tt.Find("Model: " + narrowModel); ok {
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			shot("model")
			tt.Key(0, ui.KeyEscape)
		}
		a.openPalette()
		shot("palette")
		tt.Key(0, ui.KeyEscape)
		shot("main2")
		if r, ok := tt.Find("Magpie design tokens"); ok {
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
		}
		shot("hover")
		a.pmOpen()
		shot("more")
		if r, ok := tt.Find("Settings"); ok {
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
		}
		shot("more-hover")
		a.pmClose()
		a.newChat()
		shot("home")
	}
}
