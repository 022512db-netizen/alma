package herdr

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// tsTemplate evaluates `export const name = `…`;` in a TypeScript file:
// the escapes the skill texts use and ${NAME} from subs.
func tsTemplate(t *testing.T, path, name string, subs map[string]string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	head := "export const " + name + " = `"
	i := strings.Index(s, head)
	if i < 0 {
		t.Fatalf("%s: no %s", path, name)
	}
	var out strings.Builder
	for j := i + len(head); ; {
		if j >= len(s) {
			t.Fatalf("%s: %s not closed", path, name)
		}
		switch c := s[j]; {
		case c == '\\':
			n := s[j+1]
			if !strings.ContainsRune("`$\\", rune(n)) {
				t.Fatalf("%s: escape \\%c not handled here", path, n)
			}
			out.WriteByte(n)
			j += 2
		case c == '`':
			return out.String()
		case c == '$' && s[j+1] == '{':
			k := strings.IndexByte(s[j:], '}')
			v, ok := subs[s[j+2:j+k]]
			if !ok {
				t.Fatalf("%s: ${%s} not handled here", path, s[j+2:j+k])
			}
			out.WriteString(v)
			j += k + 1
		default:
			out.WriteByte(c)
			j++
		}
	}
}

// TestSkillTextsMirrorNode: the texts, names and marker are Node's.
func TestSkillTextsMirrorNode(t *testing.T) {
	root := filepath.Join("..", "..", "..", "electron")
	send, err := os.ReadFile(filepath.Join(root, "herdr", "send-skill.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"export const SEND_SKILL_NAME = '" + SendSkillName + "';",
		"export const MARKER = '" + Marker + "';",
	} {
		if !strings.Contains(string(send), want) {
			t.Fatalf("send-skill.ts lost %q", want)
		}
	}
	swarm, err := os.ReadFile(filepath.Join(root, "swarm", "skill.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(swarm), "export const SWARM_SKILL_NAME = '"+SwarmSkillName+"';") {
		t.Fatal("swarm/skill.ts lost SWARM_SKILL_NAME")
	}
	subs := map[string]string{"MARKER": Marker, "SEND_SKILL_NAME": SendSkillName}
	if got := tsTemplate(t, filepath.Join(root, "herdr", "send-skill.ts"), "SEND_SKILL", subs); got != SendSkill {
		t.Errorf("SendSkill differs from SEND_SKILL:\n%s", firstDiff(got, SendSkill))
	}
	if got := tsTemplate(t, filepath.Join(root, "swarm", "skill.ts"), "SWARM_SKILL", subs); got != SwarmSkill {
		t.Errorf("SwarmSkill differs from SWARM_SKILL:\n%s", firstDiff(got, SwarmSkill))
	}
	// agentSkillDirs' folders, in its order.
	for _, want := range []string{
		"add(env.CLAUDE_CONFIG_DIR || path.join(home, '.claude'), 'skills');",
		"add(env.CODEX_HOME || path.join(home, '.codex'), 'skills');",
		"add(path.join(home, '.agents'), 'skills');",
		"add(path.join(home, '.pi', 'agent'), 'skills');",
		"add(path.join(home, '.omp', 'agent'), 'skills');",
	} {
		if !strings.Contains(string(send), want) {
			t.Fatalf("agentSkillDirs changed: %q gone", want)
		}
	}
}

func firstDiff(node, goText string) string {
	n, g := strings.Split(node, "\n"), strings.Split(goText, "\n")
	for i := 0; i < len(n) || i < len(g); i++ {
		var a, b string
		if i < len(n) {
			a = n[i]
		}
		if i < len(g) {
			b = g[i]
		}
		if a != b {
			return "line " + strconv.Itoa(i+1) + ":\n node: " + a + "\n go:   " + b
		}
	}
	return "lengths differ"
}

// The cases of electron/herdr/send-skill.test.ts' installManagedSkill and
// agentSkillDirs, and what a boot writes.
func TestInstallBootSkills(t *testing.T) {
	home := t.TempDir()
	env := func(string) string { return "" }
	if d := AgentSkillDirs(home, env); len(d) != 0 {
		t.Fatalf("no agents, dirs %v", d)
	}
	for _, d := range []string{".claude", ".agents", ".pi/agent", ".omp/agent"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	codex := filepath.Join(home, "codexhome")
	if err := os.MkdirAll(codex, 0o755); err != nil {
		t.Fatal(err)
	}
	env = func(k string) string {
		if k == "CODEX_HOME" {
			return codex
		}
		return ""
	}
	wantDirs := []string{
		filepath.Join(home, ".claude", "skills"),
		filepath.Join(codex, "skills"),
		filepath.Join(home, ".agents", "skills"),
		filepath.Join(home, ".pi", "agent", "skills"),
		filepath.Join(home, ".omp", "agent", "skills"),
	}
	if d := AgentSkillDirs(home, env); !reflect.DeepEqual(d, wantDirs) {
		t.Fatalf("dirs %v, want %v", d, wantDirs)
	}
	// pi: the user's own swarm skill (no marker) stays; omp: an old managed copy is replaced.
	own := filepath.Join(home, ".pi", "agent", "skills", SwarmSkillName, "SKILL.md")
	old := filepath.Join(home, ".omp", "agent", "skills", SendSkillName, "SKILL.md")
	for f, text := range map[string]string{own: "my swarm\n", old: "old\n" + Marker + "\n"} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A folder where the file goes: readFileSync throws, it is skipped.
	blocked := filepath.Join(home, ".agents", "skills", SwarmSkillName, "SKILL.md")
	if err := os.MkdirAll(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	pending := BootSkillsPending(home, env)
	written := InstallBootSkills(home, env)
	if len(written) != 8 || len(pending) != 8 {
		t.Fatalf("written %d %v, pending %d %v; want 8", len(written), written, len(pending), pending)
	}
	for _, f := range written {
		b, _ := os.ReadFile(f)
		want := SendSkill
		if strings.Contains(f, SwarmSkillName) {
			want = SwarmSkill
		}
		if string(b) != want {
			t.Fatalf("%s: not the skill", f)
		}
	}
	if b, _ := os.ReadFile(own); string(b) != "my swarm\n" {
		t.Fatalf("the user's own skill changed: %q", b)
	}
	if b, _ := os.ReadFile(old); string(b) != SendSkill {
		t.Fatal("the old managed copy was not replaced")
	}
	if again := InstallBootSkills(home, env); len(again) != 0 {
		t.Fatalf("a second boot wrote %v", again)
	}
	if p := BootSkillsPending(home, env); len(p) != 0 {
		t.Fatalf("pending after install: %v", p)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex")); err == nil {
		t.Fatal("made ~/.codex")
	}
}
