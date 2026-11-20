package remotehosts

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestDaemonSourceMatchesNode: the embedded daemon is byte-for-byte
// electron/remote/alma-remote-daemon.mjs, so Go and Node upload the same
// file under the same version.
func TestDaemonSourceMatchesNode(t *testing.T) {
	raw, err := os.ReadFile("../../../electron/remote/alma-remote-daemon.mjs")
	if err != nil {
		t.Skipf("no Node source: %v", err)
	}
	if !bytes.Equal(raw, daemonSource) {
		t.Fatal("server-go/internal/remotehosts/alma-remote-daemon.mjs differs from electron/remote/alma-remote-daemon.mjs: copy it over")
	}
	if len(daemonVersion) != 12 {
		t.Fatalf("version %q", daemonVersion)
	}
}

// TestFindRuntimeMatchesNode: Go's daemon looks for the runtime with the
// same snippet as electron/remote/findRuntime.ts.
func TestFindRuntimeMatchesNode(t *testing.T) {
	raw, err := os.ReadFile("../../../electron/remote/findRuntime.ts")
	if err != nil {
		t.Skipf("no Node source: %v", err)
	}
	const open = "export const FIND_RUNTIME = `"
	s := string(raw)
	i := strings.Index(s, open)
	j := -1
	if i >= 0 {
		j = strings.Index(s[i:], "`;") + i
	}
	if i < 0 || j < i {
		t.Fatal("FIND_RUNTIME not found in findRuntime.ts")
	}
	if got := s[i+len(open) : j]; got != findRuntime {
		t.Fatalf("findRuntime differs from electron/remote/findRuntime.ts:\n go: %s\nnode: %s", findRuntime, got)
	}
}

// TestProvisionRuntimeMatchesNode: the same private-Node install as
// electron/remote/findRuntime.ts.
func TestProvisionRuntimeMatchesNode(t *testing.T) {
	raw, err := os.ReadFile("../../../electron/remote/findRuntime.ts")
	if err != nil {
		t.Skipf("no Node source: %v", err)
	}
	const open = "export const PROVISION_RUNTIME = `"
	s := string(raw)
	i := strings.Index(s, open)
	if i < 0 {
		t.Fatal("PROVISION_RUNTIME not found in findRuntime.ts")
	}
	rest := s[i+len(open):]
	if got := rest[:strings.Index(rest, "`;")]; got != provisionRuntime {
		t.Fatalf("provisionRuntime differs from findRuntime.ts:\n go: %s\nnode: %s", provisionRuntime, got)
	}
}

