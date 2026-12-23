package herdr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const agySkillsPanel = `Skills
29 skills

Create new skills
  Workspace: ~/IdeaProjects/.agents/skills/{skill_name}/SKILL.md
  Global:    ~/.gemini/antigravity-cli/skills/{skill_name}/SKILL.md
  Shared:    ~/.gemini/skills/{skill_name}/SKILL.md`

// X: @_Orion0o, 2026-12-23: /skills sent to agy left the chat as it was.
func TestAgyPanel(t *testing.T) {
	s := agyScreen(t, "report-2026-12-23-skills-panel.txt")
	if got := AgyPanel(s); got != agySkillsPanel {
		t.Fatalf("panel:\n%s", got)
	}
	rule := strings.Repeat("─", 100)
	status := strings.Repeat(" ", 46) + "accept-edits · Gemini Neon · xhigh"
	for name, tail := range map[string]string{
		"status row":           "\n" + status + "\n",
		"footer":               "\n? for shortcuts                 auto · Gemini 4 Neon · high\n",
		"working footer":       "\nesc to cancel                   auto · Gemini 4 Neon · high\n",
		"the panel's keys":     "\nKeyboard: ↑/↓ Navigate  esc Close\n\n" + status + "\n",
		"nothing, \\r\\n ends": "\r\n",
	} {
		if got := AgyPanel(s + tail); got != agySkillsPanel {
			t.Errorf("%s: panel:\n%s", name, got)
		}
	}
	tasks := strings.Replace(s, rule+"\nSkills", rule+"\n  ● [22:47:17] sleep 40 running\n"+rule+"\nSkills", 1)
	if got := AgyPanel(tasks); got != agySkillsPanel {
		t.Errorf("under the running tasks: panel:\n%s", got)
	}
	draft := strings.Replace(s, rule+"\n>\n"+rule, rule+"\n> a draft\n  on two rows\n"+rule, 1)
	if got := AgyPanel(draft); got != agySkillsPanel {
		t.Errorf("under a draft: panel:\n%s", got)
	}
}

// No other screen recorded from agy has a panel: its footer, its tasks at
// work and its dialogs, which are questions, are none.
func TestAgyPanelNone(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "agy-screens", "*.txt"))
	if err != nil || len(files) < 10 {
		t.Fatalf("screens: %d, %v", len(files), err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "skills-panel.txt") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if got := AgyPanel(string(b)); got != "" {
			t.Errorf("%s: read a panel:\n%s", filepath.Base(f), got)
		}
	}
	if got := AgyPanel(""); got != "" {
		t.Errorf("an empty screen: %q", got)
	}
}

func TestAgyLocalCommand(t *testing.T) {
	agy := ChatPane{Agent: "agy"}
	for msg, want := range map[string]string{
		"/skills": "skills", " /Usage ": "usage", "/copy 2": "copy", "/model gemini-4-neon-high": "model",
		// The model's, or the end of the session.
		"/goal ship it": "", "/plan": "", "/compact": "", "/clear": "", "/exit": "",
		// A skill of the user's own, and messages.
		"/my-skill": "", "/": "", "look at /skills": "", "/usr/bin/env": "",
	} {
		if got := agy.LocalCommand(msg); got != want {
			t.Errorf("agy LocalCommand(%q) = %q, want %q", msg, got, want)
		}
	}
	if got := (ChatPane{SessionAgent: "agy"}).LocalCommand("/skills"); got != "skills" {
		t.Errorf("by its session: %q", got)
	}
	// Claude Code records its own /skills; codex isn't agy.
	if got := (ChatPane{Agent: "claude"}).LocalCommand("/status"); got != "status" {
		t.Errorf("claude /status: %q", got)
	}
	if got := (ChatPane{Agent: "codex"}).LocalCommand("/status"); got != "" {
		t.Errorf("codex /status: %q", got)
	}
	for name := range agyPrompted {
		found := false
		for _, c := range agyCommands {
			found = found || c.Name == name
		}
		if !found {
			t.Errorf("agyPrompted has %q, no command of agy's", name)
		}
	}
}

// What the agent showed for a command comes right under it, and both go
// once the transcript has the command.
func TestWithCommandEchoesOutput(t *testing.T) {
	items := []ChatItem{{ID: "u1", Kind: KindUser, Text: "hi"}, {ID: "a1", Kind: KindAssistant, Text: "hello"}}
	echoes := []LocalCommandEcho{
		{ID: "e1", Name: "skills", Text: "/skills", AfterID: "a1", Output: "29 skills"},
		{ID: "e2", Name: "copy", Text: "/copy", AfterID: "a1"},
	}
	later := append(items[:2:2], ChatItem{ID: "u2", Kind: KindUser, Text: "next"})
	var ids []string
	for _, it := range WithCommandEchoes(later, nil, echoes) {
		ids = append(ids, it.ID+"/"+it.Command)
		if it.Command != "" && !it.OnTerminal {
			t.Errorf("%s is not the chat's own", it.ID)
		}
	}
	if got, want := strings.Join(ids, " "), "u1/ a1/ e1/input e1:output/output e2/input u2/"; got != want {
		t.Fatalf("items %s, want %s", got, want)
	}
	recorded := append(items[:2:2], ChatItem{ID: "u2", Kind: KindUser, Text: "/skills"})
	if got := WithCommandEchoes(recorded, nil, echoes[:1]); len(got) != 3 {
		t.Fatalf("recorded: %d items, want 3", len(got))
	}
}
