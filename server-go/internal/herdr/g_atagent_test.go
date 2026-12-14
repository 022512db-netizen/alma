package herdr

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
)

// G_ATAGENT: kind=mentions for Claude Code, its subagents for the "@"
// list (listClaudeAgents, X: @Michael25651150): the project's from the
// pane's folder up to the repository's top, the user's, the plugins' as
// plugin:name, then the built-in ones; the first of a name wins. A temp
// home, CLAUDE_CONFIG_DIR and project.
func TestGAtAgentClaudeMentions(t *testing.T) {
	home, config, top := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	t.Setenv("CODEX_HOME", "")

	if err := os.MkdirAll(filepath.Join(top, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(top, "pkg", "app")
	write(t, filepath.Join(proj, ".claude/agents/reviewer.md"), "---\nname: code-reviewer\ndescription: Reviews code for bugs\ntools: Read, Grep\n---\nYou review code.")
	write(t, filepath.Join(proj, ".claude/agents/nested/db.md"), "---\nname: db-expert\ndescription: \"Knows the schema\\n\\nExamples: <example>…</example>\"\n---\n")
	write(t, filepath.Join(proj, ".claude/agents/noname.md"), "---\ndescription: No name, not an agent\n---\n")
	write(t, filepath.Join(proj, ".claude/agents/nodesc.md"), "---\nname: no-desc\n---\nNo description, not an agent")
	write(t, filepath.Join(proj, ".claude/agents/plain.md"), "Not an agent at all")
	write(t, filepath.Join(proj, ".claude/agents/odd.md"), "---\nname: odd name\ndescription: Odd\n---\n")
	write(t, filepath.Join(top, ".claude/agents/top.md"), "---\nname: top-agent\ndescription: From the top\n---\n")
	write(t, filepath.Join(filepath.Dir(top), ".claude/agents/above.md"), "---\nname: above\ndescription: Above the repository\n---\n")
	write(t, filepath.Join(config, "agents/reviewer.md"), "---\nname: code-reviewer\ndescription: The user's reviewer\n---\n")
	write(t, filepath.Join(config, "agents/writer.md"), "---\nname: writer\ndescription: |\n  Writes docs\n---\nYou write docs.")
	write(t, filepath.Join(home, ".claude/agents/explore.md"), "---\nname: Explore\ndescription: My own Explore\n---\n")
	plugin := filepath.Join(home, "plugins/cache/tools")
	write(t, filepath.Join(home, ".claude/plugins/installed_plugins.json"),
		`{"version":2,"plugins":{"tools@market":[{"scope":"user","installPath":`+jsonString(plugin)+`}],"off@market":[{"scope":"user","installPath":`+jsonString(plugin+"-off")+`}]}}`)
	write(t, filepath.Join(home, ".claude/settings.json"), `{"enabledPlugins":{"off@market":false}}`)
	write(t, filepath.Join(plugin, ".claude-plugin/plugin.json"), `{"name":"tools"}`)
	write(t, filepath.Join(plugin, "agents/tester.md"), "---\nname: tester\ndescription: Writes tests\n---\n")
	write(t, filepath.Join(plugin+"-off", "agents/hidden.md"), "---\nname: hidden\ndescription: Switched off\n---\n")

	s := &Service{PaneCwd: func(_ context.Context, pane string) (string, bool, error) {
		if pane == "p1" {
			return proj, true, nil
		}
		return "", true, nil
	}}
	reg := router.New("")
	s.Register(reg)
	get := func(target string) string {
		t.Helper()
		w := want(t, reg, "GET", target, "", "", 200)
		return strings.TrimSpace(w.Body.String())
	}
	builtins := `{"name":"general-purpose","description":"Researches complex questions, searches code and runs multi-step tasks","source":"agent"},` +
		`{"name":"Plan","description":"Designs an implementation plan before any code is written","source":"agent"}`
	if got := get("/api/herdr/commands?agent=claude&pane=p1&kind=mentions"); got != `{"commands":[`+
		`{"name":"db-expert","description":"Knows the schema","source":"agent"},`+
		`{"name":"code-reviewer","description":"Reviews code for bugs","source":"agent"},`+
		`{"name":"top-agent","description":"From the top","source":"agent"},`+
		`{"name":"writer","description":"You write docs.","source":"agent"},`+
		`{"name":"Explore","description":"My own Explore","source":"agent"},`+
		`{"name":"tools:tester","description":"Writes tests","source":"agent"},`+
		builtins+`]}` {
		t.Fatal(got)
	}
	// No pane: no project, the user's, the plugins' and the built-in ones.
	if got := get("/api/herdr/commands?agent=claude&kind=mentions"); got != `{"commands":[`+
		`{"name":"code-reviewer","description":"The user's reviewer","source":"agent"},`+
		`{"name":"writer","description":"You write docs.","source":"agent"},`+
		`{"name":"Explore","description":"My own Explore","source":"agent"},`+
		`{"name":"tools:tester","description":"Writes tests","source":"agent"},`+
		builtins+`]}` {
		t.Fatal(got)
	}
	// The "/" list has no agents in it.
	if got := get("/api/herdr/commands?agent=claude&pane=p1"); strings.Contains(got, "agent") {
		t.Fatal(got)
	}
}

func jsonString(s string) string {
	return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"`
}
