package turns

// Native Bash, BashOutput and KillShell in a remote (ssh) workspace.
// shellManager.ts buildShellSpawn runs a remote workspace's command through
// the LOCAL ssh binary (buildRemoteShellArgs), so everything after the spawn
// (streaming, the 200 000-character caps, timeouts, the process-group kill,
// auto-promotion, background shells) is what native_bash.go already does for
// a local shell. What differs, as in Node:
//   - the spawn: ssh with buildRemoteShellArgs's argv, cwd almaScratchDir(),
//     env Node's process.env (no ALMA_* extras, no RTK, no stored secrets:
//     Node sends no remote Bash config when secrets exist);
//   - no PR detection (bash.ts skips it when getWorkspaceHostId() is set).
// A host Go cannot find, or an ssh not on that env's PATH, goes to Node.
// Windows stays in Node (Node sends no config there).

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// RemoteShell is the remote host lookup behind a remote Bash
// (remotehosts.Daemons.ShellSpawner).
type RemoteShell interface {
	ShellSpawner(hostID, cwd string) (func(command string) (file string, args []string), error)
}

// remoteBashKind: the kinds a remote workspace's Bash config covers.
func remoteBashKind(kind string) bool {
	return kind == "Bash" || kind == "BashOutput" || kind == "KillShell"
}

// nativeRemoteBashFor: the remote workspace a Bash-family call of kind runs
// in (nil: none, or Node's).
func nativeRemoteBashFor(nt *nodebridge.TurnNativeTools, fs RemoteFS, kind string) *nodebridge.TurnNativeRemote {
	r := nt.Remote
	if r == nil || r.Bash == nil || fs == nil || runtime.GOOS == "windows" || nt.Root != "" || !remoteBashKind(kind) || r.HostID == "" ||
		!strings.HasPrefix(r.Root, "/") {
		return nil
	}
	if _, ok := fs.(RemoteShell); !ok {
		return nil
	}
	for _, k := range r.Kinds {
		if k == kind {
			return r
		}
	}
	return nil
}

// remoteBashSpawner: buildShellSpawn's remote branch for this workspace, or
// false (Node runs it) when the host or ssh cannot be found.
func remoteBashSpawner(fs RemoteFS, r *nodebridge.TurnNativeRemote) (func(command string) bashSpawn, bool) {
	rs, ok := fs.(RemoteShell)
	if !ok || r.Bash == nil {
		return nil, false
	}
	argv, err := rs.ShellSpawner(r.HostID, r.Root)
	if err != nil {
		return nil, false
	}
	file, _ := argv("")
	path, ok := lookPathEnv(file, r.Bash.Env)
	if !ok {
		return nil, false
	}
	env := bashEnvList(r.Bash.Env)
	scratch := r.Bash.ScratchDir
	return func(command string) bashSpawn {
		_, args := argv(command)
		return bashSpawn{file: path, args: args, cwd: scratch, env: env}
	}, true
}

// lookPathEnv is libuv's execvp: a file with a slash as given, else the
// first executable regular file along the child env's PATH (spawn's env,
// not this process's). Anything relative goes to Node.
func lookPathEnv(file string, env map[string]string) (string, bool) {
	if file == "" {
		return "", false
	}
	if strings.Contains(file, "/") {
		return file, filepath.IsAbs(file)
	}
	pathVar, ok := env["PATH"]
	if !ok {
		return "", false
	}
	for _, dir := range strings.Split(pathVar, ":") {
		if !filepath.IsAbs(dir) {
			return "", false // relative to the spawn's cwd: Node's call
		}
		p := filepath.Join(dir, file)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 {
			return p, true
		}
	}
	return "", false
}
