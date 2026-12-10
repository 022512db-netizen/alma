package server

// G223: a thread in a remote (ssh) workspace gets its turn Node-less. Its
// nativeTools.remote block (goNativeRemoteConfig: Read, Write, Edit, Grep,
// Glob over Go's remote daemon, and Bash, BashOutput and KillShell over
// ssh) is built here, so the idle driver no longer leaves the send to
// Node; prepareTurn's local-only steps (the auto worktree, the
// pre-generation snapshot) are skipped as Node skips them. Kill switch:
// ALMA_NODE_IDLE_REMOTE=1.

import (
	"database/sql"
	"os"
	"runtime"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/secrets"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

func idleRemoteEnabled() bool { return os.Getenv("ALMA_NODE_IDLE_REMOTE") != "1" }

// idleRemoteBlock is turnprep.NativeInputs.RemoteBlock for the idle
// driver's turn (Compose asks twice: the block is read once).
func (s *Server) idleRemoteBlock(db *sql.DB) func(root, hostID string) (*nodebridge.TurnNativeRemote, string) {
	var (
		done bool
		bash *nodebridge.TurnNativeRemoteBash
		why  string
	)
	return func(root, hostID string) (*nodebridge.TurnNativeRemote, string) {
		if root == "" {
			return nil, ""
		}
		if hostID == "" {
			// Node finds the host of a path with no workspaceHostId itself.
			return nil, "a root with no workspaceHostId"
		}
		if !done {
			bash, why = s.goRemoteBash(db)
			done = true
		}
		if why != "" {
			return nil, why
		}
		return turnprep.NativeRemote(s.nodeGetenv, root, hostID, bash), ""
	}
}

// goRemoteBash is goNativeRemoteBashConfig(): nil when Node gives none
// (Windows, ALMA_GO_NATIVE_BASH=0, ALMA_NODE_REMOTE_BASH=1, stored
// secrets), why when Go cannot tell. Its env is Node's process.env, its
// scratch dir almaScratchDir().
func (s *Server) goRemoteBash(db *sql.DB) (*nodebridge.TurnNativeRemoteBash, string) {
	if runtime.GOOS == "windows" || s.nodeGetenv("ALMA_GO_NATIVE_BASH") == "0" || s.nodeGetenv("ALMA_NODE_REMOTE_BASH") == "1" {
		return nil, ""
	}
	if db == nil {
		return nil, "no database"
	}
	list, err := secrets.List(db)
	if err != nil {
		return nil, "secrets: " + err.Error()
	}
	if len(list) > 0 {
		return nil, ""
	}
	e, ok := s.nodeProcessEnv()
	if !ok {
		return nil, "Node's process.env is unknown"
	}
	home := e.get("HOME")
	if home == "" {
		if home, err = os.UserHomeDir(); err != nil {
			return nil, "no home dir"
		}
	}
	env := make(map[string]string, len(e.keys))
	for _, k := range e.keys {
		env[k] = e.m[k]
	}
	return &nodebridge.TurnNativeRemoteBash{ScratchDir: bashScratchDir(e, home), Env: env}, ""
}
