package app

import "sort"

// constants/tools.ts: the built-in tools in definition order, and their
// groups in the selector's order.

type cmpToolDef struct{ key, group string }

var cmpToolDefs = []cmpToolDef{
	{"Task", "planning"}, {"TodoWrite", "planning"}, {"EnterPlanMode", "planning"},
	{"ExitPlanMode", "planning"}, {"Skill", "planning"}, {"SlashCommand", "planning"},
	{"Bash", "shell"}, {"BashOutput", "shell"}, {"KillShell", "shell"},
	{"Glob", "workspace"}, {"Grep", "workspace"}, {"Read", "workspace"},
	{"Edit", "workspace"}, {"Write", "workspace"}, {"NotebookEdit", "workspace"},
	{"WebFetch", "web"}, {"WebSearch", "web"}, {"ToolSearch", "planning"},
}

var cmpToolGroupOrder = []string{"web", "workspace", "shell", "planning"}

var cmpAllToolKeys = func() []string {
	out := make([]string, len(cmpToolDefs))
	for i, d := range cmpToolDefs {
		out[i] = d.key
	}
	return out
}()

// cmpSortToolKeys is sortToolKeys: unique, in definition order.
func cmpSortToolKeys(keys []string) []string {
	idx := map[string]int{}
	for i, k := range cmpAllToolKeys {
		idx[k] = i
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return idx[out[i]] < idx[out[j]] })
	return out
}
