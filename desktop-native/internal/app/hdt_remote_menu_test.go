package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The keys this computer keeps have stand-ins, as on the iPad.
func TestHdtRemoteSubstitutes(t *testing.T) {
	for _, c := range []struct {
		k    herdr.KeyPress
		want string
	}{
		{herdr.KeyPress{Key: "Tab", Code: "Tab", Alt: true}, "cmd+tab"},
		{herdr.KeyPress{Key: "Tab", Code: "Tab", Alt: true, Shift: true}, "cmd+shift+tab"},
		{herdr.KeyPress{Key: " ", Code: "Space", Meta: true, Ctrl: true}, "cmd+space"},
		{herdr.KeyPress{Key: "ArrowLeft", Code: "ArrowLeft", Meta: true}, "cmd+left"},
	} {
		if got := hdtRemoteSubstitute(hdtRemoteKeyName(c.k)); got != c.want {
			t.Errorf("%+v: %q, want %q", c.k, got, c.want)
		}
	}
	if q := hdtRemoteQuality(hdtRemoteQualityID()); q == nil {
		t.Fatal("no default preset")
	}
}
