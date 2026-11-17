package app

import (
	"bytes"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// TestT3PortShots writes, light and dark, the hover row with Reply, the
// Project sidebar under dragged files and General's Behavior group with
// Keep the computer awake (on, and off with its reset) into
// $ALMA_T3PORT_SHOTS (for design review); without it the test only draws
// them.
func TestT3PortShots(t *testing.T) {
	dir := os.Getenv("ALMA_T3PORT_SHOTS")
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	run := func(tt *ui.Tester, n int) {
		for i := 0; i < n; i++ {
			time.Sleep(2 * time.Millisecond)
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	save := func(tt *ui.Tester, name string) {
		if dir == "" {
			return
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{"light", "dark"} {
		// The hover row: the pointer on the answer, then on its Reply.
		a, ts := ctScene(true)
		ts.data.Messages = ts.data.Messages[:2]
		a.sidebarMode = "project"
		a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
		a.themeSetting = mode
		tt := ui.NewTester(a.View, 1100, 720)
		tt.SetScale(2)
		tt.SetDark(mode == "dark")
		run(tt, 40)
		tt.Move(500, 165) // on the answer
		run(tt, 30)
		var r ui.Rect // the answer's Reply: the lowest
		for _, f := range tt.FindAll("Reply") {
			if f.Y > r.Y {
				r = f
			}
		}
		if r.W == 0 || r.Y < 160 {
			t.Fatalf("%s: no Reply among the answer's hover actions: %v", mode, tt.FindAll("Reply"))
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		run(tt, 120)
		save(tt, "hover-reply-"+mode)

		// Files over the sidebar.
		tt.DragFiles(140, 600)
		run(tt, 40)
		if !tt.HasText("Drop folders to add projects") {
			t.Fatalf("%s: no drop overlay", mode)
		}
		save(tt, "sidebar-drop-"+mode)

		// General → Behavior, on and off.
		for _, on := range []bool{true, false} {
			a := New()
			a.client = api.NewClient(srv.URL)
			a.settingsTree = map[string]any{"general": map[string]any{"theme": "system"}}
			a.themeSetting = "system"
			a.showSettings("general", "")
			if !on {
				a.sw.set("general.keepAwakeWhileAgentsWork", false)
			}
			tt := ui.NewTester(a.SettingsView, 980, 900)
			tt.SetScale(2)
			tt.SetDark(mode == "dark")
			run(tt, 80)
			if !tt.HasText("Keep the computer awake while agents work") {
				t.Fatalf("%s: no keep-awake row: %q", mode, tt.Texts())
			}
			name := "setting-keep-awake-" + mode
			if !on {
				name = "setting-keep-awake-off-" + mode
			}
			save(tt, name)
		}
	}
}
