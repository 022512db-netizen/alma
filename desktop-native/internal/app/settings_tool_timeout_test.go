package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Settings → Network → AI Generation Timeouts → Tool model timeout: found by
// the search, 0 until set, and saved in ms (Discord: saber_er).
func TestSettingsToolModelTimeout(t *testing.T) {
	sh := newSettingsHarness(t, "general", 1200)
	sh.frames(20)
	sh.tt.Key(0, ui.KeySlash)
	sh.frames(2)
	sh.tt.Type("tool model timeout")
	sh.frames(10)
	if len(sh.a.sw.srch.hits) == 0 || sh.a.sw.srch.hits[0].tab != "network" {
		t.Fatalf("hits for tool model timeout: %q", sh.tt.Texts())
	}
	sh.tt.Key(0, ui.KeyEnter)
	sh.frames(20)
	const path = "network.toolModelTimeout"
	if got := sh.a.sw.num(path); got != 0 {
		t.Fatalf("unset it is %v", got)
	}
	r, ok := sh.tt.Find("Tool model timeout (seconds)")
	if !ok {
		t.Fatalf("no field: %q", sh.tt.Texts())
	}
	before := sh.putCount()
	sh.tt.ClickAt(r.X+30, r.Y+r.H+20)
	sh.frames(3)
	sh.tt.Key(ui.Cmd, ui.KeyA)
	sh.tt.Type("90")
	sh.frames(3)
	wtdShot(t, sh.tt, "settings-tool-timeout")
	sh.tt.Key(0, ui.KeyTab)
	sh.waitPut(t, before+1)
	if got := sh.a.sw.num(path); got != 90000 {
		t.Fatalf("90 s is saved as %v ms", got)
	}
}
