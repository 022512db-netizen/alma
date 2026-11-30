package herdr

// Port of origin src/lib/herdr/agentCommands.ts: what "/" offers in a
// pane's composer.

import (
	"regexp"
	"sort"
	"strings"
)

// SlashCommand is HerdrSlashCommand.
type SlashCommand struct {
	Name        string
	Description string
	Hint        string
	// Source: builtin | command | skill | prompt.
	Source string
}

func builtin(name, desc string, hint ...string) SlashCommand {
	c := SlashCommand{Name: name, Description: desc, Source: "builtin"}
	if len(hint) > 0 {
		c.Hint = hint[0]
	}
	return c
}

var claudeCommands = []SlashCommand{
	builtin("compact", "Clear the conversation but keep a summary in context", "<instructions>"),
	builtin("clear", "Clear the conversation and free up context"),
	builtin("context", "Show how the context is used"),
	builtin("cost", "Show the cost and duration of this session"),
	builtin("init", "Write a CLAUDE.md with notes on the codebase"),
	builtin("review", "Review a pull request", "<pr>"),
	builtin("security-review", "Review the changes on this branch for security issues"),
	builtin("pr-comments", "Get the comments on a GitHub pull request", "<pr>"),
	builtin("add-dir", "Add a working directory", "<path>"),
	builtin("model", "Switch to another model", "<model>"),
}

var codexCommands = []SlashCommand{
	builtin("model", "Choose what model and reasoning effort to use"),
	builtin("permissions", "Choose what Codex is allowed to do"),
	builtin("review", "Review any changes and find issues"),
	builtin("new", "Start a new chat during a conversation"),
	builtin("resume", "Resume a saved chat"),
	builtin("fork", "Fork the current chat"),
	builtin("init", "Create an AGENTS.md file with instructions for Codex"),
	builtin("compact", "Summarize the conversation to prevent hitting the context limit"),
	builtin("diff", "Show git diff (including untracked files)"),
	builtin("mention", "Mention a file"),
	builtin("status", "Show current session configuration and token usage"),
	builtin("mcp", "List configured MCP tools"),
	builtin("quit", "Exit Codex"),
}

var piCommands = []SlashCommand{
	builtin("model", "Select model", "<provider/model>"),
	builtin("thinking", "Set thinking level", "<level>"),
	builtin("new", "Start a new session"),
	builtin("resume", "Resume a different session"),
	builtin("compact", "Manually compact the session context"),
	builtin("tree", "Navigate the session tree"),
	builtin("fork", "Create a new fork from a previous user message"),
	builtin("clone", "Duplicate the current session at the current position"),
	builtin("session", "Show session info and stats"),
	builtin("name", "Set session display name"),
	builtin("settings", "Open settings menu"),
	builtin("scoped-models", "Enable or disable models for Ctrl+P cycling"),
	builtin("export", "Export the session"),
	builtin("copy", "Copy the last agent message to the clipboard"),
	builtin("reload", "Reload keybindings, extensions, skills, prompts and themes"),
	builtin("hotkeys", "Show all keyboard shortcuts"),
	builtin("quit", "Quit pi"),
}

// ompCommands are oh-my-pi's own, those that work from a message: the many
// that open a full-screen view of omp's are left to its terminal.
var ompCommands = []SlashCommand{
	builtin("model", "Switch model for this session"),
	builtin("new", "Start a new session"),
	builtin("clear", "Clear the conversation context in place, keeping the session"),
	builtin("compact", "Manually compact the session context"),
	builtin("handoff", "Summarize the session into a handoff document and compact in place", "[focus instructions]"),
	builtin("resume", "Resume a different session", "[session id]"),
	builtin("retry", "Retry the last failed agent turn"),
	builtin("plan", "Toggle plan mode (agent plans before executing)", "[prompt]"),
	builtin("goal", "Toggle goal mode (persistent autonomous objective for this session)"),
	builtin("btw", "Ask a side question", "[question]"),
	builtin("queue", "Queue a message for after the agent yields", "<message>"),
	builtin("fast", "Toggle fast service"),
	builtin("context", "Show estimated context usage breakdown"),
	builtin("usage", "Show provider usage and limits"),
	builtin("todo", "View or modify the agent's todo list"),
	builtin("rename", "Rename the current session (omit title to generate)", "[title]"),
	builtin("export", "Export session to HTML file", "[path]"),
	builtin("restart", "Restart omp with the same launch flags, resuming this session"),
	builtin("quit", "Quit omp"),
}

