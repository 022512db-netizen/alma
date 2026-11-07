//go:build e2e

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// u2E2ESeed is the one thread u2-out/sel/sel-ref.mjs imports.
const u2E2ESeed = `{"threads":[{"id":"u2-a","title":"Alignment notes","model":"fake:fake-1","metadata":{"activePath":["u2-a1","u2-a2"]},"createdAt":"2026-10-30T11:00:00.000Z","updatedAt":"2026-10-30T11:00:20.000Z","messages":[
 {"id":"u2-a1","role":"user","parts":[{"type":"text","text":"Check the inputs."}],"_parentId":null,"_depth":0,"_metadata":{},"_createdAt":"2026-10-30T11:00:00.000Z"},
 {"id":"u2-a2","role":"assistant","parts":[{"type":"text","text":"They look right.","state":"done"}],"_parentId":"u2-a1","_depth":1,"_metadata":{"model":"fake:fake-1"},"_createdAt":"2026-10-30T11:00:04.000Z"}]}]}`

// TestE2EU2Sel shoots the PlainSelection inputs with typed text selected
// (select-all): the command palette, the sidebar's inline rename and the
// settings sidebar search; light and dark, as sel-ref.mjs shoots Electron.
func TestE2EU2Sel(t *testing.T) {
	a, p, tt, _ := msgE2EStart(t, u2E2ESeed)
	defer a.Close()
	st := ui.NewTester(a.SettingsView, 980, 740)
	st.SetScale(2)
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		st.SetDark(scheme == "dark")
		a.openThread("u2-a")
		p.until(t, "thread", 10*time.Second, tt, func() bool {
			ts := a.states["u2-a"]
			return ts != nil && ts.data != nil && len(ts.data.Messages) == 2
		})
		tt.Move(640, 20)
		tt.Advance(900 * time.Millisecond)

		// Command palette.
		tt.Key(ui.Super, ui.KeyF)
		tt.Frame()
		tt.Advance(700 * time.Millisecond)
		shot(t, tt, scheme+"-u2-pal-ph")
		tt.Type("settings")
		tt.Advance(1200 * time.Millisecond)
		tt.Key(ui.Super, ui.KeyA)
		tt.Advance(300 * time.Millisecond)
		shot(t, tt, scheme+"-u2-pal-sel")
		tt.Key(0, ui.KeyEscape)
		tt.Advance(600 * time.Millisecond)

		// Sidebar rename: double-click the title.
		if r, ok := tt.Find("Alignment notes"); ok {
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		}
		tt.Advance(500 * time.Millisecond)
		if a.renaming != "u2-a" {
			t.Errorf("%s: rename did not start", scheme)
			a.renaming, a.renameText = "u2-a", "Alignment notes"
			tt.Advance(100 * time.Millisecond)
		}
		tt.Key(ui.Super, ui.KeyA)
		tt.Move(640, 20)
		tt.Advance(700 * time.Millisecond)
		shot(t, tt, scheme+"-u2-rename-sel")
		tt.Key(0, ui.KeyEscape)
		tt.Advance(300 * time.Millisecond)

		// Settings sidebar search.
		a.sw.tab, a.settingsTab = "general", "general"
		st.Move(600, 700)
		st.Advance(1500 * time.Millisecond)
		st.ClickAt(60, 58)
		st.Type("font")
		st.Advance(600 * time.Millisecond)
		st.Key(ui.Super, ui.KeyA)
		st.Advance(400 * time.Millisecond)
		shot(t, st, scheme+"-u2-sset-sel")
		st.Key(ui.Super, ui.KeyA)
		st.Key(0, ui.KeyBackspace)
		st.Advance(300 * time.Millisecond)
	}
}
