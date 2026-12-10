package turnprep

// G221: a lead chat's turn (docs/lead.md, electron/lead/gate.ts). Its send
// asks for LeadToolKeys with no MCP servers (prepareTurn's lead step), and
// whatever the gates let in it holds only leadAllowed (leadToolGate).

import "slices"

// LeadToolKeys is LEAD_TOOL_KEYS: the tools a lead's turn asks for.
var LeadToolKeys = []string{"Bash", "BashOutput", "Skill", "WebSearch", "WebFetch", "AskUserQuestion"}

// leadAllowed is LEAD_ALLOWED: its tools, stopping its own shells, and the
// in-chat charts and widgets it reports with.
var leadAllowed = map[string]bool{"KillShell": true, "widgetReadme": true, "widgetRenderer": true, "pieChart": true, "barChart": true}

func leadHolds(name string) bool { return leadAllowed[name] || slices.Contains(LeadToolKeys, name) }

// gateLead is leadToolGate over the gated tools: the tools cut to what a
// lead holds, the effective keys and the active list to those kept. Run
// at the end of applyChosen, so it follows each recompute.
func (q *Request) gateLead() {
	if !q.Lead || q.Tools == nil || q.ToolsWhy != "" || q.ACP != nil { // no keys gate for ACP: no lead gate
		return
	}
	kept := []string{}
	for _, n := range q.Tools {
		if leadHolds(n) {
			kept = append(kept, n)
		}
	}
	q.Tools, q.leadGated = kept, true
	if q.chosenGated {
		q.chosenKeys = keptIn(q.chosenKeys, kept)
		if q.chosenActive != nil {
			q.chosenActive = keptIn(q.chosenActive, kept)
		}
	}
}

// keptIn is l.filter(n => n in kept), never nil.
func keptIn(l, kept []string) []string {
	out := []string{}
	for _, n := range l {
		if slices.Contains(kept, n) {
			out = append(out, n)
		}
	}
	return out
}
