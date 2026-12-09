//go:build linux && (amd64 || arm64)

package mygo

import (
	"net"
	"os/exec"
	"path/filepath"
	"testing"
)

// The relaunch command waits, then runs the app with its arguments while
// the compositor's socket is there, and nothing once it is gone.
func TestDisplayLostArgsRunTheAppWhileTheCompositorIsThere(t *testing.T) {
	old := displayLostDelay
	displayLostDelay = 0
	defer func() { displayLostDelay = old }()
	dir := t.TempDir()
	sock := filepath.Join(dir, "wayland-0")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skip(err)
	}
	out, err := exec.Command("/bin/sh", displayLostArgs(sock, "/bin/echo", []string{"--hidden", "a b"})...).Output()
	if err != nil || string(out) != "--hidden a b\n" {
		t.Errorf("with the socket: %q, %v", out, err)
	}
	ln.Close()
	out, err = exec.Command("/bin/sh", displayLostArgs(sock, "/bin/echo", []string{"x"})...).Output()
	if err != nil || len(out) != 0 {
		t.Errorf("socket gone: %q, %v; want nothing run", out, err)
	}
}
