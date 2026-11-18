//go:build !windows

package turns

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

type fakeRemoteShell struct {
	fakeRemoteFS
	file string
	err  error
}

func (f *fakeRemoteShell) ShellSpawner(hostID, cwd string) (func(string) (string, []string), error) {
	if f.err != nil {
		return nil, f.err
	}
	return func(command string) (string, []string) {
		return f.file, []string{"-o", "BatchMode=yes", hostID, "sh -c " + shellQuote("cd "+shellQuote(cwd)+" && sh -c "+shellQuote(command))}
	}, nil
}

// TestRemoteBashFor: which calls a remote workspace's Bash config covers.
func TestRemoteBashFor(t *testing.T) {
	fs := &fakeRemoteShell{file: "ssh"}
	cfg := func() *nodebridge.TurnNativeTools {
		return &nodebridge.TurnNativeTools{Remote: &nodebridge.TurnNativeRemote{Root: "/srv/p", HostID: "h1",
			Kinds: []string{"Read", "Bash", "BashOutput", "KillShell"}, Bash: &nodebridge.TurnNativeRemoteBash{}}}
	}
	for _, kind := range []string{"Bash", "BashOutput", "KillShell"} {
		if nativeRemoteBashFor(cfg(), fs, kind) == nil {
			t.Errorf("%s: not covered", kind)
		}
	}
	if nativeRemoteBashFor(cfg(), fs, "Read") != nil {
		t.Error("Read covered by the Bash config")
	}
	for name, mut := range map[string]func(*nodebridge.TurnNativeTools) RemoteFS{
		"no bash config": func(nt *nodebridge.TurnNativeTools) RemoteFS { nt.Remote.Bash = nil; return fs },
		"not in kinds":   func(nt *nodebridge.TurnNativeTools) RemoteFS { nt.Remote.Kinds = []string{"Read"}; return fs },
		"local root":     func(nt *nodebridge.TurnNativeTools) RemoteFS { nt.Root = "/l"; return fs },
		"tilde root":     func(nt *nodebridge.TurnNativeTools) RemoteFS { nt.Remote.Root = "~/p"; return fs },
		"no host":        func(nt *nodebridge.TurnNativeTools) RemoteFS { nt.Remote.HostID = ""; return fs },
		"no shell":       func(*nodebridge.TurnNativeTools) RemoteFS { return &fakeRemoteFS{} },
		"no client":      func(*nodebridge.TurnNativeTools) RemoteFS { return nil },
	} {
		nt := cfg()
		if f := mut(nt); nativeRemoteBashFor(nt, f, "Bash") != nil {
			t.Errorf("%s: covered", name)
		}
	}
}

// TestRemoteBashSpawn: the ssh is found on the PATH of the env Node sent,
// runs in the scratch dir with exactly that env, and its remote command is
// the spawner's.
func TestRemoteBashSpawn(t *testing.T) {
	dir := t.TempDir()
	bin, scratch, root := filepath.Join(dir, "bin"), filepath.Join(dir, "scratch"), filepath.Join(dir, "root")
	for _, d := range []string{bin, scratch, root} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ssh := "#!/bin/sh\nfor a; do last=$a; done\necho \"ssh-cwd=$(pwd -P) env=${ONLY_NODE:-unset} thread=${ALMA_THREAD_ID:-unset}\"\nexec /bin/sh -c \"$last\"\n"
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(ssh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ALMA_THREAD_ID", "go-process-env")
	r := &nodebridge.TurnNativeRemote{Root: root, HostID: "h1", Kinds: []string{"Bash"},
		Bash: &nodebridge.TurnNativeRemoteBash{ScratchDir: scratch, Env: map[string]string{"PATH": "/nonexistent:" + bin + ":/usr/bin:/bin", "ONLY_NODE": "yes"}}}
	spawn, ok := remoteBashSpawner(&fakeRemoteShell{file: "ssh"}, r)
	if !ok {
		t.Fatal("no spawner")
	}
	res, err := runBashForeground(context.Background(), spawn("pwd -P; echo \"it's\"; exit 4"), bashFgOpts{timeout: 20 * time.Second, explicit: true})
	if err != nil {
		t.Fatal(err)
	}
	rs, _ := filepath.EvalSymlinks(root)
	sc, _ := filepath.EvalSymlinks(scratch)
	if want := "ssh-cwd=" + sc + " env=yes thread=unset\n" + rs + "\nit's\n"; res.stdout != want || res.exitCode != 4 {
		t.Errorf("stdout %q stderr %q exit %d, want %q 4", res.stdout, res.stderr, res.exitCode, want)
	}

	// No ssh on that PATH, a relative PATH entry, a host lookup error: Node.
	for name, rr := range map[string]*nodebridge.TurnNativeRemote{
		"missing":  {Root: root, HostID: "h1", Bash: &nodebridge.TurnNativeRemoteBash{Env: map[string]string{"PATH": "/nonexistent"}}},
		"relative": {Root: root, HostID: "h1", Bash: &nodebridge.TurnNativeRemoteBash{Env: map[string]string{"PATH": "rel:" + bin}}},
		"no PATH":  {Root: root, HostID: "h1", Bash: &nodebridge.TurnNativeRemoteBash{Env: map[string]string{}}},
	} {
		if _, ok := remoteBashSpawner(&fakeRemoteShell{file: "ssh"}, rr); ok {
			t.Errorf("%s: Go would spawn", name)
		}
	}
	if _, ok := remoteBashSpawner(&fakeRemoteShell{err: os.ErrNotExist}, r); ok {
		t.Error("host lookup error: Go would spawn")
	}
	if p, ok := lookPathEnv(filepath.Join(bin, "ssh"), nil); !ok || p != filepath.Join(bin, "ssh") {
		t.Errorf("absolute file: %q %v", p, ok)
	}
	if _, ok := lookPathEnv("./ssh", nil); ok {
		t.Error("relative file: Go would spawn")
	}
	if !strings.HasPrefix(res.stdout, "ssh-cwd=") {
		t.Error("ssh did not run")
	}
}
