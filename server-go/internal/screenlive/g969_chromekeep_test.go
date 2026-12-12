package screenlive

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// #969: the Mac's own menu bar and Dock settings are kept on disk while a
// phone has them changed, so a quit or crash mid-session is put right at
// the next start; a clean Restore removes the file.
func TestG969ChromeKeptOnDisk(t *testing.T) {
	bp := func(b bool) *bool { return &b }
	file := filepath.Join(t.TempDir(), "sub", "screen-mac-chrome.json")

	mac := &d1Chrome{menuHidden: false, dockHidden: true}
	c := NewMacChromeControl(mac.run, mac.read).KeepIn(file)
	if err := c.RestoreLeftover(); err != nil || len(mac.scripts) != 0 {
		t.Fatalf("no file: %v %v", err, mac.scripts)
	}
	if _, err := c.Set(MacChromeWant{Dock: bp(true)}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(file)
	if err != nil || string(b) != `{"menuBar":true,"dock":false}` {
		t.Fatalf("kept %q %v", b, err)
	}
	// A second change keeps the first original.
	if _, err := c.Set(MacChromeWant{MenuBar: bp(false)}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != `{"menuBar":true,"dock":false}` {
		t.Fatalf("rewritten %q", b)
	}
	// While a phone has them, a leftover restore leaves them alone.
	n := len(mac.scripts)
	if err := c.RestoreLeftover(); err != nil || len(mac.scripts) != n {
		t.Fatalf("live session restored: %v", mac.scripts[n:])
	}

	// Alma quits mid-session: a new control finds the file and puts them back.
	c2 := NewMacChromeControl(mac.run, mac.read).KeepIn(file)
	if err := c2.RestoreLeftover(); err != nil {
		t.Fatal(err)
	}
	if mac.menuHidden || !mac.dockHidden {
		t.Fatalf("not put back: %+v", mac)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file left: %v", err)
	}
	n = len(mac.scripts)
	c2.RestoreLeftover()
	if len(mac.scripts) != n {
		t.Fatal("put back twice")
	}

	// A clean session removes the file at Restore.
	c3 := NewMacChromeControl(mac.run, mac.read).KeepIn(file)
	c3.Set(MacChromeWant{Dock: bp(true)})
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	if err := c3.Restore(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file left after Restore: %v", err)
	}

	// A failed put-back keeps the file for the next start; a bad file goes.
	os.WriteFile(file, []byte(`{"menuBar":false,"dock":true}`), 0o644)
	failing := NewMacChromeControl(func(context.Context, string) (string, error) { return "", errors.New("not allowed") }, mac.read).KeepIn(file)
	if err := failing.RestoreLeftover(); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("file dropped after a failure: %v", err)
	}
	os.WriteFile(file, []byte(`nope`), 0o644)
	n = len(mac.scripts)
	if err := c2.RestoreLeftover(); err != nil || len(mac.scripts) != n {
		t.Fatalf("bad file ran: %v", err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("bad file left: %v", err)
	}
}
