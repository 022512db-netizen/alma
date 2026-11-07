package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFxPdfPage(t *testing.T) {
	prefs := filepath.Join(t.TempDir(), "ui-prefs.json")
	t.Setenv("ALMA_NATIVE_PREFS", prefs)
	artPrefsMu.Lock()
	artPrefsData = nil
	artPrefsMu.Unlock()
	t.Cleanup(func() {
		artPrefsMu.Lock()
		artPrefsData = nil
		artPrefsMu.Unlock()
	})
	if n := fxPdfPage("ws\x00a.pdf", "a.pdf"); n != 0 {
		t.Fatalf("fresh page %d", n)
	}
	fxPdfPageSave("ws\x00a.pdf", "a.pdf", 7)
	deadline := time.Now().Add(3 * time.Second)
	for {
		b, _ := os.ReadFile(prefs)
		if strings.Contains(string(b), `"alma:pdf-page:a.pdf":7`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("prefs lack the page: %s", b)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// A restart: nothing in memory, read from the file; the key is the
	// path, whatever the workspace.
	artPrefsMu.Lock()
	artPrefsData = nil
	artPrefsMu.Unlock()
	if n := fxPdfPage("ws2\x00a.pdf", "a.pdf"); n != 7 {
		t.Errorf("page after restart %d, want 7", n)
	}
}
