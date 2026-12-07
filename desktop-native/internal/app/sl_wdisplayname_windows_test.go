//go:build windows

package app

import (
	"strings"
	"testing"
)

// Each monitor is named by its adapter, not "Display N" (Discord: SongRenShuo).
func TestSlwDisplayNamesAdapters(t *testing.T) {
	srcs, err := slwListSources(true, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(srcs) == 0 {
		t.Skip("no monitor in this session")
	}
	for _, s := range srcs {
		t.Logf("%s %s", s.ID, s.Name)
		if strings.HasPrefix(s.Name, "Display ") {
			t.Errorf("%s has no adapter name: %q", s.ID, s.Name)
		}
	}
	if slwAdapterName(`\\.\NOSUCHDISPLAY`) != "" {
		t.Error("a device that isn't there has a name")
	}
}
