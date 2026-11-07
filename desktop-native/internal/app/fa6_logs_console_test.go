package app

import (
	"os"
	"testing"
)

func TestFa6IsConsoleDevNull(t *testing.T) {
	f, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Skip(err)
	}
	defer f.Close()
	if fa6IsConsole(f) {
		t.Fatal("/dev/null is not a console: the server's output would be lost")
	}
	r, err := os.CreateTemp(t.TempDir(), "log")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if fa6IsConsole(r) {
		t.Fatal("a regular file is not a console")
	}
}
