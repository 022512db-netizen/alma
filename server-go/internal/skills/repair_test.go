package skills

import (
	"strings"
	"testing"
)

// alma-releases#730: skill extraction's "Trigger: …" left a plain
// description YAML refuses; #674: the same written by hand.
const brokenSkill = "---\nname: ethercat-cycle-budget-review\ndescription: 评估某项 CPU 开销是否会破坏 EtherCAT 的实时周期：按典型周期换算。Trigger: 评估原子同步开销、EtherCAT 周期余量\nallowed-tools:\n  - Bash\n  - Read\n---\n# Body\n"

func TestRepairedFrontmatterLoads(t *testing.T) {
	m := frontmatter.FindStringSubmatch(brokenSkill)
	if _, err := parseYAML(m[1]); err == nil {
		t.Fatal("the sample must be invalid YAML as written")
	}
	meta, body, ok := parseSkillMd(brokenSkill)
	if !ok {
		t.Fatal("a description holding \": \" must still load")
	}
	if d, _ := meta.Val("description").(string); !strings.HasSuffix(d, "Trigger: 评估原子同步开销、EtherCAT 周期余量") {
		t.Fatalf("description = %q", d)
	}
	if tools, _ := meta.Val("allowed-tools").([]any); len(tools) != 2 {
		t.Fatalf("allowed-tools = %v", meta.Val("allowed-tools"))
	}
	if body != "# Body" {
		t.Fatalf("body = %q", body)
	}
}

func TestSanitizeSkillMd(t *testing.T) {
	out := SanitizeSkillMd(brokenSkill)
	m := frontmatter.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("frontmatter lost: %q", out)
	}
	if _, err := parseYAML(m[1]); err != nil {
		t.Fatalf("still invalid: %v\n%s", err, out)
	}
	if !strings.HasSuffix(out, "---\n# Body\n") || !strings.Contains(out, "name: ethercat-cycle-budget-review\n") {
		t.Fatalf("the rest must stay as written: %q", out)
	}
	good := "---\nname: a\ndescription: \"x: y\"\n---\nbody"
	if SanitizeSkillMd(good) != good {
		t.Fatal("a valid file is written as is")
	}
	folded := "---\nname: a\ndescription: first line\n  then Trigger: b\n---\n"
	meta, _, ok := parseSkillMd(folded)
	if !ok || meta.Val("description") != "first line then Trigger: b" {
		t.Fatalf("continuation lines fold in: %v %v", ok, meta)
	}
}
