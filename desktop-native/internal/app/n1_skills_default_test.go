package app

import "testing"

// Settings → Chat → default skill selection "none" must reach a new chat:
// the composer used to answer auto for every chat, so the setting did nothing.
func TestN1DefaultSkillSelection(t *testing.T) {
	for _, c := range []struct {
		set  any
		auto bool
	}{{nil, true}, {"auto", true}, {"none", false}} {
		a := &App{settingsTree: map[string]any{"chat": map[string]any{"defaultSkillSelection": c.set}}}
		sel := a.cmpSkills("")
		if sel.auto != c.auto || len(sel.ids) != 0 {
			t.Errorf("%v: got %+v", c.set, sel)
		}
		if j := cmpSelJSON(sel); !c.auto {
			if ids, ok := j.([]string); !ok || len(ids) != 0 {
				t.Errorf("%v: skillIds = %#v, want []", c.set, j)
			}
		}
	}
	a := &App{settingsTree: map[string]any{"chat": map[string]any{"defaultSkillSelection": "none"}}}
	a.cmp.skills = map[string]*cmpSel{"": {auto: true}}
	if !a.cmpSkills("").auto {
		t.Error("an explicit choice must win over the default")
	}
}
