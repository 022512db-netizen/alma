package herdr

// ChatPane mirrors what the chat needs of H1's HerdrPane (types.go) plus the
// snapshot lookups around it (its tab and workspace), with the pane helpers
// of models.ts the chat uses. The integrator can fill it from H1's Pane, or
// replace it with that type.

import (
	"regexp"
	"strings"
	"unicode"
)

// ChatPane is one pane as the chat sees it.
type ChatPane struct {
	ID           string
	WorkspaceID  string
	TabID        string
	Cwd          string
	Agent        string // "" for a shell
	Title        string // terminal_title_stripped
	AgentStatus  string // blocked | working | done | idle | unknown
	SessionAgent string
	SessionKind  string
	SessionID    string
	// From the snapshot: the tab's label and number, the workspace's label.
	TabLabel       string
	TabNumber      int
	HasTab         bool
	WorkspaceLabel string
}

// HasChat is paneHasChat.
func (p ChatPane) HasChat() bool {
	return ((p.SessionAgent == "claude" || p.SessionAgent == "codex" || p.SessionAgent == "agy") && p.SessionKind == "id") || (p.SessionAgent == "pi" && p.SessionKind != "")
}

// OpensAsChat is paneOpensAsChat.
func (p ChatPane) OpensAsChat() bool {
	return p.HasChat() || (p.SessionID == "" && AgentHasChat(p.Agent))
}

// CanRestart is paneCanRestart. agy has no resume Alma can run.
func (p ChatPane) CanRestart() bool {
	return p.HasChat() && p.Agent != "" && p.Agent != "agy" && p.Agent != "omp"
}

func chatCapitalize(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// AgentName is paneAgentName: the agent's name in a sentence.
func (p ChatPane) AgentName() string {
	a := p.SessionAgent
	if a == "" {
		a = p.Agent
	}
	switch a {
	case "claude":
		return "Claude"
	case "codex":
		return "Codex"
	case "pi":
		return "pi"
	case "omp":
		return "omp"
	case "agy":
		return "Antigravity"
	case "":
		return "the agent"
	}
	return chatCapitalize(a)
}

// DisplayName is paneDisplayName.
func (p ChatPane) DisplayName() string {
	if p.Title != "" {
		return p.Title
	}
	if p.Agent != "" {
		return chatCapitalize(p.Agent)
	}
	if p.Cwd != "" {
		parts := strings.FieldsFunc(p.Cwd, func(r rune) bool { return r == '/' })
		if len(parts) > 0 {
			return parts[len(parts)-1]
		}
		return p.Cwd
	}
	return p.ID
}

func (p ChatPane) tabDisplayName() string {
	if p.TabLabel != "" {
		return p.TabLabel
	}
	return "Tab " + itoaInt(p.TabNumber)
}

func itoaInt(n int) string {
	if n < 0 {
		return "-" + itoaInt(-n)
	}
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoaInt(n/10) + string(rune('0'+n%10))
}

var (
	reGenericLabel = regexp.MustCompile(`(?i)^(\d+|tab \d+)$`)
	reGenericTitle = regexp.MustCompile(`(?i)^(claude( code)?|codex|pi|zsh|bash|fish|sh|~.*|/.*)$`)
)

// ConversationTitle is conversationTitle.
func (p ChatPane) ConversationTitle() string {
	label := strings.TrimSpace(p.TabLabel)
	if label != "" && !reGenericLabel.MatchString(label) {
		return label
	}
	title := strings.TrimSpace(strings.TrimLeftFunc(p.Title, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }))
	if title != "" && !reGenericTitle.MatchString(title) {
		return title
	}
	if p.HasTab {
		return p.tabDisplayName()
	}
	return p.DisplayName()
}

var (
	reShowsOnScreen = regexp.MustCompile(`(?i)^/[a-z][\w:.-]*(\s|$)`)
	reLocalCommand  = regexp.MustCompile(`(?i)^/([a-z][\w:.-]*)(?:\s|$)`)
	// /new and /reset are Claude Code's names for /clear, which the new
	// session's transcript records as /clear.
	claudeRecorded = map[string]bool{"compact": true, "clear": true, "new": true, "reset": true, "init": true, "review": true, "security-review": true, "pr-comments": true, "exit": true, "quit": true}
)

// CommandShowsOnScreen is commandShowsOnScreen.
func (p ChatPane) CommandShowsOnScreen(message string) bool {
	return (p.Agent == "pi" || p.Agent == "codex" || p.Agent == "agy") && reShowsOnScreen.MatchString(strings.TrimLeftFunc(message, unicode.IsSpace))
}

// ClaudeLocalCommand is claudeLocalCommand; "" when it isn't one.
func (p ChatPane) ClaudeLocalCommand(message string) string {
	if p.Agent != "claude" {
		return ""
	}
	m := reLocalCommand.FindStringSubmatch(strings.TrimSpace(message))
	if m == nil {
		return ""
	}
	name := strings.ToLower(m[1])
	if claudeRecorded[name] {
		return ""
	}
	return name
}

// ChatShortCwd is shortCwd: the home folder as ~ on macOS or Linux hosts.
func ChatShortCwd(cwd string) string {
	if cwd == "" {
		return ""
	}
	if m := reHomeCwd.FindStringSubmatch(cwd); m != nil {
		return "~" + m[1]
	}
	if cwd == "/root" || strings.HasPrefix(cwd, "/root/") {
		return "~" + cwd[len("/root"):]
	}
	return cwd
}

var reHomeCwd = regexp.MustCompile(`^/(?:Users|home)/[^/]+(/.*)?$`)

// ChatPaneOf is p as the chat sees it, with its tab and workspace looked up
// in snap.
func ChatPaneOf(snap Snapshot, p Pane) ChatPane {
	cp := ChatPane{
		ID:           p.ID,
		WorkspaceID:  p.WorkspaceID,
		TabID:        p.TabID,
		Cwd:          p.Cwd,
		Agent:        p.Agent,
		Title:        p.Title,
		AgentStatus:  string(p.AgentStatus),
		SessionAgent: p.SessionAgent,
		SessionKind:  p.SessionKind,
		SessionID:    p.SessionID,
	}
	if t := snap.FindTab(p.TabID); t != nil {
		cp.HasTab = true
		cp.TabLabel = t.Label
		cp.TabNumber = t.Number
	}
	if ws := snap.FindWorkspace(p.WorkspaceID); ws != nil {
		cp.WorkspaceLabel = ws.Label
	}
	return cp
}
