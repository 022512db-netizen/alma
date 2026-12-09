package server

import (
	"os"
	"strconv"
	"strings"
)

// subagentEnv tells Node that built-in subagent loops (the Task tool) run in
// Go. They need Go turns, whose runner owns the models; ALMA_NODE_SUBAGENT=1
// keeps them in Node.
const subagentEnv = "ALMA_GO_SUBAGENT_URL"

func subagentChildEnv(env []string, goTurns bool, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, subagentEnv+"=") {
			out = append(out, kv)
		}
	}
	if goTurns && os.Getenv("ALMA_NODE_SUBAGENT") != "1" {
		out = append(out, subagentEnv+"=http://127.0.0.1:"+strconv.Itoa(port))
	}
	return out
}

// shellsEnv tells Node where the background shells Go's native Bash started
// are read and killed (turns.ShellNodePath): a later Node turn — the
// background resume above all — reads them there (X: @JonahFu).
const shellsEnv = "ALMA_GO_SHELLS_URL"

func shellsChildEnv(env []string, goTurns bool, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, shellsEnv+"=") {
			out = append(out, kv)
		}
	}
	if goTurns {
		out = append(out, shellsEnv+"=http://127.0.0.1:"+strconv.Itoa(port))
	}
	return out
}

func hasEnv(env []string, name string) bool {
	for _, kv := range env {
		if strings.HasPrefix(kv, name+"=") {
			return true
		}
	}
	return false
}
