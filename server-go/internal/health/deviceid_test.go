package health

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The id is made once, kept, and the one Node wrote first is served
// (Discord: Been).
func TestDeviceID(t *testing.T) {
	dir := t.TempDir()
	s := &Service{DataDir: dir}
	id := s.DeviceID()
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(id) {
		t.Fatalf("id %q", id)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, DeviceIDFile)); string(b) != id {
		t.Fatalf("file %q", b)
	}
	if again := (&Service{DataDir: dir}).DeviceID(); again != id {
		t.Fatalf("a second read made %q", again)
	}
	other := t.TempDir()
	_ = os.WriteFile(filepath.Join(other, DeviceIDFile), []byte("0123456789abcdef0123\n"), 0o644)
	if got := (&Service{DataDir: other}).DeviceID(); got != "0123456789abcdef0123" {
		t.Fatalf("Node's id: %q", got)
	}
	if got := (&Service{DataDir: filepath.Join(dir, "missing", "deeper")}).DeviceID(); got != "" {
		t.Fatalf("unwritable dir: %q", got)
	}
	if got := (&Service{}).DeviceID(); got != "" {
		t.Fatalf("no dir: %q", got)
	}
}
