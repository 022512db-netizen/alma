package app

// What Claude Code shows under its prompt box (origin herdr/SessionInfo.tsx):
// the model and its effort, the permission mode when it isn't the default,
// the folder and branch, and how full the context is. Only what the
// transcript says shows; nothing is guessed.

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdcCwdMax: folders longer than this are cut in the middle.
const hdcCwdMax = 48

var (
	hdcEfforts = map[string]string{"low": "low effort", "medium": "medium effort", "high": "high effort",
		"xhigh": "extra high effort", "max": "max effort", "auto": "auto effort"}
	hdcModes = map[string]string{"plan": "plan mode", "acceptEdits": "accept edits", "bypassPermissions": "bypass permissions",
		"auto": "auto mode", "dontAsk": "don't ask"}
)

// hdcThousands is toLocaleString for an integer: 123,456.
func hdcThousands(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

func hdcSessionInfo(c *ui.Context, p *theme.Palette, st *herdr.AgentSettings, home string) {
	if st == nil {
		return
	}
	fg := p.MutedForeground
	type part struct {
		key, title, text, dim string
		icon                  *ui.SVG
		minW                  float32 // 0: shrink-0
	}
	var parts []part
	if st.Model != "" {
		level := ""
		if st.Effort != "" {
			level = st.Effort
			if en, ok := hdcEfforts[st.Effort]; ok {
				level = i18n.T("herdr.info.effort."+st.Effort, en)
			}
		}
		title := i18n.T("herdr.info.model", "Model: {{model}}", "model", st.Model)
		dim := ""
		if level != "" {
			title += "\n" + level
			dim = " · " + level
		}
		parts = append(parts, part{key: "model", icon: hdciBrain, title: title, text: herdr.ModelDisplayName(st.Model), dim: dim})
	}
	if st.PermissionMode != "" && st.PermissionMode != "default" {
		label := st.PermissionMode
		if en, ok := hdcModes[label]; ok {
			label = i18n.T("herdr.info.mode."+label, en)
		}
		parts = append(parts, part{key: "mode", icon: hdciShieldAlert, title: i18n.T("herdr.info.modeTitle", "Permission mode: {{mode}}", "mode", label), text: label})
	}
	if st.Cwd != "" {
		shown := herdr.AbbreviateHome(st.Cwd, home)
		parts = append(parts, part{key: "cwd", icon: hdciFolder, title: st.Cwd, text: herdr.TruncateMiddle(shown, hdcCwdMax), minW: 52})
		if st.GitBranch != "" {
			parts = append(parts, part{key: "branch", icon: hdciGitBranch, title: i18n.T("herdr.info.branch", "Git branch: {{branch}}", "branch", st.GitBranch),
				text: st.GitBranch, minW: 39})
		}
	}
	if st.ContextTokens != 0 {
		parts = append(parts, part{key: "context", icon: hdciLayers,
			title: i18n.T("herdr.info.contextTitle", "Context in use: {{tokens}} tokens (as of the latest reply)", "tokens", hdcThousands(st.ContextTokens)),
			text:  i18n.T("herdr.info.context", "{{tokens}} context", "tokens", herdr.CompactTokens(st.ContextTokens))})
	}
	if len(parts) == 0 {
		return
	}
	// flex-wrap gap-x-3 gap-y-0.5 px-1 pt-1.5 text-xs leading-4
	ui.Row(c.Key("hdc-session-info")).FillWidth().MinWidth(0).Wrap().AlignItems(ui.Center).GapX(9.75).GapY(1.625).
		Padding(4.875, 3.25, 0, 3.25).Unselectable().Children(func() {
		for _, pt := range parts {
			item := z6Title(c, p, ui.Row(c.Key(pt.key)).AlignItems(ui.Center).Gap(3.25).MaxWidthPercent(100), pt.title) // z6: title=, the system tooltip
			if pt.minW > 0 {
				item.MinWidth(pt.minW).Shrink(1)
			} else {
				item.Shrink(0)
			}
			item.Children(func() {
				ui.Icon(c, pt.icon).Size(9.75, 9.75).TextColor(fg).Shrink(0)
				spans := []ui.Span{{Text: pt.text, Color: fg}}
				if pt.dim != "" {
					// Chrome's " · " is ~1.5px narrower than ours: tighten it.
					dot, rest, _ := strings.Cut(pt.dim, "· ")
					spans = append(spans, ui.Span{Text: dot + "· ", Color: fg.Alpha(.7), LetterSpacing: -.5}, ui.Span{Text: rest, Color: fg.Alpha(.7)})
				}
				ui.RichText(c, spans...).FontSize(textXs).LineHeight(13 / textXs).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1).TextAlign(ui.Start)
			})
		}
	})
}
