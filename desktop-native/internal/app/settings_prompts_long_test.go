package app

import (
	"bytes"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// TestPromptsDialogLongContentKeepsButtons opens Settings › Prompts' edit
// dialog on a prompt far taller than the window: Cancel and Save stay
// inside the window and Cancel closes it (Discord: flydreamu2).
func TestPromptsDialogLongContentKeepsButtons(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/prompts") {
			w.Write([]byte(`[]`))
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	for _, h := range []int{520, 740} {
		a := New()
		a.client = api.NewClient(srv.URL)
		a.settingsTree = map[string]any{"general": map[string]any{"theme": "system"}}
		a.themeSetting = "system"
		a.showSettings("prompts", "")
		tt := ui.NewTester(a.SettingsView, 980, h)
		frames := func(n int) {
			for i := 0; i < n; i++ {
				time.Sleep(2 * time.Millisecond)
				tt.Advance(8 * time.Millisecond)
				tt.Frame()
			}
		}
		frames(20)
		st := pageState[promptsState](&a.sw, "prompts")
		st.loaded, st.asked = true, true
		var lines []string
		for i := 0; i < 120; i++ {
			lines = append(lines, "line of a very long quick prompt that keeps going")
		}
		st.name, st.content, st.dialogOpen = "long", strings.Join(lines, "\n"), true
		frames(60)
		for _, label := range []string{"Cancel", "Save"} {
			rs := tt.FindAll(label)
			if len(rs) == 0 {
				t.Fatalf("h=%d: %s not drawn; texts %q", h, label, tt.Texts())
			}
			r := rs[len(rs)-1]
			if r.Y < 0 || r.Y+r.H > float32(h) {
				t.Errorf("h=%d: %s at y %.0f..%.0f, outside the %d-tall window", h, label, r.Y, r.Y+r.H, h)
			}
		}
		if dir := os.Getenv("ALMA_SETTINGS_SHOTS"); dir != "" {
			var buf bytes.Buffer
			png.Encode(&buf, tt.Image())
			os.WriteFile(filepath.Join(dir, "prompts-long-"+strconv.Itoa(h)+".png"), buf.Bytes(), 0o644)
		}
		if t.Failed() {
			continue
		}
		rs := tt.FindAll("Cancel")
		r := rs[len(rs)-1]
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		frames(40)
		if st.dialogOpen {
			t.Errorf("h=%d: Cancel did not close the dialog", h)
		}
	}
}
