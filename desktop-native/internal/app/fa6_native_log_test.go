package app

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestFa6NativeLogFatalReachesCrashLog(t *testing.T) {
	crash := filepath.Join(t.TempDir(), "main-crash.log")
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)
	fn := fa6NativeLog(crash)
	fn(false, "Gtk-WARNING: harmless")
	fn(true, "WebKit-ERROR: Unable to fork a new child process: Resource temporarily unavailable")
	if !strings.Contains(buf.String(), "[native] Gtk-WARNING: harmless") || !strings.Contains(buf.String(), "[native] WebKit-ERROR: Unable to fork") {
		t.Errorf("log: %q", buf.String())
	}
	b, err := os.ReadFile(crash)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if strings.Contains(got, "harmless") {
		t.Errorf("a warning went to the crash log: %q", got)
	}
	if !strings.Contains(got, " pid="+strconv.Itoa(os.Getpid())+" ") || !strings.Contains(got, "native fatal: WebKit-ERROR: Unable to fork a new child process: Resource temporarily unavailable\n") {
		t.Errorf("crash log: %q", got)
	}
}
