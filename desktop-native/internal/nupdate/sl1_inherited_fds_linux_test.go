//go:build linux

package nupdate

import (
	"os/exec"
	"strconv"
	"syscall"
	"testing"
)

// TestKeepInheritedFDs: a pipe end inherited without close-on-exec, as
// the AppImage runtime's keepalive pipe is, reaches a child before the
// sweep and not after it, while Alma itself keeps it open.
func TestKeepInheritedFDs(t *testing.T) {
	var p [2]int
	if err := syscall.Pipe2(p[:], 0); err != nil { // no O_CLOEXEC, as runtime.c's pipe()
		t.Fatal(err)
	}
	defer syscall.Close(p[0])
	defer syscall.Close(p[1])
	childSees := func(fd int) bool {
		return exec.Command("/bin/sh", "-c", "[ -e /proc/self/fd/"+strconv.Itoa(fd)+" ]").Run() == nil
	}
	if !childSees(p[0]) {
		t.Fatalf("fd %d without close-on-exec did not reach the child: the check proves nothing", p[0])
	}
	KeepInheritedFDs()
	if childSees(p[0]) || childSees(p[1]) {
		t.Fatalf("a child still inherits the pipe (fds %d, %d) after KeepInheritedFDs", p[0], p[1])
	}
	if _, err := syscall.Write(p[1], []byte("x")); err != nil {
		t.Fatalf("Alma lost its own descriptor: %v", err)
	}
	var b [1]byte
	if n, err := syscall.Read(p[0], b[:]); n != 1 || err != nil {
		t.Fatalf("read back: %d %v", n, err)
	}
}
