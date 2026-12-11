package server

import "strings"

// G365: a send the idle driver gives back to Node woke it as "given back:
// builder", since idleBuild's why can quote a model, a tool or an error.
// idleWhyKind names the kind instead, a fixed phrase from this table only.

// idleWhyFamilies are whys that start with a fixed phrase and go on with
// something that may come from the user (a model, a tool, an error).
var idleWhyFamilies = []struct{ prefix, kind string }{
	{"the send has ", "send shape"},
	{"lead thread", "lead thread"},
	{"retry target", "retry target"},
	{"model ", "model id"},
	{"prompt ", "prompt"},
	{"tools", "tools"},
	{"QuickChat", "quick chat"},
	{idleNoWorkspace, "no workspace path"},
	{idleAutoWorktree, "auto worktree"},
	{"analyses", "analyses"},
	{"head: ", "head"},
	{"acp: ", "acp"},
	{"turn_run: ", "turn run"},
}

// idleWhyHeads are whole whys, or the part before ":", " (" or ",", that
// are fixed phrases of the code.
var idleWhyHeads = map[string]bool{
	"off": true, "request build off": true, "no turn_tools frame in Go": true, "no analyses in Go": true,
	"no local bridge": true, "no threads service or turn runner": true, "no database": true,
	"no entered send": true, "stopped during prepare": true, "no request build": true,
	"a remote workspace": true, "ephemeralContext": true, "frame not an object": true, "no data": true,
	"source": true, "Node owns the MCP connections": true, "frame": true, "messages": true,
	"settings": true, "thread row": true, "row": true, "row message": true, "thread metadata": true,
	"workspace row": true, "thread tools": true,
}

func idleWhyKind(why string) string {
	for _, f := range idleWhyFamilies {
		if strings.HasPrefix(why, f.prefix) {
			return f.kind
		}
	}
	head := why
	for _, sep := range []string{":", " (", ","} {
		if i := strings.Index(head, sep); i >= 0 {
			head = head[:i]
		}
	}
	if idleWhyHeads[head] {
		return head
	}
	return ""
}
