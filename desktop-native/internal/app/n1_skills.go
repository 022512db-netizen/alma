package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// a38188b1: ~/.agents/skills gets its own "agents" source (after Codex in
// both Settings → Skills and the composer's SkillSelectorPanel), and a
// whole folder of another tool's skills can be turned off.

func init() {
	for i, s := range skSources {
		if s.src == "codex" {
			n := skSources[i]
			n.src, n.key, n.fb = "agents", "settings.skills.agentsSkills", "Agent Skills"
			skSources = append(skSources[:i+1], append([]struct {
				src, key, fb string
				icon         *ui.SVG
			}{n}, skSources[i+1:]...)...)
			break
		}
	}
	for i, g := range cmpSkillGroups {
		if g.source == "codex" {
			n := cmpSkillGroups[i]
			n.source, n.key, n.fallback = "agents", "chat.skills.agents", "Agent Skills"
			cmpSkillGroups = append(cmpSkillGroups[:i+1], append([]struct {
				source, key, fallback string
				icon                  *ui.SVG
			}{n}, cmpSkillGroups[i+1:]...)...)
			break
		}
	}
}

// n1SkillFolders is SKILL_FOLDERS: settings key, label, path.
var n1SkillFolders = []struct{ folder, key, fb, path, source string }{
	{"claudeCode", "settings.skills.claudeCodeSkills", "Claude Code Skills", "~/.claude/skills", "claude-code"},
	{"codex", "settings.skills.codexSkills", "Codex CLI", "~/.codex/skills", "codex"},
	{"agents", "settings.skills.agentsSkills", "Agent Skills", "~/.agents/skills", "agents"},
	{"claudePlugins", "settings.skills.marketplaceSkills", "Marketplace Skills", "~/.claude/plugins", "marketplace"},
}

// n1SkillFolderOn is folderOn for a skill source: a folder turned off shows
// none of its skills right away; the list reloads without it once saved.
func (a *App) n1SkillFolderOn(source string) bool {
	for _, f := range n1SkillFolders {
		if f.source == source {
			return a.sw.get("skillFolders."+f.folder) != false
		}
	}
	return true
}

// n1SkillFoldersCard is the "skill-folders" Card (mr-4): a text-sm title,
// a text-xs description (CardHeader gap-1.5), then one row per folder (gap-3, space-y-2):
// label, PathChip max-w-[200px], Switch.
func (a *App) n1SkillFoldersCard(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	if s.local == nil {
		return // settings && onUpdate
	}
	sCard(c, p, func() {
		ui.Column(c).Gap(4.875).Padding(0, 13, 9.75, 13).Children(func() {
			g4Text(c, i18n.T("settings.skills.folders.title", "Skill folders from other tools"), textSm, 16.25, 600, p.Foreground)
			g4Xs(c, i18n.T("settings.skills.folders.description", ""), p.MutedForeground)
		})
		ui.Column(c).Gap(6.5).Padding(0, 13).Children(func() {
			for _, f := range n1SkillFolders {
				label := i18n.T(f.key, f.fb)
				on := a.n1SkillFolderOn(f.source)
				ui.Row(c.Key("n1-skf-" + f.folder)).AlignItems(ui.Center).Gap(9.75).Children(func() {
					g4Sm(c, label, p.Foreground).Grow(1).Shrink(1).MinWidth(0).TextAlign(ui.Start)
					// The chip keeps its width (shrink-0) up to max-w-[200px].
					ui.Box(c).Shrink(0).Children(func() { g4PathChip(c, p, f.path, 200) })
					if sSwitch(c.Key("n1-skf-sw-"+f.folder), p, label, on) {
						m := map[string]any{}
						if cur, ok := s.get("skillFolders").(map[string]any); ok {
							for k, v := range cur {
								m[k] = v
							}
						}
						m[f.folder] = !on
						s.set("skillFolders", m)
					}
				})
			}
		})
	}).Margin(0, 13, 0, 0)
}
