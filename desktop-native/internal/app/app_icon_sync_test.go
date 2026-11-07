package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAppIconDesktopRewrite(t *testing.T) {
	const in = "[Desktop Entry]\nName=Alma\nExec=/opt/Alma.AppImage %U\nIcon=alma\n\n[Desktop Action new]\nExec=x\n"
	got, ok := appDesktopRewrite(in, "/d/alma-alt1.png", false)
	want := "[Desktop Entry]\nName=Alma\nExec=/opt/Alma.AppImage %U\nIcon=/d/alma-alt1.png\nX-Alma-Original-Icon=alma\n\n[Desktop Action new]\nExec=x\n"
	if !ok || got != want {
		t.Fatalf("apply:\n%q\n%q", got, want)
	}
	if _, ok := appDesktopRewrite(got, "/d/alma-alt1.png", false); ok {
		t.Fatal("re-apply changed the entry")
	}
	back, ok := appDesktopRewrite(got, "", true)
	if !ok || back != in {
		t.Fatalf("restore:\n%q", back)
	}
	if _, ok := appDesktopRewrite(in, "", true); ok {
		t.Fatal("restore without original changed the entry")
	}
	if !appDesktopLaunches(in, []string{"/opt/Alma.AppImage"}) || appDesktopLaunches(in, []string{"/opt/Alma"}) {
		t.Fatal("launches")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.desktop"), []byte(in), 0o644)
	os.WriteFile(filepath.Join(dir, "b.desktop"), []byte("[Desktop Entry]\nExec=/opt/Other.AppImage\nIcon=o\n"), 0o644)
	if n := appIconSyncDesktop("/opt/Alma.AppImage", "/d/i.png", dir); n != 1 {
		t.Fatalf("synced %d", n)
	}
	if !appIconBundleNeedsApply(true, false, "", "s") || appIconBundleNeedsApply(false, false, "x", "s") || appIconBundleNeedsApply(true, true, "s", "s") || !appIconBundleNeedsApply(false, true, "s", "s") {
		t.Fatal("needsApply")
	}
}
