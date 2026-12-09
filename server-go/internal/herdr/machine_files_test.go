package herdr

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runSh(t *testing.T, line string) (int, []byte) {
	t.Helper()
	out, err := exec.Command("/bin/sh", "-c", line).Output()
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode(), out
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, out
}

// A machine's folder is listed folders first, hidden entries too, odd
// names intact; a file is printed whole, a missing or too large one told.
func TestMachineFilesScripts(t *testing.T) {
	d := t.TempDir()
	for _, f := range []string{"b.txt", "A.md", ".env", "it's a file"} {
		if err := os.WriteFile(filepath.Join(d, f), []byte("hello "+f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(d, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, out := runSh(t, MachineListScript(d))
	if code != 0 {
		t.Fatalf("list exit %d", code)
	}
	got := ParseMachineList(out)
	want := []MachineEntry{{"src", true}, {".env", false}, {"A.md", false}, {"b.txt", false}, {"it's a file", false}}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if code, out := runSh(t, MachineListScript(t.TempDir())); code != 0 || len(ParseMachineList(out)) != 0 {
		t.Fatalf("empty folder: %d %q", code, out)
	}
	if code, _ := runSh(t, MachineListScript(filepath.Join(d, "nope"))); code != 3 {
		t.Fatalf("missing folder exit %d", code)
	}
	if code, out := runSh(t, MachineReadScript(filepath.Join(d, "it's a file"), 100)); code != 0 || string(out) != "hello it's a file" {
		t.Fatalf("read: %d %q", code, out)
	}
	if code, _ := runSh(t, MachineReadScript(filepath.Join(d, "b.txt"), 3)); code != 4 {
		t.Fatalf("too large exit %d", code)
	}
	if code, _ := runSh(t, MachineReadScript(filepath.Join(d, "src"), 100)); code != 3 {
		t.Fatalf("folder read exit %d", code)
	}
}
