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

func hasEnv(env []string, name string) bool {
	for _, kv := range env {
		if strings.HasPrefix(kv, name+"=") {
			return true
		}
	}
	return false
}
