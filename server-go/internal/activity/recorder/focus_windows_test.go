//go:build windows

package recorder

import (
	"os"
	"testing"
)

func TestFrontmostAppNative(t *testing.T) {
	name, ok, err := frontmostAppNative()
	if !ok || err != nil {
		t.Fatalf("native probe: %q %v %v", name, ok, err)
	}
	t.Logf("front app: %q", name) // "" over ssh: no desktop, no foreground window
	if got := processSnapshotName(uint32(os.Getpid())); got == "" {
		t.Fatal("this process is not in the process list")
	}
	if got := processImageName(uint32(os.Getpid())); got == "" {
		t.Fatal("this process's image name is unreadable")
	}
	if trimExe("Code.EXE") != "Code" || trimExe("a.b") != "a.b" {
		t.Fatal("trimExe")
	}
}
