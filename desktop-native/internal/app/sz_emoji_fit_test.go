package app

import (
	"image/png"
	"os"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSzEmojiFits(t *testing.T) {
	for _, c := range []struct {
		w    float32
		want bool
	}{{30, true}, {36, true}, {0, false}, {12, false}, {90, false}, {120, false}} {
		if got := szEmojiFits(c.w, 30); got != c.want {
			t.Errorf("szEmojiFits(%v, 30) = %v, want %v", c.w, got, c.want)
		}
	}
}

// TestSzEmojiCheckKeepsSingleGlyphs measures the picker's emoji in the
// headless renderer: the plain smiley always stays, macOS hides none, and
// elsewhere only a minority (the split ZWJ sequences, the too-new ones)
// goes. SZ_EMOJI_SHOT=<file.png> saves the picker to look at.
func TestSzEmojiCheckKeepsSingleGlyphs(t *testing.T) {
	szEmojiChecked, szEmojiHidden, szEmojiAnyHidden = false, nil, false
	st := &szEmojiState{}
	tt := ui.NewTester(func(c *ui.Context) {
		szEmojiPicker(c, st, szEmojiOpts{W: 320, H: 360, Placeholder: "Search"}, func(string) {})
	}, 340, 380)
	tt.Frame()
	tt.Frame()
	if !szEmojiChecked {
		t.Fatal("never measured")
	}
	hidden := 0
	for i, h := range szEmojiHidden {
		if h {
			hidden++
			if hidden <= 12 {
				t.Logf("hidden: %q", szEmojiAll[i].s)
			}
		}
	}
	t.Logf("%s: %d of %d hidden", runtime.GOOS, hidden, len(szEmojiAll))
	if szEmojiHidden[0] {
		t.Errorf("the first emoji %q is hidden", szEmojiAll[0].s)
	}
	if runtime.GOOS == "darwin" && hidden > 0 {
		t.Errorf("macOS hid %d", hidden)
	}
	if hidden > len(szEmojiAll)/2 {
		t.Errorf("hid %d of %d", hidden, len(szEmojiAll))
	}
	if p := os.Getenv("SZ_EMOJI_SHOT"); p != "" {
		f, _ := os.Create(p)
		png.Encode(f, tt.Image())
		f.Close()
	}
}
