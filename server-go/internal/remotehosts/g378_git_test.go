package remotehosts

import (
	"strings"
	"testing"
)

// G378: buildRemoteGitArgs's argv, as remoteHostService.ts builds it.
func TestG378RemoteGitArgs(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	h := host{name: "box", target: "u@box.example.invalid", identity: "/keys/id", port: float64(2222)}
	got := remoteGitArgs(h, "~/proj it's", []string{"status", "--porcelain=v2", "a b"})
	n := len(got)
	if n < 3 || got[n-2] != "u@box.example.invalid" {
		t.Fatalf("argv %q", got)
	}
	want := `sh -c 'export GIT_TERMINAL_PROMPT=0; cd "$HOME"/'\''proj it'\''\'\'''\''s'\'' || exit 96; exec git '\''status'\'' '\''--porcelain=v2'\'' '\''a b'\'''`
	if got[n-1] != want {
		t.Fatalf("script\n%s\nwant\n%s", got[n-1], want)
	}
	if strings.Join(got[:n-2], " ") != strings.Join(buildSshArgs(h), " ") {
		t.Fatalf("ssh options %q", got[:n-2])
	}
	if s := remoteGitScript("/srv/x", nil); s != "export GIT_TERMINAL_PROMPT=0; cd '/srv/x' || exit 96; exec git " {
		t.Fatalf("%q", s)
	}
}
