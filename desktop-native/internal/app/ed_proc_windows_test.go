//go:build windows

package app

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

var (
	edKernel32         = syscall.NewLazyDLL("kernel32.dll")
	edGetConsoleWindow = edKernel32.NewProc("GetConsoleWindow")
	edFreeConsole      = edKernel32.NewProc("FreeConsole")
)

// The test binary plays three parts (before TestMain runs):
//   - ED_GUI_PARENT: Alma.exe, a GUI program with no console, opening a
//     file in the editor the way a file link does (ED_MODE);
//   - ED_PROBE_FILE: the program it starts (the editor), which writes
//     down its console window and exits;
//   - the test, which reads what the editor wrote.
func init() {
	if f := os.Getenv("ED_PROBE_FILE"); f != "" && os.Getenv("ED_GUI_PARENT") == "" {
		h, _, _ := edGetConsoleWindow.Call()
		_ = os.WriteFile(f, []byte(strconv.FormatUint(uint64(h), 10)), 0o600)
		os.Exit(0)
	}
	if os.Getenv("ED_GUI_PARENT") == "1" {
		os.Exit(edGUIParent())
	}
}

func edGUIParent() int {
	edFreeConsole.Call()
	if h, _, _ := edGetConsoleWindow.Call(); h != 0 {
		return 3
	}
	dir, probe := os.Getenv("ED_DIR"), os.Getenv("ED_PROBE_FILE")
	// The child sees the probe file; this process stays the parent.
	os.Setenv("ED_GUI_PARENT", "")
	defer os.Setenv("ED_GUI_PARENT", "1")
	var err error
	switch os.Getenv("ED_MODE") {
	case "cmd": // a batch command with no program beside it (edNoConsole)
		err = edRun(filepath.Join(dir, "editor.cmd"))
	case "plain": // the same, started as before the fix
		err = exec.Command(filepath.Join(dir, "editor.cmd")).Start()
	case "vscode": // a file link at a line, VS Code on PATH as bin\code.cmd
		err = edOpenAt("vscode", filepath.Join(dir, "a.txt"), 3, 0)
	case "vscode-noline":
		err = edOpen("vscode", filepath.Join(dir, "a.txt"))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 4
	}
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if b, err := os.ReadFile(probe); err == nil && len(b) > 0 {
			return 0
		}
	}
	return 5
}

func edCopyFile(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestEdOpenHasNoConsoleWindow opens a file in the editor from a parent
// with no console, as Alma.exe is, and checks the editor got no console
// window (X: @Xezn_w: a CMD window flashed before VS Code). The fake VS
// Code is laid out as the real one: bin\code.cmd on PATH, Code.exe above
// it; its code.cmd would run Code.exe through cmd.exe.
func TestEdOpenHasNoConsoleWindow(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	run := func(t *testing.T, mode string) uint64 {
		t.Helper()
		dir := t.TempDir()
		vs := filepath.Join(dir, "Microsoft VS Code")
		if err := os.MkdirAll(filepath.Join(vs, "bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		edCopyFile(t, exe, filepath.Join(vs, "Code.exe"))
		batch := "@echo off\r\n\"" + exe + "\" -test.run=^$ %*\r\n"
		for _, p := range []string{filepath.Join(vs, "bin", "code.cmd"), filepath.Join(dir, "editor.cmd")} {
			if err := os.WriteFile(p, []byte(batch), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		probe := filepath.Join(dir, "console")
		cmd := exec.Command(exe, "-test.run=^$")
		cmd.Env = append(os.Environ(), "ED_GUI_PARENT=1", "ED_MODE="+mode, "ED_DIR="+dir, "ED_PROBE_FILE="+probe,
			"PATH="+filepath.Join(vs, "bin")+";"+os.Getenv("PATH"))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", mode, err, out)
		}
		b, err := os.ReadFile(probe)
		if err != nil {
			t.Fatal(err)
		}
		h, _ := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
		return h
	}
	for _, mode := range []string{"cmd", "vscode", "vscode-noline"} {
		t.Run(mode, func(t *testing.T) {
			if h := run(t, mode); h != 0 {
				t.Fatalf("the editor has console window %#x", h)
			}
		})
	}
	// The control: the batch command started as before gets a window, so
	// the probe tells one from none.
	t.Run("plain", func(t *testing.T) {
		h := run(t, "plain")
		t.Logf("started without CREATE_NO_WINDOW: console window %#x", h)
		if h == 0 {
			t.Skip("this session gives a console program no window either way: the check above proves nothing here")
		}
	})
}
