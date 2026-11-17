package turns

// The Skill tool in a Go turn: skill.ts's execute over the skills Node loaded
// at prepare (nodebridge.TurnNativeSkills). The content is read from the
// skill's SKILL.md when the tool runs. A name with a capital sigma (JS lowers
// it by position) and a SKILL.md the scan would no longer accept go to Node.

import (
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/htmlmd"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/skills"
)

func skillRun(sk *nodebridge.TurnNativeSkills, in *jsjson.Object) (any, error) {
	return skillRunWith(sk, in, skills.SkillBody)
}

func skillRunWith(sk *nodebridge.TurnNativeSkills, in *jsjson.Object, body func(dir string) (string, bool)) (any, error) {
	skill := in.GetString("skill")
	normalized, ok := skillLower(htmlmd.JSTrim(skill))
	if !ok {
		return nil, errNativeFallback
	}

	if b := sk.Boundary; b != nil && len(b.Skills) > 0 {
		allowed := false
		for _, s := range b.Skills {
			l, ok := skillLower(s)
			if !ok {
				return nil, errNativeFallback
			}
			if l == normalized {
				allowed = true
			}
		}
		if !allowed {
			return `Project "` + b.WorkspaceName + `" only allows these skills: ` + strings.Join(b.Skills, ", ") + `. "` + normalized + `" is outside the project boundary — ask the user to adjust the project settings if it is needed.`, nil
		}
	}

	var found *nodebridge.TurnNativeSkill
	for i := range sk.List {
		s := &sk.List[i]
		l, ok := skillLower(s.Name)
		if !ok {
			return nil, errNativeFallback
		}
		if found == nil && l == normalized {
			found = s
		}
	}
	if found == nil {
		for i := range sk.List {
			if sk.List[i].ID == skill {
				found = &sk.List[i]
				break
			}
		}
	}
	if found == nil {
		avail := strings.Join(sk.Available, ", ")
		if avail == "" {
			avail = "none"
		}
		return `Skill "` + skill + `" not found. Available skills: ` + avail, nil
	}
	if !found.Enabled {
		return `Skill "` + found.Name + `" exists but is currently disabled.`, nil
	}
	content, ok := body(found.Path)
	if !ok {
		return nil, errNativeFallback
	}
	return "# Skill: " + found.Name + "\n\n**Skill Directory:** `" + found.Path + "`\n\n" +
		`> **IMPORTANT:** When this skill references any files (templates, scripts, resources, etc.), you MUST use absolute paths based on the skill directory above. For example, if the skill mentions "templates/viewer.html", read it as "` + found.Path + `/templates/viewer.html".` +
		"\n\n---\n\n" + content + "\n\n---\nFollow the instructions above for your response. Remember to use absolute paths when accessing files in the skill directory.", nil
}

// skillLower is String.prototype.toLowerCase; ok is false for a capital
// sigma, which JS lowers by its position in the word.
func skillLower(s string) (string, bool) {
	if strings.ContainsRune(s, 'Σ') {
		return "", false
	}
	return jsLower(s), true
}
