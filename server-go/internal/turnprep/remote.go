package turnprep

import (
	"strings"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// remoteToolSwitches is GO_REMOTE_TOOL_SWITCHES (server.ts): the remote
// file tools Go runs, each with the switch that keeps it in Node.
var remoteToolSwitches = [][2]string{
	{"Read", "ALMA_NODE_REMOTE_READ"},
	{"Write", "ALMA_NODE_REMOTE_WRITE"},
	{"Edit", "ALMA_NODE_REMOTE_EDIT"},
	{"EditHashline", "ALMA_NODE_REMOTE_EDIT"},
	{"Grep", "ALMA_NODE_REMOTE_GREP"},
	{"Glob", "ALMA_NODE_REMOTE_GLOB"},
}

// NativeRemote is goNativeRemoteConfig(root, hostId).remote, with bash
// goNativeRemoteBashConfig() (nil: none): nil when Node gives none (no
// root or host, a root not absolute on the host, ALMA_NODE_REMOTE_TOOLS=1,
// no kind left).
func NativeRemote(getenv func(string) string, root, hostID string, bash *nodebridge.TurnNativeRemoteBash) *nodebridge.TurnNativeRemote {
	if root == "" || hostID == "" || !strings.HasPrefix(root, "/") || getenv("ALMA_NODE_REMOTE_TOOLS") == "1" {
		return nil
	}
	kinds := []string{}
	for _, sw := range remoteToolSwitches {
		if getenv(sw[1]) != "1" {
			kinds = append(kinds, sw[0])
		}
	}
	if bash != nil {
		kinds = append(kinds, "Bash", "BashOutput", "KillShell")
	}
	if len(kinds) == 0 {
		return nil
	}
	return &nodebridge.TurnNativeRemote{Root: root, HostID: hostID, Kinds: kinds, Bash: bash}
}
