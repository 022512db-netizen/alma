package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// ShipIt relaunches the updated app through
// Contents/Frameworks/Squirrel.framework/Resources/ShipIt: the stand-in is
// there, executable, and opens the app holding it.
func TestZ1SquirrelStub(t *testing.T) {
	dir := t.TempDir()
	if err := z1SquirrelStub(dir); err != nil {
		t.Fatal(err)
	}
	if err := z1SquirrelStub(dir); err != nil { // a second packaging run
		t.Fatal(err)
	}
	shipIt := filepath.Join(dir, "Squirrel.framework", "Resources", "ShipIt")
	st, err := os.Stat(shipIt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "Squirrel.framework", "Resources", "Info.plist")); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		return // no executable bits; the stub ships in macOS packages
	}
	if st.Mode().Perm()&0o111 == 0 {
		t.Fatalf("ShipIt is not executable: %v", st.Mode())
	}
	script := strings.Replace(z1ShipIt, "exec /usr/bin/open", "echo", 1)
	app := "/Applications/My Alma.app"
	out, err := exec.Command("/bin/sh", "-c", script, app+"/Contents/Frameworks/Squirrel.framework/Resources/ShipIt", "___launch___", "file:///x/").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != app {
		t.Fatalf("ShipIt opens %q, want %q", got, app)
	}
}
