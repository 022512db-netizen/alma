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

// What Claude Code shows under its prompt box no longer sits in a band of
// its own under the composer: the model and the permission mode ride in
// the composer's tool row (hdcComposerInfo), how full the context is by
// the send button (hdcContextMeter), and the branch and folder go up to
// the title (hdcBranch), so the composer reads as one quiet box.

// hdcComposerInfo is the model · effort and, when it isn't the default,
// the permission mode, after the attach button.
func hdcComposerInfo(c *ui.Context, p *theme.Palette, st *herdr.AgentSettings) {
	if st == nil {
		return
	}
	if st.Model != "" {
		level := ""
		if st.Effort != "" {
			level = st.Effort
			if en, ok := hdcEfforts[st.Effort]; ok {
				level = i18n.T("herdr.info.effort."+st.Effort, en)
			}
		}
		title := i18n.T("herdr.info.model", "Model: {{model}}", "model", st.Model)
		if level != "" {
			title += "\n" + level
		}
		item := z6Title(c, p, ui.Row(c.Key("hdc-info-model")).AlignItems(ui.Center).Height(22.75).Padding(0, 4.875).MinWidth(39).Shrink(1), title) // z6: title=, the system tooltip
		fg := p.MutedForeground
		item.Children(func() {
			spans := []ui.Span{{Text: herdr.ModelDisplayName(st.Model), Color: fg}}
			if level != "" {
				// Chrome's " · " is ~1.5px narrower than ours: tighten it.
				spans = append(spans, ui.Span{Text: " · ", Color: fg.Alpha(.7), LetterSpacing: -.5}, ui.Span{Text: level, Color: fg.Alpha(.7)})
			}
			ui.RichText(c, spans...).FontSize(textXs).LineHeight(lhXs).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1).TextAlign(ui.Start)
		})
	}
	if st.PermissionMode != "" && st.PermissionMode != "default" {
		label := st.PermissionMode
		if en, ok := hdcModes[label]; ok {
			label = i18n.T("herdr.info.mode."+label, en)
		}
		item := z6Title(c, p, ui.Row(c.Key("hdc-info-mode")).AlignItems(ui.Center).Gap(3.25).Height(22.75).Padding(0, 4.875).MinWidth(39).Shrink(1),
			i18n.T("herdr.info.modeTitle", "Permission mode: {{mode}}", "mode", label))
		item.Children(func() {
			ui.Icon(c, hdciShieldAlert).Size(9.75, 9.75).TextColor(p.MutedForeground).Shrink(0)
			ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
		})
	}
}

// hdcContextMeter is how full the context is, "48k", by the send button;
// the exact count is its tooltip.
func hdcContextMeter(c *ui.Context, p *theme.Palette, st *herdr.AgentSettings) {
	if st == nil || st.ContextTokens == 0 {
		return
	}
	title := i18n.T("herdr.info.contextTitle", "Context in use: {{tokens}} tokens (as of the latest reply)", "tokens", hdcThousands(st.ContextTokens))
	item := z6Title(c, p, ui.Row(c.Key("hdc-info-context")).AlignItems(ui.Center).Gap(3.25).Height(22.75).Padding(0, 4.875).Shrink(0), title)
	item.Children(func() {
		ui.Icon(c, hdciLayers).Size(9.75, 9.75).TextColor(p.MutedForeground).Shrink(0)
		ui.Text(c, herdr.CompactTokens(st.ContextTokens)).FontSize(textXs).LineHeight(lhXs).FontFeatures("tnum").TextColor(p.MutedForeground).NoWrap()
	})
}

// hdcBranch is the session's branch beside the title, the folder in its
// tooltip; with no branch, the folder stays in the title's tooltip only.
func hdcBranch(c *ui.Context, p *theme.Palette, st *herdr.AgentSettings, home string) {
	if st == nil || st.Cwd == "" || st.GitBranch == "" {
		return
	}
	title := i18n.T("herdr.info.branch", "Git branch: {{branch}}", "branch", st.GitBranch) + "\n" + herdr.AbbreviateHome(st.Cwd, home)
	item := z6Title(c, p, ui.Row(c.Key("hdc-branch")).AlignItems(ui.Center).Gap(3.25).MinWidth(39).Shrink(2), title)
	item.Children(func() {
		ui.Icon(c, hdciGitBranch).Size(9.75, 9.75).TextColor(p.MutedForeground).Shrink(0)
		ui.Text(c, st.GitBranch).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
	})
}
