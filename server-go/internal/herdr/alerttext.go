package herdr

// The words of a phone notification for an agent that needs the user
// (alert-text.ts): the title names the tab the way the phone's list does,
// then what the agent is on (its terminal title); the body says what
// happened. A terminal title that only names the agent ("Claude Code",
// "π - folder") is no task and is left out. When the latest turn has been
// named (turn-title.ts) that name is the whole title, and the tab moves to
// the body. A pane someone gave a name (Herdr.app's pane rename, the old
// herdr's label) goes by that name above all, as the list shows it; what it
// is on moves to the body (X: @Orz_C).

import (
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// AlertFacts is what alertText reads of a status change.
type AlertFacts struct {
	PaneID, TabID, WorkspaceID, Agent string
	// Title is the pane's terminal title.
	Title string
}

// jsCapitalize is `s.charAt(0).toUpperCase() + s.slice(1)`.
func jsCapitalize(s string) string {
	u := utf16.Encode([]rune(s))
	if len(u) == 0 {
		return s
	}
	first := string(utf16.Decode(u[:1]))
	if utf16.IsSurrogate(rune(u[0])) {
		// A lone surrogate half has no upper case; the pair stays as it was.
		return s
	}
	return jsUpper(first) + string(utf16.Decode(u[1:]))
}

// jsUpper is toUpperCase for one character, with the special cases
// String.prototype.toUpperCase has and Go's per-rune mapping lacks.
func jsUpper(c string) string {
	switch c {
	case "ß":
		return "SS"
	case "ŉ":
		return "ʼN"
	case "ﬀ":
		return "FF"
	case "ﬁ":
		return "FI"
	case "ﬂ":
		return "FL"
	}
	return strings.ToUpper(c)
}

// joinTruthy is `[...].filter(Boolean).join(' · ')`.
func joinTruthy(parts ...any) string {
	var out []string
	for _, p := range parts {
		if jsonx.Truthy(p) {
			out = append(out, jsonx.ToString(p))
		}
	}
	return strings.Join(out, " · ")
}

// AlertText is alertText: what is what happened ("Finished", a question,
// "Needs your input"); turnTitle is the latest turn's name ("" for none).
func AlertText(change AlertFacts, snap any, what, turnTitle string) (title, body string) {
	agent := "Agent"
	if change.Agent != "" {
		agent = jsCapitalize(change.Agent)
	}
	var tabName any = ""
	for _, t := range asAnyList(ccGet(snap, "tabs")) {
		if ccGet(t, "tab_id") != change.TabID {
			continue
		}
		if l := ccGet(t, "label"); jsonx.Truthy(l) {
			tabName = l
		} else {
			n := ""
			if v := ccGet(t, "number"); v != nil {
				n = jsonx.ToString(v)
			}
			tabName = jsonx.TrimJS("Tab " + n)
		}
		break
	}
	var workspace any = ""
	for _, w := range asAnyList(ccGet(snap, "workspaces")) {
		if ccGet(w, "workspace_id") == change.WorkspaceID {
			if l := ccGet(w, "label"); jsonx.Truthy(l) {
				workspace = l
			}
			break
		}
	}
	if change.PaneID != "" {
		for _, p := range asAnyList(ccGet(snap, "panes")) {
			if ccGet(p, "pane_id") != change.PaneID {
				continue
			}
			if l, ok := ccGet(p, "label").(string); ok && jsonx.TrimJS(l) != "" {
				var doing any = turnTitle
				if turnTitle == "" {
					doing = alertTaskOf(change.Agent, change.Title)
				}
				return jsonx.TrimJS(l), joinTruthy(what, doing)
			}
			break
		}
	}
	if turnTitle != "" {
		return turnTitle, joinTruthy(what, tabName, workspace)
	}
	task := alertTaskOf(change.Agent, change.Title)
	var head any = agent
	if jsonx.Truthy(tabName) {
		head = tabName
	} else if jsonx.Truthy(workspace) {
		head = workspace
	}
	title = joinTruthy(head, task)
	// The space only when the tab didn't stand in for it.
	var space any = ""
	if jsonx.Truthy(tabName) {
		space = workspace
	}
	return title, joinTruthy(what, space)
}

// alertTaskOf is taskOf: a terminal title that only names the agent is no
// task.
func alertTaskOf(agent, title string) string {
	t := jsonx.TrimJS(title)
	if t == "" {
		return ""
	}
	if agent == "claude" && t == "Claude Code" {
		return ""
	}
	if (agent == "pi" || agent == "omp") && (t == "π" || strings.HasPrefix(t, "π - ")) {
		return ""
	}
	if agent == "codex" && strings.ToLower(t) == "codex" {
		return ""
	}
	return t
}
