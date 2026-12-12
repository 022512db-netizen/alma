package skills

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Discord (xiaoyumuxi): the skill lists show a skill's description in the
// UI language. Every bundled skill carries description-zh and description-ja,
// and the model's description stays the English one.
func TestBundledSkillsHaveLocalizedDescriptions(t *testing.T) {
	files, _ := filepath.Glob("../../../electron/skills/bundled/*/SKILL.md")
	if len(files) == 0 {
		t.Fatal("no bundled skills found")
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		meta, _, ok := parseSkillMd(string(b))
		if !ok {
			t.Fatalf("%s: frontmatter does not parse", f)
		}
		o := fsSkill(filepath.Dir(f), "bundled", string(b), meta, "")
		d, _ := o.Val("descriptions").(*jsonx.Object)
		if d == nil {
			t.Fatalf("%s: no descriptions", f)
		}
		for _, l := range []string{"zh", "ja"} {
			if s, _ := d.Val(l).(string); s == "" {
				t.Errorf("%s: no description-%s", f, l)
			}
		}
		if s, _ := o.Val("description").(string); s == "" || s == d.Val("zh") {
			t.Errorf("%s: description changed", f)
		}
	}
}

func TestLocalizedDescriptionsAbsentWithoutKeys(t *testing.T) {
	meta, _, ok := parseSkillMd("---\nname: x\ndescription: y\n---\nbody")
	if !ok {
		t.Fatal("parse")
	}
	if _, has := fsSkill("/x", "personal", "", meta, "body").Get("descriptions"); has {
		t.Fatal("descriptions set without description-<lang> keys")
	}
}
