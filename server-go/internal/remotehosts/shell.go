package remotehosts

// A tool shell in a remote (ssh) workspace: shellManager.ts buildShellSpawn
// spawns the local ssh with buildRemoteShellArgs(hostId, root, command)
// (remoteHostService.ts). The Go turn's native Bash (turns/native_remote_bash.go)
// spawns the same argv.

import "strings"

// ShellSpawner looks the host up once (getRemoteHost: an error when it is
// gone) and returns buildRemoteShellArgs(hostId, cwd, command) for each
// command: the ssh binary (sshBin(), not yet looked up on PATH) and its args.
func (ds *Daemons) ShellSpawner(hostID, cwd string) (func(command string) (file string, args []string), error) {
	h, err := ds.host(hostID)
	if err != nil {
		return nil, err
	}
	file := sshBin()
	return func(command string) (string, []string) { return file, remoteShellArgs(*h, cwd, command) }, nil
}

// remoteShellArgs is buildRemoteShellArgs's argv after the ssh binary: the
// ssh options, the target, and the script under sh -c (whatever the
// account's login shell is).
func remoteShellArgs(h host, cwd, command string) []string {
	return append(append(buildSshArgs(h), h.target), "sh -c "+shq(remoteShellScript(cwd, command)))
}

// remoteShellScript is buildRemoteShellArgs's script with no env: the
// non-interactive exports, cd into the root (exit 97 when it is missing),
// then the command under a login sh.
func remoteShellScript(cwd, command string) string {
	exports := []string{"CI=1", "DEBIAN_FRONTEND=noninteractive", "GIT_TERMINAL_PROMPT=0"}
	return "export " + strings.Join(exports, " ") + "; " + remoteCdExpr(cwd) + " || { echo " +
		shq("alma: remote working directory is missing: "+cwd) + " >&2; exit 97; }; sh -lc " + shq(command)
}
