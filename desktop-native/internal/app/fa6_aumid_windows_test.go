//go:build windows

package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fa6StampShortcut writes the ID into a shortcut to exe, and only to one.
func TestFa6StampShortcut(t *testing.T) {
	dir := t.TempDir()
	exe, _ := os.Executable()
	mine, other := filepath.Join(dir, "Alma.lnk"), filepath.Join(dir, "Other.lnk")
	ps := `$sh = New-Object -ComObject WScript.Shell
$l = $sh.CreateShortcut('` + mine + `'); $l.TargetPath = '` + exe + `'; $l.Save()
$l = $sh.CreateShortcut('` + other + `'); $l.TargetPath = 'C:\Windows\notepad.exe'; $l.Save()`
	if out, err := exec.Command("powershell", "-NoProfile", "-Command", ps).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if r, _, _ := fa6CoInitializeEx.Call(0, 2); int32(r) >= 0 {
		defer fa6CoUninitialize.Call()
	}
	if !fa6StampShortcut(mine, exe) {
		t.Fatal("not stamped")
	}
	if fa6StampShortcut(other, exe) {
		t.Fatal("stamped a shortcut to another program")
	}
	read := `$sh = New-Object -ComObject Shell.Application
foreach ($p in '` + mine + `', '` + other + `') { $i = $sh.NameSpace((Split-Path $p)).ParseName((Split-Path -Leaf $p)); "[$($i.ExtendedProperty('System.AppUserModel.ID'))]" }`
	out, err := exec.Command("powershell", "-NoProfile", "-Command", read).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got := strings.Fields(string(out)); len(got) != 2 || got[0] != "["+fa6AppUserModelID+"]" || got[1] != "[]" {
		t.Errorf("shell reads %q", out)
	}
	// And again: already stamped.
	if !fa6StampShortcut(mine, exe) {
		t.Error("not seen as stamped")
	}
}