// agyCommands are Antigravity CLI's own (agy 1.5.20's "/" list); its
// skills follow them in agy's list but are each user's own.
var agyCommands = []SlashCommand{
	builtin("add-dir", "Add a directory to the workspace"),
	builtin("agents", "List available custom agents"),
	builtin("artifact", "View and review artifacts"),
	builtin("btw", "Ask a side question without interrupting the current task"),
	builtin("changelog", "Show release notes and changes"),
	builtin("clear", "Clear conversation and start a new one"),
	builtin("codesearch", "Search code in the workspace (usage: /codesearch <query>)"),
	builtin("config", "Open settings panel"),
	builtin("context", "Visualize current context usage"),
	builtin("copy", "Copy the last planner response to the clipboard, the n-th with '/copy n', or the /btw answer with '/copy btw'"),
	builtin("credits", "Show remaining G1 credits and purchase link"),
	builtin("diff", "View uncommitted changes and per-turn diffs"),
	builtin("effort", "Set the reasoning effort"),
	builtin("exit", "Exit the CLI"),
	builtin("feedback", "Submit qualitative feedback to improve the agent"),
	builtin("fork", "Create a branch of the current conversation at this point, optionally specifying a project ID to fork into"),
	builtin("help", "Show available commands and keybindings"),
	builtin("hooks", "Manage hook configurations for tool events"),
	builtin("keybindings", "Set custom keybindings"),
	builtin("logout", "Log out"),
	builtin("mcp", "Manage MCP servers"),
	builtin("model", "Set a model, or run a single prompt on another model"),
	builtin("open", "Open a file or view opened/edited files"),
	builtin("permissions", "Manage tool permissions"),
	builtin("plugin", "Manage, discover, install, uninstall, enable, and disable plugins"),
	builtin("projects", "Create and edit projects"),
	builtin("record", "Dictate a prompt using your microphone"),
	builtin("remote-control", "Turn on remote control for this session (off to disable)"),
	builtin("rename", "Rename the current conversation"),
	builtin("resume", "Browse and resume past conversations"),
	builtin("rewind", "Rewind conversation to a previous message"),
	builtin("skills", "List available skills"),
	builtin("statusline", "Toggle the statusline"),
	builtin("tasks", "View background tasks"),
	builtin("thinking", "Toggle streaming the model's full thinking in the transcript"),
	builtin("title", "Toggle custom terminal window title"),
	builtin("usage", "View model quota usage"),
	builtin("voice", "Dictate a prompt or talk with the agent by voice"),
	builtin("goal", "Run until the specified goal is completely finished."),
	builtin("compact", "Compact the conversation now (summarize history to free up the context window)."),
	builtin("schedule", "Run an instruction on a recurring schedule or as a one-time timer."),
	builtin("browser", "Invoke a browser agent for web tasks."),
	builtin("plan", "Plan carefully before executing a task."),
	builtin("grill-me", "Interview me to align on a plan."),
	builtin("teamwork", "Invoke a team of agents to autonomously tackle large projects."),
	builtin("learn", "Reflect on recent successes or corrections to capture reusable skills or rules."),
	builtin("boost", "Invoke the Boost multi-agent orchestrator for complex tasks."),
}

// SlashAgent is whose commands a pane's "/" list shows: its session's
// agent, or omp's for an omp, whose session is given out as pi's.
func SlashAgent(agent, sessionAgent string) string {
	if agent == "omp" {
		return "omp"
	}
	if sessionAgent != "" {
		return sessionAgent
	}
	return agent
}

// RewindCommand is Alma's own /rewind (rewind.go): every agent's chat
// has it, and Alma answers it rather than the agent's terminal.
var RewindCommand = builtin("rewind", "Rewind the chat and its code to before a message")

// IsRewindCommand tells a message that is just /rewind.
func IsRewindCommand(message string) bool {
	return strings.TrimSpace(message) == "/rewind"
}

// BuiltinSlashCommands is builtinSlashCommands, with Alma's /rewind.
func BuiltinSlashCommands(agent string) []SlashCommand {
	list := agentSlashCommands(agent)
	if list == nil {
		return nil
	}
	out := make([]SlashCommand, 0, len(list)+1)
	for _, c := range list {
		if c.Name != RewindCommand.Name {
			out = append(out, c)
		}
	}
	return append(out, RewindCommand)
}

func agentSlashCommands(agent string) []SlashCommand {
	switch agent {
	case "claude":
		return claudeCommands
	case "codex":
		return codexCommands
	case "pi":
		return piCommands
	case "omp":
		return ompCommands
	case "agy":
		return agyCommands
	}
	return nil
}

var reCommandName = regexp.MustCompile(`^[\w:.-]+$`)

// ParseSlashCommands is parseSlashCommands, given the "commands" array.
func ParseSlashCommands(v any) []SlashCommand {
	list, _ := v.([]any)
	var out []SlashCommand
	for _, x := range list {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if !reCommandName.MatchString(name) {
			continue
		}
		c := SlashCommand{Name: name, Source: "command"}
		c.Description, _ = m["description"].(string)
		c.Hint, _ = m["hint"].(string)
		if s, _ := m["source"].(string); s == "skill" || s == "prompt" {
			c.Source = s
		}
		out = append(out, c)
	}
	return out
}

// MergeSlashCommands is mergeSlashCommands.
func MergeSlashCommands(builtins, own []SlashCommand) []SlashCommand {
	mine := map[string]bool{}
	for _, c := range own {
		mine[c.Name] = true
	}
	out := make([]SlashCommand, 0, len(builtins)+len(own))
	for _, c := range builtins {
		if !mine[c.Name] {
			out = append(out, c)
		}
	}
	return append(out, own...)
}

var reSlashQuery = regexp.MustCompile(`^/([\w:.-]*)$`)

// SlashQuery is slashQuery; ok is false when text isn't just a command name.
func SlashQuery(text string) (string, bool) {
	m := reSlashQuery.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// MatchSlashCommands is matchSlashCommands.
func MatchSlashCommands(commands []SlashCommand, query string) []SlashCommand {
	q := strings.ToLower(query)
	if q == "" {
		return commands
	}
	rank := func(c SlashCommand) int {
		n := strings.ToLower(c.Name)
		if strings.HasPrefix(n, q) {
			return 0
		}
		for _, part := range strings.Split(n, ":") {
			if strings.HasPrefix(part, q) {
				return 0
			}
		}
		if strings.Contains(n, q) {
			return 1
		}
		if strings.Contains(strings.ToLower(c.Description), q) {
			return 2
		}
		return 3
	}
	type ranked struct {
		c SlashCommand
		r int
	}
	var list []ranked
	for _, c := range commands {
		if r := rank(c); r < 3 {
			list = append(list, ranked{c, r})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].r < list[j].r })
	out := make([]SlashCommand, len(list))
	for i, x := range list {
		out[i] = x.c
	}
	return out
}
