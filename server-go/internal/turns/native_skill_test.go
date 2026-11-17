package turns

import (
	"strings"
	"testing"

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
}
