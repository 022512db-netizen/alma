package app

import (
	"strings"
	"testing"
)

// The widget page paints the chat background itself, so on Windows nothing
// the window showed before its first web view shows through its gaps.
func TestGenuiPagePaintsBackground(t *testing.T) {
	for _, retro := range []string{"", "win98"} {
		doc := bpgShellDoc(bpgThemeSnap{vars: ":root{--background:#fff}", retro: retro})
		i := strings.Index(doc, "html { background: var(--background); }")
		if i < 0 {
			t.Fatalf("retro=%q: page leaves its background transparent", retro)
		}
		if j := strings.LastIndex(doc, "html { background: transparent"); j > i {
			t.Errorf("retro=%q: a later rule makes the page transparent again", retro)
		}
	}
}
