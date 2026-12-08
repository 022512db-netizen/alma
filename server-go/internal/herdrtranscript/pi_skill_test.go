package herdrtranscript

import "testing"

// pi's /skill:<name> puts the whole SKILL.md in front of what the user typed (Discord: czr).
func TestPiSkillMessage(t *testing.T) {
	skill := "<skill name=\"czr-mode\" location=\"C:\\Users\\c\\.pi\\agent\\skills\\czr-mode\\SKILL.md\">\nReferences are relative to C:\\x.\n\n# czr mode\n\nA long body.\n</skill>"
	got := userItems("u1", "", skill+"\n\nfix the build", nil)
	if len(got) != 2 || got[0].ID != "u1:skill" || got[0].Kind != "notice" || got[0].Text != "/skill:czr-mode" || got[0].Command != "input" ||
		got[1].ID != "u1" || got[1].Kind != "user" || got[1].Text != "fix the build" {
		t.Fatalf("with text: %+v", got)
	}
	got = userItems("u2", "", skill, nil)
	if len(got) != 1 || got[0].Text != "/skill:czr-mode" {
		t.Fatalf("alone: %+v", got)
	}
}
