package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

const snBgNote = "<system-reminder>A background task you started has finished while you were idle:\n- bash 7f3a (exit 0): go test ./... ok\n\nRead its output before you go on.</system-reminder>"

func TestSnNoteBodies(t *testing.T) {
	for _, tc := range []struct {
		text string
		want int
	}{
		{snBgNote, 1},
		{"\n" + snBgNote + "\n\n" + snBgNote, 2},
		{"run the tests\n" + snBgNote, 0},
		{"<system-reminder>alma-picked-elements:{\"els\":[{\"l\":\"h1\"}]}</system-reminder>", 0},
		{"plain", 0},
	} {
		m := mustMsg("u", "user", tc.text, 0)
		if got := len(snNoteBodies(&m)); got != tc.want {
			t.Errorf("%q: %d notes, want %d", tc.text, got, tc.want)
		}
	}
}

// TestSnNoteShots draws a notes-only user message (the pill, no bubble),
// a note inside a bubble, and a recovery pill beside them, closed and
// open, light and dark; with $ALMA_SN_SHOTS set it writes them there.
func TestSnNoteShots(t *testing.T) {
	dir := os.Getenv("ALMA_SN_SHOTS")
	for _, mode := range []string{"light", "dark"} {
		for _, open := range []bool{false, true} {
			a, ts := liveApp()
			ts.data.Messages = []api.Message{
				mustMsg("u0", "user", "Format the drive, then rebuild dev/.", 0),
				mustMsg("a0", "assistant", "Formatting it in the background.", 1),
				mustMsg("n0", "user", snBgNote, 2),
				mustMsg("a1", "assistant", "The format finished; rebuilding the links now.", 3),
				mustMsg("u1", "user", "Thanks, and check the backup too.\n"+snBgNote, 4),
				ctWithMeta(mustMsg("r0", "user", recoveryEnvelope, 5), map[string]any{"source": "recovery", "automated": true, "isRecoveryInjected": true}),
				mustMsg("a2", "assistant", "Picked up: the backup checks out.", 6),
			}
			a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
			a.themeSetting = mode
			tt := ui.NewTester(a.View, 1100, 820)
			tt.SetScale(2)
			tt.SetDark(mode == "dark")
			ctFrames(tt, 20)
			if n := len(tt.FindAll("System note")); n < 2 {
				t.Fatalf("%s: want two System note pills, got %d: %q", mode, n, tt.Texts())
			}
			if tt.HasText("A background task you started has finished while you were idle:") {
				t.Fatalf("%s: a closed note shows its text: %q", mode, tt.Texts())
			}
			if open {
				if err := tt.Click("System note"); err != nil {
					t.Fatal(err)
				}
				ctFrames(tt, 30)
				if !strings.Contains(strings.Join(tt.Texts(), "\n"), "A background task you started has finished while you were idle:") {
					t.Fatalf("%s: the note did not open: %q", mode, tt.Texts())
				}
			}
			if dir == "" {
				continue
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, tt.Image()); err != nil {
				t.Fatal(err)
			}
			name := "sn-" + mode + map[bool]string{false: "", true: "-open"}[open] + ".png"
			if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
