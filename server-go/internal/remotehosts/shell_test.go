package remotehosts

import (
	"strings"
	"testing"
)

// TestRemoteShellScript: buildRemoteShellArgs's script (no env) for a root
// and a command that both need quoting.
func TestRemoteShellScript(t *testing.T) {
	got := remoteShellScript("/srv/it's", `echo 'a' "$HOME"`)
	want := `export CI=1 DEBIAN_FRONTEND=noninteractive GIT_TERMINAL_PROMPT=0; cd '/srv/it'\''s' || ` +
		`{ echo 'alma: remote working directory is missing: /srv/it'\''s' >&2; exit 97; }; sh -lc 'echo '\''a'\'' "$HOME"'`
	if got != want {
		t.Errorf("script\n got %s\nwant %s", got, want)
	}
	if got := remoteShellScript("~/p", "true"); got[:len(`export CI=1 DEBIAN_FRONTEND=noninteractive GIT_TERMINAL_PROMPT=0; cd "$HOME"/'p' ||`)] !=
		`export CI=1 DEBIAN_FRONTEND=noninteractive GIT_TERMINAL_PROMPT=0; cd "$HOME"/'p' ||` {
		t.Errorf("~ root: %s", got)
	}
}

// TestRemoteShellArgs: buildRemoteShellArgs's argv for a host with a port
// and a key: buildSshArgs, the target, then one "sh -c <script>" word.
func TestRemoteShellArgs(t *testing.T) {
	h := host{target: "me@box", identity: "/k/id", port: float64(2222)}
	args := remoteShellArgs(h, "/srv", "ls")
	ssh := buildSshArgs(h)
	if strings.Join(args[:len(ssh)], "\x00") != strings.Join(ssh, "\x00") || !strings.Contains(strings.Join(ssh, " "), "-p 2222 -i /k/id") {
		t.Errorf("ssh options %q", args)
	}
	if len(args) != len(ssh)+2 || args[len(ssh)] != "me@box" {
		t.Fatalf("argv %q", args)
	}
	if want := "sh -c " + shq(remoteShellScript("/srv", "ls")); args[len(ssh)+1] != want {
		t.Errorf("remote command\n got %s\nwant %s", args[len(ssh)+1], want)
	}
}
