package theme

import "testing"

// AlmaIcon follows the app icon picked in Settings (Discord: Alex).
func TestAlmaIconFollowsAppIcon(t *testing.T) {
	t.Cleanup(func() { SetAppIcon("default") })
	def := AlmaIcon()
	if def == nil {
		t.Fatal("no default icon")
	}
	SetAppIcon("alt1")
	if got := AlmaIcon(); got != AppIcon("alt1") || got == def {
		t.Fatalf("alt1 picked: AlmaIcon is not the alt1 portrait")
	}
	SetAppIcon("default")
	if AlmaIcon() != def {
		t.Fatal("default picked again: AlmaIcon is not the default portrait")
	}
}