// TestFindRuntime runs the snippet on a fake host: $HOME, a PATH with no
// node, and a $SHELL whose rc files are where node comes from (Discord:
// soulz — a node set up in .bashrc/.zshrc/.bash_profile, or by a lazy nvm,
// was reported as no runtime at all).
func TestFindRuntime(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the snippet runs on the remote host's sh")
	}
	systemNode := false
	for _, c := range []string{"/usr/local/bin/node", "/opt/homebrew/bin/node", "/home/linuxbrew/.linuxbrew/bin/node", "/snap/bin/node"} {
		if _, err := os.Stat(c); err == nil {
			systemNode = true
		}
	}
	exe := func(t *testing.T, file, body string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return file
	}
	setup := func(t *testing.T) (root, home, bin string) {
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		home, bin = filepath.Join(root, "home"), filepath.Join(root, "bin")
		for _, d := range []string{home, bin} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for _, tool := range []string{"sed", "tail"} {
			where, err := exec.LookPath(tool)
			if err != nil {
				t.Skipf("no %s: %v", tool, err)
			}
			if err := os.Symlink(where, filepath.Join(bin, tool)); err != nil {
				t.Fatal(err)
			}
		}
		return root, home, bin
	}
	run := func(t *testing.T, home, bin, shell string) string {
		t.Helper()
		cmd := exec.Command("/bin/sh", "-c", findRuntime+`; printf %s "$RUNTIME"`)
		cmd.Env = []string{"HOME=" + home, "PATH=" + bin}
		if shell != "" {
			cmd.Env = append(cmd.Env, "SHELL="+shell)
		}
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("sh: %v", err)
		}
		return string(out)
	}

	t.Run("PATH first", func(t *testing.T) {
		_, home, bin := setup(t)
		node := exe(t, filepath.Join(bin, "node"), "exit 0")
		if got := run(t, home, bin, ""); got != node {
			t.Fatalf("RUNTIME = %q, want %q", got, node)
		}
	})
	t.Run("newest nvm node", func(t *testing.T) {
		_, home, bin := setup(t)
		exe(t, filepath.Join(home, ".nvm/versions/node/v18.20.0/bin/node"), "exit 0")
		newest := exe(t, filepath.Join(home, ".nvm/versions/node/v22.11.0/bin/node"), "exit 0")
		if got := run(t, home, bin, ""); got != newest {
			t.Fatalf("RUNTIME = %q, want %q", got, newest)
		}
	})
	if systemNode {
		t.Log("a system node answers before the shell: shell cases skipped")
		return
	}
	t.Run("none", func(t *testing.T) {
		root, home, bin := setup(t)
		shell := exe(t, filepath.Join(root, "shell"), `eval "$2"`)
		if got := run(t, home, bin, shell); got != "" {
			t.Fatalf("RUNTIME = %q, want none", got)
		}
	})
	t.Run("lazy nvm in the interactive shell, past rc noise", func(t *testing.T) {
		root, home, bin := setup(t)
		real := exe(t, filepath.Join(root, "custom-nvm/versions/node/v20/bin/node"), "exit 0")
		shell := exe(t, filepath.Join(root, "shell"), `echo "Welcome to the host"; printf 'no newline'; node() { [ "$1" = -p ] && echo `+real+`; }; eval "$2"`)
		if got := run(t, home, bin, shell); got != real {
			t.Fatalf("RUNTIME = %q, want %q", got, real)
		}
	})
	t.Run("PATH from the login profile", func(t *testing.T) {
		root, home, bin := setup(t)
		real := exe(t, filepath.Join(root, "linuxbrew/bin/node"), "exit 0")
		profileBin := filepath.Join(root, "profile-bin")
		exe(t, filepath.Join(profileBin, "node"), `[ "$1" = -p ] && echo `+real)
		shell := exe(t, filepath.Join(root, "shell"), `[ "$1" = -lic ] && PATH="`+profileBin+`:$PATH"; eval "$2"`)
		if got := run(t, home, bin, shell); got != real {
			t.Fatalf("RUNTIME = %q, want %q", got, real)
		}
	})
	t.Run("relative or missing path refused", func(t *testing.T) {
		root, home, bin := setup(t)
		shell := exe(t, filepath.Join(root, "shell"), `node() { echo node; }; eval "$2"`)
		if got := run(t, home, bin, shell); got != "" {
			t.Fatalf("RUNTIME = %q, want none", got)
		}
	})
}

// TestLookupHostBlankName: a host row with a blank name is named by its
// target, so no message reads `Remote host ""`.
func TestLookupHostBlankName(t *testing.T) {
	db := routetest.DB(t, schema)
	if _, err := db.Exec(`INSERT INTO "remote_hosts" ("id", "name", "ssh_target", "source", "created_at", "updated_at") VALUES ('h1', '  ', 'me@box', 'manual', 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	h, err := lookupHost(db, "h1")
	if err != nil || h == nil {
		t.Fatalf("lookupHost: %v %v", h, err)
	}
	if h.name != "me@box" {
		t.Fatalf("name = %q, want the target", h.name)
	}
	if msg := noRuntimeMessage(h.name); !strings.Contains(msg, `"me@box"`) {
		t.Fatal(msg)
	}
}
