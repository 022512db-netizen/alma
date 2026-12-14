package turns

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestSkillRun(t *testing.T) {
	sk := &nodebridge.TurnNativeSkills{
		List: []nodebridge.TurnNativeSkill{
			{ID: "aaaa", Name: "PDF", Path: "/s/pdf", Enabled: true},
			{ID: "bbbb", Name: "old", Path: "/s/old", Enabled: false},
			{ID: "cccc", Name: "broken", Path: "/s/broken", Enabled: true},
		},
		Available: []string{"PDF", "broken"},
	}
	body := func(dir string) (string, bool) {
		if dir == "/s/broken" {
			return "", false
		}
		return "BODY", true
	}
	run := func(sk *nodebridge.TurnNativeSkills, name string) (any, error) {
		in := jsjson.NewObject()
		in.Set("skill", name)
		return skillRunWith(sk, in, body)
	}
	out, err := run(sk, "  pdf ")
	if err != nil || !strings.HasPrefix(out.(string), "# Skill: PDF\n\n**Skill Directory:** `/s/pdf`\n\n> **IMPORTANT:**") ||
		!strings.Contains(out.(string), `read it as "/s/pdf/templates/viewer.html".`+"\n\n---\n\nBODY\n\n---\nFollow the instructions") {
		t.Fatalf("by name: %q %v", out, err)
	}
	if out, _ := run(sk, "aaaa"); !strings.HasPrefix(out.(string), "# Skill: PDF") {
		t.Errorf("by id: %q", out)
	}
	if out, _ := run(sk, "Old"); out != `Skill "old" exists but is currently disabled.` {
		t.Errorf("disabled: %q", out)
	}
	if out, _ := run(sk, "Nope"); out != `Skill "Nope" not found. Available skills: PDF, broken` {
		t.Errorf("missing: %q", out)
	}
	if out, _ := run(&nodebridge.TurnNativeSkills{}, "x"); out != `Skill "x" not found. Available skills: none` {
		t.Errorf("none: %q", out)
	}
	m := &nodebridge.TurnNativeSkills{List: []nodebridge.TurnNativeSkill{{ID: "dddd", Name: "deploy", Path: "/s/deploy", Enabled: true, ManualOnly: true}}}
	if out, _ := run(m, "deploy"); out != `Skill "deploy" can only be run by the user (disable-model-invocation): load it only when the user's message names it, e.g. /deploy.` {
		t.Errorf("manual-only, not named: %q", out)
	}
	m.List[0].ManualOnly = false // the turn's message named it
	if out, _ := run(m, "deploy"); !strings.HasPrefix(out.(string), "# Skill: deploy") {
		t.Errorf("manual-only, named: %q", out)
	}
	if _, err := run(sk, "broken"); err != errNativeFallback {
		t.Errorf("unreadable SKILL.md: %v", err)
	}
	if _, err := run(sk, "ΣΑ"); err != errNativeFallback {
		t.Errorf("capital sigma: %v", err)
	}
	b := *sk
	b.Boundary = &nodebridge.TurnSkillBoundary{WorkspaceName: "Proj", Skills: []string{"Docx", "pdf"}}
	if out, _ := run(&b, "PDF"); !strings.HasPrefix(out.(string), "# Skill: PDF") {
		t.Errorf("allowed by boundary: %q", out)
	}
	if out, _ := run(&b, " Old"); out != `Project "Proj" only allows these skills: Docx, pdf. "old" is outside the project boundary — ask the user to adjust the project settings if it is needed.` {
		t.Errorf("boundary: %q", out)
	}

	// A chat that chose its skills loads only the turn's own (turnSkillAllow);
	// an id no skill has is named by its id, and an empty list allows none.
	a := *sk
	a.Allow = &[]string{"bbbb", "gone"}
	if out, _ := run(&a, "pdf"); out != `Skill "PDF" is not available in this chat: the user turned it off. Available skills: old, gone` {
		t.Errorf("outside the turn: %q", out)
	}
	if out, _ := run(&a, "old"); out != `Skill "old" exists but is currently disabled.` {
		t.Errorf("in the turn, disabled: %q", out)
	}
	if out, _ := run(&a, "Nope"); out != `Skill "Nope" not found. Available skills: PDF, broken` {
		t.Errorf("missing, chosen: %q", out)
	}
	a.Allow = &[]string{}
	if out, _ := run(&a, "aaaa"); out != `Skill "PDF" is not available in this chat: the user turned it off. Available skills: none` {
		t.Errorf("none chosen: %q", out)
	}
	a.Allow = &[]string{"aaaa"}
	if out, _ := run(&a, "PDF"); !strings.HasPrefix(out.(string), "# Skill: PDF") {
		t.Errorf("in the turn: %q", out)
	}
}

// A remote workspace's Skill goes to Node (skill.ts), which notes that a
// skill installed on this computer may call programs the host lacks
// (X: @shenggxhz).
func TestSkillRemoteWorkspaceGoesToNode(t *testing.T) {
	sk := &nodebridge.TurnNativeSkills{Available: []string{}}
	exec := func(nt *nodebridge.TurnNativeTools) (any, bool) {
		tr := &turn{r: &Runner{}, p: &nodebridge.TurnPrepareResponse{ThreadID: "th", NativeTools: nt}, ctx: context.Background()}
		in := jsjson.NewObject()
		in.Set("skill", "nope")
		out, handled, _ := tr.execNative(nodebridge.TurnTool{Name: "Skill", Native: &nodebridge.TurnNativeTool{Kind: "Skill"}}, in, ai.ToolExecutionOptions{ToolCallID: "c", Ctx: context.Background()})
		return out, handled
	}
	local := &nodebridge.TurnNativeTools{Root: "/w", Skills: sk}
	local.TimeoutMs, local.LongTimeoutMs, local.MaxTimeoutMs = 60000, 60000, 60000
	if out, handled := exec(local); !handled || out != `Skill "nope" not found. Available skills: none` {
		t.Fatalf("local: %v %v", out, handled)
	}
	if out, handled := exec(&nodebridge.TurnNativeTools{Skills: sk, Remote: &nodebridge.TurnNativeRemote{Root: "/srv/app", HostID: "h1", Kinds: []string{"Read"}}}); handled {
		t.Fatalf("remote: Go ran Skill: %v", out)
	}
}
