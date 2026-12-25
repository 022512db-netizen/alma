//go:build windows

package remoteacp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsShellHelpers(t *testing.T) {
	if !isWSLBashShim(`C:\Windows\System32\bash.exe`) {
		t.Fatal("expected system32 bash.exe to be detected as WSL shim")
	}
	if !isWSLBashShim(`C:\Users\u\AppData\Local\Microsoft\WindowsApps\bash.exe`) {
		t.Fatal("expected WindowsApps bash.exe to be detected as WSL shim")
	}
	if isWSLBashShim(`C:\Program Files\Git\usr\bin\bash.exe`) {
		t.Fatal("did not expect Git Bash to be marked as WSL shim")
	}

	tmpGit := filepath.Join(t.TempDir(), "Git")
	usrBin := filepath.Join(tmpGit, "usr", "bin")
	mingwBin := filepath.Join(tmpGit, "mingw64", "bin")
	_ = os.MkdirAll(usrBin, 0o755)
	_ = os.MkdirAll(mingwBin, 0o755)
	fakeBash := filepath.Join(usrBin, "bash.exe")
	_ = os.WriteFile(fakeBash, []byte(""), 0o644)

	env := augmentShellEnv([]string{"PATH=C:\\Windows\\System32"}, "git-bash", fakeBash)
	envStr := strings.Join(env, "\n")
	if !strings.Contains(envStr, "MSYS_NO_PATHCONV=1") || !strings.Contains(envStr, "MSYS2_ARG_CONV_EXCL=*") {
		t.Fatalf("missing MSYS env flags: %v", env)
	}
	if !strings.Contains(envStr, usrBin) || !strings.Contains(envStr, mingwBin) {
		t.Fatalf("expected Git bin dirs prepended to PATH: %v", env)
	}
}
