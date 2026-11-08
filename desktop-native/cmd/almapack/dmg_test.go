package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// TestMakeDMGLayout: the disk image shows the app beside an Applications
// link, with mygo's Finder layout and the app's icon as the volume's.
func TestMakeDMGLayout(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("hdiutil is macOS-only")
	}
	dir := t.TempDir()
	app := filepath.Join(dir, "Alma.app")
	res := filepath.Join(app, "Contents", "Resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte("<plist/>"), 0o644)
	os.WriteFile(filepath.Join(res, "AppIcon.icns"), []byte("icns"), 0o644)
	dmg := filepath.Join(dir, "alma.dmg")
	if err := makeDMG(app, dmg); err != nil {
		t.Fatal(err)
	}
	mnt := filepath.Join(dir, "mnt")
	os.Mkdir(mnt, 0o755)
	disk, err := hdiutilAttach("-readonly", "-noverify", "-noautoopen", "-nobrowse", "-mountpoint", mnt, dmg)
	if err != nil {
		t.Fatal(err)
	}
	defer exec.Command("/usr/bin/hdiutil", "detach", "-force", disk).Run()
	if l, err := os.Readlink(filepath.Join(mnt, "Applications")); err != nil || l != "/Applications" {
		t.Errorf("Applications link = %q, %v", l, err)
	}
	for _, f := range []string{"Alma.app/Contents/Info.plist", ".DS_Store", ".VolumeIcon.icns"} {
		if !exists(filepath.Join(mnt, f)) {
			t.Errorf("image lacks %s", f)
		}
	}
	want, _ := dsStore(dmgRecords("Alma.app"))
	if got, _ := os.ReadFile(filepath.Join(mnt, ".DS_Store")); string(got) != string(want) {
		t.Error(".DS_Store is not mygo's layout")
	}
}
