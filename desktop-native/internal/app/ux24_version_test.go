package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// About's copy button puts the exact version on the clipboard and shows a
// check for a moment.
func TestUx24CopyVersion(t *testing.T) {
	a, _ := liveApp()
	p := theme.Light()
	st := &aboutPage{}
	tt := ui.NewTester(func(c *ui.Context) { a.ux24CopyVersion(c, p, st) }, 200, 60)
	tt.Frame()
	if err := tt.Click("Copy version"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != aboutVersion() {
		t.Fatalf("clipboard %q, want %q", got, aboutVersion())
	}
	if _, ok := tt.Find("Copied"); !ok {
		t.Fatal("no check after copying")
	}
	time.Sleep(ux24CopiedFor + 200*time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("Copy version"); !ok {
		t.Fatal("the check stayed")
	}
}
