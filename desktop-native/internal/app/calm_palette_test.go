package app

import (
	"bytes"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The default palettes stay quiet: no colour a status letter, a diff row
// or a surface wears is a loud, saturated one. Primary and destructive are
// Magpie's indigo and red, its only strong colours (app.css --accent, --red).
func TestCalmPalettes(t *testing.T) {
	sat := func(c ui.Color) float32 {
		r, g, b := float32(c.R)/255, float32(c.G)/255, float32(c.B)/255
		return max(r, g, b) - min(r, g, b) // chroma: Tailwind's 500s are 0.6–0.85
	}
	for _, p := range []*theme.Palette{theme.Light(), theme.Dark()} {
		for name, c := range map[string]ui.Color{"accent": p.Accent, "border": p.Border, "background": p.Background, "card": p.Card, "sidebar": p.Sidebar} {
			if s := sat(c); s > 0.36 {
				t.Errorf("dark=%v %s %v saturation %.2f", p.Dark, name, c, s)
			}
		}
		for name, c := range map[string]ui.Color{"primary": p.Primary, "destructive": p.Destructive} {
			if s := sat(c); s > 0.65 {
				t.Errorf("dark=%v %s %v saturation %.2f", p.Dark, name, c, s)
			}
		}
	}
	for name, c := range map[string]ui.Color{"green": artGGreen500, "red": artGRed500, "yellow": artGYellow500, "blue": artGBlue500, "rose": artGRose500, "emerald": artGEmerald500} {
		if s := sat(c); s > 0.36 {
			t.Errorf("git %s %v saturation %.2f", name, c, s)
		}
	}
	for _, pal := range []*[artRCount]string{&artCodeLight, &artCodeDark} {
		for i, h := range pal {
			if s := sat(ui.Hex(h)); s > 0.36 {
				t.Errorf("code role %d %s saturation %.2f", i, h, s)
			}
		}
	}
}

// Shots of the Commit tab with a commit's detail open, light and dark,
// into $ALMA_SETTINGS_SHOTS.
func TestCalmPaletteShots(t *testing.T) {
	dir := os.Getenv("ALMA_SETTINGS_SHOTS")
	if dir == "" {
		t.Skip("ALMA_SETTINGS_SHOTS not set")
	}
	for _, dark := range []bool{false, true} {
		a, tt := narrowApp(t, 1400, true)
		tt.SetDark(dark)
		s := a.artS()
		s.wsID, s.threadID = "w1", a.artOwner()
		s.tab = artTabCommit
		tt.Frame()
		br := "main"
		st := &s.gitp
		st.status = &api.ArtGitStatus{IsGitRepo: true, Branch: &br, Ahead: 1,
			Unstaged: []api.ArtGitChange{{Path: "src/main.ts", Status: "M"}, {Path: "src/new.ts", Status: "A"}, {Path: "README.md", Status: "D"}}}
		st.statusBusy, st.histBusy, st.histLoaded = true, true, true
		st.commits = []api.ArtGitCommit{
			{Hash: "a1b2c3d4", ShortHash: "a1b2c3d", Message: "Add bye helper", Author: "yetone", Date: time.Now().Add(-time.Hour).Format(time.RFC3339)},
			{Hash: "e5f6a7b8", ShortHash: "e5f6a7b", Message: "Initial commit", Author: "yetone", Date: time.Now().Add(-48 * time.Hour).Format(time.RFC3339)},
		}
		d := &api.ArtGitCommitDetail{ArtGitCommit: st.commits[0], Diff: `diff --git a/src/main.ts b/src/main.ts
index 1111111..2222222 100644
--- a/src/main.ts
+++ b/src/main.ts
@@ -1,6 +1,8 @@
 import { greet } from "./greet";
-export function hello(name: string) {
-  return "hello " + name;
+export function hello(name: string): string {
+  return ` + "`hello ${name}`" + `;
 }
+
+export const bye = (name: string) => "bye " + name;
 console.log(hello("world"));
`}
		d.Stats.FilesChanged, d.Stats.Additions, d.Stats.Deletions = 1, 4, 2
		st.selCommit, st.detailFor, st.detail = d.Hash, d.Hash, d
		for i := 0; i < 6; i++ {
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
		}
		var b bytes.Buffer
		png.Encode(&b, tt.Image())
		name := "calm-light"
		if dark {
			name = "calm-dark"
		}
		os.WriteFile(dir+"/"+name+".png", b.Bytes(), 0o644)
	}
}
