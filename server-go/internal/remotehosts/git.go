package remotehosts

// Git in a remote (ssh) workspace: gitService.ts runs every git command of a
// workspace on a remote host as buildRemoteGitArgs(hostId, cwd, args)
// (remoteHostService.ts) with no local cwd. The Go git routes spawn the same
// argv (G378).

import "strings"

// GitSpawner looks the host up once (getRemoteHost: an error when it is
// gone) and returns buildRemoteGitArgs(hostId, cwd, args) for each git
// command: the ssh binary (sshBin(), not yet looked up on PATH) and its args.
func (ds *Daemons) GitSpawner(hostID, cwd string) (func(args []string) (file string, argv []string), error) {
	h, err := ds.host(hostID)
	if err != nil {
		return nil, err
	}
	file := sshBin()
	return func(args []string) (string, []string) { return file, remoteGitArgs(*h, cwd, args) }, nil
}

// remoteGitArgs is buildRemoteGitArgs's argv after the ssh binary.
func remoteGitArgs(h host, cwd string, args []string) []string {
	return append(append(buildSshArgs(h), h.target), "sh -c "+shq(remoteGitScript(cwd, args)))
}

// remoteGitScript: no prompts, cd into the workspace (exit 96 when it is
// missing), then git with each argument quoted.
func remoteGitScript(cwd string, args []string) string {
	q := make([]string, len(args))
	for i, a := range args {
		q[i] = shq(a)
	}
	return "export GIT_TERMINAL_PROMPT=0; " + remoteCdExpr(cwd) + " || exit 96; exec git " + strings.Join(q, " ")
}
