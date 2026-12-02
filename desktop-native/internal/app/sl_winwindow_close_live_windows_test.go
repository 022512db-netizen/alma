//go:build windows

package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// TestSlwLiveCloseWindow closes a window of another process as the phone's
// x does, in a signed-in session (ALMA_SLW_LIVE, as TestSlwLive): the window
// goes and its app, whose only window it was, ends; a window already gone
// answers window_closed.
func TestSlwLiveCloseWindow(t *testing.T) {
	dir := os.Getenv("ALMA_SLW_LIVE")
	if dir == "" {
		t.Skip("ALMA_SLW_LIVE not set")
	}
	if err := slwCheckDesktop(); err != nil {
		t.Fatalf("desktop: %v", err)
	}
	tag := strconv.Itoa(os.Getpid())
	title := "Alma slw close target " + tag
	ps := filepath.Join(dir, "close-"+tag+".ps1")
	if err := os.WriteFile(ps, []byte(slwInputCoverPS), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-STA", "-File", ps, title, "260", "200")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	var id int64
	for deadline := time.Now().Add(20 * time.Second); id == 0 && time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		rows, err := slwWindows(slwWindowsRequest{})
		if err != nil {
			t.Fatalf("windows: %v", err)
		}
		for _, r := range rows {
			if r.Title == title {
				id = r.ID
			}
		}
	}
	if id == 0 {
		t.Fatalf("%q never listed", title)
	}
	if err := slwCloseWindow(id); err != nil {
		t.Fatalf("close: %v", err)
	}
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		t.Fatal("the app is still running 10s after its only window was closed")
	}
	if err := slwCloseWindow(id); err != errSlwWindowClosed {
		t.Errorf("closing it again: %v, want window_closed", err)
	}
}
