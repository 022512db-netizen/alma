package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Settings → Git. The language AI-generated commit messages are written
// in (git.commitMessageLanguage, read by the server's
// generate-commit-message): its own choice, not the app's language, since
// a repo's history has a language of its own. Unset is English. And the
// Powered by Alma badge (git.poweredByAlma, off by default): PR
// descriptions, issues and docs Alma writes end with it, commits with a
// Powered-by trailer (turn-prompt.ts poweredByAlma, Discord: 周一凡).

func init() {
	settingsPages["git"] = (*App).settingsGit
	if _, ok := settingsDefaults["git.poweredByAlma"]; !ok {
		settingsDefaults["git.poweredByAlma"] = false
	}
}

var snGitCommit = lucideStroke(`<circle cx="12" cy="12" r="3"></circle><line x1="3" x2="9" y1="12" y2="12"></line><line x1="15" x2="21" y1="12" y2="12"></line>`, "1.6")

// gitCommitLanguages are the server's COMMIT_MESSAGE_LANGUAGES
// (electron/commitMessagePrompt.ts), each named in itself.
var gitCommitLanguages = []selOpt{
	{"en", "English"},
	{"zh", "简体中文"},
	{"zh-TW", "繁體中文"},
	{"ja", "日本語"},
	{"ko", "한국어"},
}

func (a *App) settingsGit(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	T := i18n.T
	val := s.str("git.commitMessageLanguage")
	if val == "" {
		val = "en"
	}
	sgStack(c, func() {
		sCard(c.Key("git-commit-message"), p, func() {
			ui.Column(c).Children(func() {
				sFieldLabel(c, p, T("settings.git.commitMessageLanguage", "Commit message language"))
				if v, ok := s.sSelect(c, p, "git-commit-language", val, gitCommitLanguages); ok {
					s.set("git.commitMessageLanguage", v)
				}
			})
		})
		sGroup(c.Key("git-powered-by"), p, "", func() {
			s.toggleRow(c, p, "settings-git-powered-by", "git.poweredByAlma",
				T("settings.git.poweredByAlma", "Powered by Alma badge"),
				T("settings.git.poweredByAlmaDesc", "PR descriptions, issues and docs Alma writes end with a small badge"), false)
		})
	})
}
