package herdr

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAgentCurrent(t *testing.T) {
	home := t.TempDir()
	project := filepath.Join(home, "proj")
	write := func(f, s string) {
		os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	none := ""
	roots := AgentConfigRoots{Env: map[string]string{}, Home: home, Managed: &none}
	with := func(cwd string, env map[string]string) AgentConfigRoots {
		r := roots
		r.Cwd = cwd
		if env != nil {
			r.Env = env
		}
		return r
	}
	check := func(agent string, r AgentConfigRoots, want AgentCurrent) {
		t.Helper()
		if got := AgentCurrentOf(agent, r); got != want {
			t.Errorf("%s: %+v, want %+v", agent, got, want)
		}
	}
	// Nothing set: nothing named.
	check("claude", roots, AgentCurrent{})
	check("codex", roots, AgentCurrent{})
	if AgentCurrentOf("claude", roots).JS() != nil {
		t.Error("empty current answered")
	}

	write(filepath.Join(home, ".claude", "settings.json"), `{"model":"opus","effortLevel":"High"}`)
	check("claude", roots, AgentCurrent{"opus", "high"})
	// The folder's settings over the user's; the environment over both; an alias mapped elsewhere is that model.
	write(filepath.Join(project, ".claude", "settings.local.json"), `{"model":"sonnet"}`)
	check("claude", with(project, nil), AgentCurrent{"sonnet", "high"})
	check("claude", with(project, map[string]string{"ANTHROPIC_DEFAULT_SONNET_MODEL": "glm-4.6", "CLAUDE_CODE_EFFORT_LEVEL": "low"}), AgentCurrent{"glm-4.6", "low"})
	check("claude", with("", map[string]string{"ANTHROPIC_MODEL": "default", "CLAUDE_CODE_EFFORT_LEVEL": "unset"}), AgentCurrent{"", "high"})

	write(filepath.Join(home, ".codex", "config.toml"), strings.Join([]string{"# Codex", `model = "gpt-5.5-codex"`, `model_reasoning_effort = 'High'`, "", "[profiles.fast]", `model = "gpt-5.5-mini"`, "[mcp_servers.x]", `model = "nope"`}, "\n"))
	check("codex", roots, AgentCurrent{"gpt-5.5-codex", "high"})
	// A profile picks its own; the folder's file over the user's; CODEX_HOME moves it.
	write(filepath.Join(project, ".codex", "config.toml"), "profile = \"fast\"\n")
	check("codex", with(project, nil), AgentCurrent{"gpt-5.5-mini", "high"})
	check("codex", with("", map[string]string{"CODEX_HOME": filepath.Join(home, "none")}), AgentCurrent{})
	check("pi", roots, AgentCurrent{})
}

func TestTomlStrings(t *testing.T) {
	got := TomlStrings("a = \"x\" # c\n[t]\nb = 'y'\n[[arr]]\nc = \"z\"\n[\"q\"]\nd = \"w\\\"v\"")
	want := map[string]map[string]string{"": {"a": "x"}, "t": {"b": "y"}, "q": {"d": `w"v`}}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}
