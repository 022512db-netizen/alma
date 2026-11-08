//go:build windows

package sidecar

import (
	"context"
	"fmt"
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
	fa6Kernel32         = syscall.NewLazyDLL("kernel32.dll")
	fa6GetConsoleWindow = fa6Kernel32.NewProc("GetConsoleWindow")
	fa6FreeConsole      = fa6Kernel32.NewProc("FreeConsole")
)

func fa6ConsoleWindow() uintptr {
	h, _, _ := fa6GetConsoleWindow.Call()
	return h
}

// The test binary plays both sides (before TestMain runs):
//   - SIDECAR_GUI_PARENT=1: Alma.exe, a GUI program with no console. It
//     drops its console and starts the server by the real path (StartWith).
//   - SIDECAR_CONSOLE_FILE (with SIDECAR_FAKE_SERVER=1): the server, which
//     writes down its console window before serving /api/health.
func init() {
	if os.Getenv("SIDECAR_FAKE_SERVER") == "1" {
		if f := os.Getenv("SIDECAR_CONSOLE_FILE"); f != "" {
			_ = os.WriteFile(f, []byte(strconv.FormatUint(uint64(fa6ConsoleWindow()), 10)), 0o600)
		}
		return
	}
	if os.Getenv("SIDECAR_GUI_PARENT") == "1" {
		os.Exit(fa6GUIParent())
	}
}

func fa6GUIParent() int {
	fa6FreeConsole.Call()
	if fa6ConsoleWindow() != 0 {
		return 3
	}
	port, _ := strconv.Atoi(os.Getenv("SIDECAR_TEST_PORT"))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := StartWith(ctx, Options{Port: port, DataDir: os.Getenv("SIDECAR_TEST_DATA"), Env: []string{"SIDECAR_FAKE_SERVER=1"}})
	if err != nil {
		return 4
	}
	s.Stop()
	return 0
}

// TestFa6ServerHasNoConsoleWindow starts the server as the app does, from a
// parent with no console, and checks that the server got no console window:
// the bundled Node is a console program, and without CREATE_NO_WINDOW
// Windows opened one titled runtime\alma-server.exe for the app's life.
func TestFa6ServerHasNoConsoleWindow(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	file := filepath.Join(tmp, "console")
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(),
		"SIDECAR_GUI_PARENT=1",
		"ALMA_SERVER_CMD="+exe,
		"SIDECAR_CONSOLE_FILE="+file,
		"SIDECAR_TEST_PORT="+strconv.Itoa(freePort(t)),
		"SIDECAR_TEST_DATA="+tmp,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("parent: %v %s", err, out)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("the server never ran: %v", err)
	}
	if h := strings.TrimSpace(string(b)); h != "0" {
		t.Fatalf("the server has a console window (HWND %s)", h)
	}
}

// TestFa6CommandHidesConsole: every server command carries CREATE_NO_WINDOW.
func TestFa6CommandHidesConsole(t *testing.T) {
	cmd := command(&Launch{Name: "alma-server.exe"}, 1, Options{})
	if a := cmd.SysProcAttr; a == nil || a.CreationFlags&0x08000000 == 0 || !a.HideWindow {
		t.Fatalf("SysProcAttr %s", fmt.Sprintf("%+v", a))
	}
}
