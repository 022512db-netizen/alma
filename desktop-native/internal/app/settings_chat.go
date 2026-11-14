package app

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ChatSettings.tsx: Chat Parameters, Response Settings, Selection
// Actions, Default Tool / Skill Selection, Sound Effects, Auto Compact
// and Hashline Edit, one Card each, space-y-6 apart.

func init() {
	settingsPages["chat"] = (*App).settingsChat
	// settingsApiService.ts's defaults for what a fresh profile lacks.
	for k, v := range map[string]any{
		"chat.temperature":                    0.7,
		"chat.maxTokens":                      2048.0,
		"chat.streamResponse":                 true,
		"chat.showTokenUsage":                 true,
		"chat.enableMarkdown":                 true,
		"chat.singleDollarTextMath":           false,
		"chat.infographicEnabled":             true,
		"chat.autoCollapseReasoning":          false,
		"chat.defaultToolSelection":           "auto",
		"chat.defaultSkillSelection":          "auto",
		"chat.soundEffects.enabled":           false,
		"chat.soundEffects.volume":            1.0,
		"chat.soundEffects.synthPreset":       "classic",
		"chat.autoCompact.enabled":            true,
		"chat.autoCompact.threshold":          80.0,
		"chat.autoCompact.keepRecentMessages": 4.0,
		"chat.autoSuggestions.enabled":        true,
		"tools.hashlineEdit":                  false,
	} {
		if _, ok := settingsDefaults[k]; !ok {
			settingsDefaults[k] = v
		}
	}
}

const (
	chatMaxSelectionActions = 3
	chatMaxActionLabel      = 24
	chatMaxActionPrompt     = 500
	chatCompactDefault      = "__conversation__"
)

// chatState is the Chat section's own state.
type chatState struct {
	labels, prompts []string // the selection-action inputs' text
}

// chatNum is safeNum: a finite number at path, or fallback.
func chatNum(s *settingsWindow, path string, fallback float64) float64 {
	switch v := s.get(path).(type) {
	case float64:
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			return v
		}
	case int:
		return float64(v)
	}
	return fallback
}

// chatSetIn is the TSX's { ...settings.chat.<obj>, [key]: v }: it writes
// the whole object at path, its missing fields from the defaults.
func chatSetIn(s *settingsWindow, path string, fields []string, key string, v any) {
	obj := map[string]any{}
	if m, ok := s.get(path).(map[string]any); ok {
		for k, e := range m {
			obj[k] = e
		}
	}
	for _, f := range fields {
		if _, ok := obj[f]; !ok {
			if d, ok := settingsDefaults[path+"."+f]; ok {
				obj[f] = d
			}
		}
	}
	obj[key] = v
	s.set(path, obj)
}

var (
	chatSoundFields   = []string{"enabled", "volume", "synthPreset"}
	chatCompactFields = []string{"enabled", "threshold", "keepRecentMessages"}
)

func (a *App) settingsChat(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	T := i18n.T
	ui.Column(c).Gap(19.5).Children(func() {
		a.chatParameters(c.Key("params"), p)
		a.chatResponse(c.Key("response"), p)
		a.chatSelectionActions(c.Key("selection"), p)
		chatRadioCard(c.Key("tools"), p, s, "chat.defaultToolSelection", "settings.chat.defaultToolSelection")
		chatRadioCard(c.Key("skills"), p, s, "chat.defaultSkillSelection", "settings.chat.defaultSkillSelection")
		a.chatSound(c.Key("sound"), p)
		a.chatAutoCompact(c.Key("compact"), p)
		a.ux25AutoSettleCard(c.Key("auto-settle"), p) // ux25_autosettle.go

		// Hashline Edit Mode: Card className="p-4".
		a2Card("settings-chat-hashline-edit", c.Key("hashline"), p, func() { // a2_anchor.go
			ui.Text(c, T("settings.chat.hashlineEdit", "Edit Tool Mode")).FontSize(textSm).FontWeight(600).LineHeight(lhSm).
				TextColor(p.Foreground).Margin(0, 0, 9.75, 0)
			label := T("settings.chat.hashlineEditLabel", "Hashline edit mode (experimental)")
			// Label is leading-none: its row is the 13px box's height.
			if sCheckbox(c, p, label, s.on("tools.hashlineEdit"), false) {
				s.set("tools.hashlineEdit", !s.on("tools.hashlineEdit"))
			}
			sDesc(c, p, T("settings.chat.hashlineEditDesc", "When enabled, the Read tool outputs LINE#HASH tags and the Edit tool references them instead of exact string matching. This improves edit reliability across all models by eliminating whitespace/content reproduction errors. Based on the hashline approach from oh-my-pi."), 0).
				Margin(6.5, 0, 0, 0)
		})
	})
}

func (a *App) chatParameters(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	T := i18n.T
	a2Card("settings-chat-parameters", c, p, func() { // a2_anchor.go
		sH3(c, p, T("settings.chat.chatParameters", "Chat Parameters"), 13)
		ui.Column(c).Gap(19.5).Children(func() {
			temp := chatNum(s, "chat.temperature", 0.7)
			ui.Column(c).Children(func() {
				sLabel(c, p, T("settings.chat.temperature", "Temperature")+": "+g2Num(temp)).Margin(0, 0, 6.5, 0)
				if v, ok := g2Slider(c.Key("temperature"), p, temp, 0, 2, 0.1); ok {
					s.set("chat.temperature", v)
				}
				ui.Row(c).Justify(ui.SpaceBetween).Margin(3.25, 0, 0, 0).Children(func() {
					for _, k := range []string{"conservativeDesc", "balancedDesc", "creativeDesc"} {
						sDesc(c, p, T("settings.chat."+k, ""), 0)
					}
				})
				sDesc(c, p, T("settings.chat.temperatureDesc", ""), 0).Margin(6.5, 0, 0, 0)
			})
			ui.Column(c).Children(func() {
				sFieldLabel(c, p, T("settings.chat.maxTokens", "Max Tokens"))
				if v, ok := g2NumberField(s, c, p, "maxTokens", int(chatNum(s, "chat.maxTokens", 2048)), 1, 8192); ok {
					s.set("chat.maxTokens", float64(v))
				}
				sDesc(c, p, T("settings.chat.maxTokensDesc", ""), 0).Margin(3.25, 0, 0, 0)
			})
		})
	})
}

func (a *App) chatResponse(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	T := i18n.T
	check := func(path, label, desc string, ml, hintML float32, on bool, set func(bool)) {
		if chatIndented(c.Key(path), ml, func(c *ui.Context) bool { return sCheckbox(c, p, label, on, false) }) {
			set(!on)
		}
		sDesc(c, p, desc, 0).Margin(0, 0, 0, hintML)
	}
	plain := func(path, key, descKey string) {
		check(path, T(key, ""), T(descKey, ""), 0, 22.75, s.on(path), func(v bool) { s.set(path, v) })
	}
	a2Card("settings-chat-response", c, p, func() { // a2_anchor.go
		sH3(c, p, T("settings.responseSettings", "Response Settings"), 13)
		sStack(c, 13, func() {
			plain("chat.streamResponse", "settings.enableStreamingResponse", "settings.chat.streamingResponseDesc")
			plain("chat.showTokenUsage", "settings.chat.showTokenUsage", "settings.chat.showTokenUsageDesc")
			plain("chat.enableMarkdown", "settings.enableMarkdownRendering", "settings.chat.markdownRenderingDesc")
			if s.on("chat.enableMarkdown") {
				for _, k := range []string{"singleDollarTextMath", "infographicEnabled"} {
					path := "chat." + k
					check(path, T("settings.chat."+k, ""), T("settings.chat."+k+"Desc", ""), 13, 35.75, s.on(path),
						func(v bool) { s.set(path, v) })
				}
			}
			plain("chat.autoCollapseReasoning", "settings.chat.autoCollapseReasoning", "settings.chat.autoCollapseReasoningDesc")
			check("chat.autoSuggestions.enabled", T("settings.chat.autoSuggestions.enable", ""), T("settings.chat.autoSuggestions.enableDesc", ""),
				0, 22.75, s.on("chat.autoSuggestions.enabled"), func(v bool) {
					chatSetIn(s, "chat.autoSuggestions", []string{"enabled"}, "enabled", v)
				})
			// openLinksInApp and browserAutoPip are on unless false.
			for _, k := range []string{"openLinksInApp", "browserAutoPip"} {
				path := "chat." + k
				on := s.get(path) != false
				check(path, T("settings.chat."+k, ""), T("settings.chat."+k+"Desc", ""), 0, 22.75, on, func(v bool) { s.set(path, v) })
			}
		})
	})
}

// chatActions reads chat.selectionActions verbatim (blank rows included).
func chatActions(s *settingsWindow) []map[string]any {
	var out []map[string]any
	if list, ok := s.get("chat.selectionActions").([]any); ok {
		for _, e := range list {
			m, _ := e.(map[string]any)
			if m == nil {
				m = map[string]any{}
			}
			out = append(out, m)
		}
	}
	return out
}

func chatSetActions(s *settingsWindow, acts []map[string]any) {
	list := make([]any, len(acts))
	for i, m := range acts {
		list[i] = m
	}
	s.set("chat.selectionActions", list)
}

func (a *App) chatSelectionActions(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[chatState](s, "chat")
	T := i18n.T
	acts := chatActions(s)
	// The inputs edit their own strings, which follow the settings.
	if len(st.labels) != len(acts) {
		st.labels, st.prompts = make([]string, len(acts)), make([]string, len(acts))
	}
	for i, m := range acts {
		l, _ := m["label"].(string)
		pr, _ := m["prompt"].(string)
		st.labels[i], st.prompts[i] = l, pr
	}
	a2Card("settings-chat-selection-actions", c, p, func() { // a2_anchor.go
		sH3(c, p, T("settings.chat.selectionActions.title", "Ask about selected text"), 6.5)
		sDesc(c, p, T("settings.chat.selectionActions.description", ""), 13)
		sStack(c, 9.75, func() {
			remove := -1
			for i := range acts {
				ui.Row(c.Key(fmt.Sprint("action-", i))).Gap(6.5).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Width(143).Shrink(0).Children(func() {
						l := st.labels[i]
						if g2Input(c.Key("label"), p, &l, T("settings.chat.selectionActions.labelPlaceholder", ""), chatMaxActionLabel).FillWidth().Changed() {
							acts[i] = chatWith(acts[i], "label", l)
							chatSetActions(s, acts)
						}
					})
					ui.Box(c).Grow(1).MinWidth(0).Children(func() {
						pr := st.prompts[i]
						if g2Input(c.Key("prompt"), p, &pr, T("settings.chat.selectionActions.promptPlaceholder", ""), chatMaxActionPrompt).FillWidth().Changed() {
							acts[i] = chatWith(acts[i], "prompt", pr)
							chatSetActions(s, acts)
						}
					})
					if chatGhostIcon(c.Key("remove"), p, siX, T("common.delete", "Delete"), 19.5, 11.375).Clicked() {
						remove = i
					}
				})
			}
			if remove >= 0 {
				acts = append(acts[:remove:remove], acts[remove+1:]...)
				chatSetActions(s, acts)
			}
			if len(acts) < chatMaxSelectionActions {
				if sButton(c.Key("add"), p, btnOutlineSm, T("settings.chat.selectionActions.add", "Add button"), false).AlignSelf(ui.Start).Clicked() {
					chatSetActions(s, append(acts, map[string]any{"label": "", "prompt": ""}))
				}
			}
		})
	})
}

// chatIndented runs fn inside a box with a left margin of ml.
func chatIndented(c *ui.Context, ml float32, fn func(*ui.Context) bool) bool {
	var hit bool
	ui.Box(c).Margin(0, 0, 0, ml).AlignSelf(ui.Start).Children(func() { hit = fn(c) })
	return hit
}

func chatWith(m map[string]any, k string, v any) map[string]any {
	out := map[string]any{}
	for kk, e := range m {
		out[kk] = e
	}
	out[k] = v
	return out
}

// chatGhostIcon is Button variant="ghost" size="icon-xs" (size-6) around
// one icon: hover:bg-muted/50.
func chatGhostIcon(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, size, iconSize float32) ui.Element {
	b := ui.ButtonBase(c).Size(size, size).Shrink(0).Radius(radiusMd).Justify(ui.Center).AlignItems(ui.Center).Label(label)
	if b.Hovered() {
		b.Background(p.Muted.Alpha(0.5))
	}
	b.Transition(colorFade(hoverDuration))
	return b.Children(func() { ui.Icon(c, icon).Size(iconSize, iconSize).TextColor(p.Foreground) })
}

// chatRadioCard is the Default Tool / Skill Selection card: an h3 and
// its hint over a RadioGroup of auto / all / none label cards (flex
// items-center p-3 border rounded-lg hover:bg-muted/50).
func chatRadioCard(c *ui.Context, p *theme.Palette, s *settingsWindow, path, key string) {
	T := i18n.T
	a2Card(a2ChatRadioID[path], c, p, func() { // a2_anchor.go
		sH3(c, p, T(key+".title", ""), 6.5)
		sDesc(c, p, T(key+".description", ""), 13)
		cur := s.str(path)
		if cur == "" {
			cur = "auto"
		}
		chatRadioGroup(c, func() {
			for _, v := range []string{"auto", "all", "none"} {
				sel := cur
				r := ui.RadioBase(c.Key(v), &sel, v).Padding(9.75).Border(1, p.Border).Radius(swCardRadius).AlignItems(ui.Center).
					Label(T(key+"."+v, ""))
				chatHoverBg(r, p)
				r.Children(func() {
					g2RadioDot(c, p, cur == v, r.FocusVisible())
					chatRadioText(c, p, T(key+"."+v, ""), T(key+"."+v+"Desc", "")).Margin(0, 0, 0, 9.75)
				})
				if r.Changed() || r.Clicked() {
					s.set(path, v)
				}
			}
		})
	})
}

// chatRadioGroup is RadioGroup className="space-y-3": grid gap-3, whose
// space-y-3 margins add to the gap.
func chatRadioGroup(c *ui.Context, fn func()) {
	ui.Column(c).Gap(chatRadioGap).Children(fn)
}

// chatRadioGap is the grid's gap-3 plus space-y-3's margin.
const chatRadioGap = 9.75 + 9.75

// chatHoverBg is hover:bg-muted/50 with transition-colors... the label
// cards have no transition class, so the change is immediate.
func chatHoverBg(e ui.Element, p *theme.Palette) {
	if e.Hovered() {
		e.Background(p.Muted.Alpha(0.5))
	}
}

// chatRadioText is `grid gap-1.5 leading-none`: a text-sm font-medium
// title over a text-xs muted hint.
func chatRadioText(c *ui.Context, p *theme.Palette, title, desc string) ui.Element {
	return ui.Column(c).Gap(4.875).Grow(1).MinWidth(0).Children(func() {
		ui.Text(c, title).FontSize(textSm).FontWeight(500).LineHeight(chatRadioTitleLH).TextColor(p.Foreground)
		sDesc(c, p, desc, 0)
	})
}

// chatRadioTitleLH is the title's line height: text-sm's own 16.25
// wins over the grid's leading-none.
const chatRadioTitleLH = lhSm

// chatSynthPresets is SYNTH_PRESETS without 'off', in order.
var chatSynthPresets = []struct{ key, name string }{
	{"classic", "Classic"}, {"ethereal", "Ethereal"}, {"digital", "Digital"}, {"retro", "Retro"},
}

func (a *App) chatSound(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	T := i18n.T
	enabled := s.on("chat.soundEffects.enabled")
	volume := chatNum(s, "chat.soundEffects.volume", 1)
	preset := s.str("chat.soundEffects.synthPreset")
	a2Card("settings-chat-sound-effects", c, p, func() { // a2_anchor.go
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Margin(0, 0, 13, 0).Children(func() {
			sH3(c, p, T("settings.soundEffects", "Sound Effects"), 0)
			chatCredit(c, p, T("settings.soundEffectsCredit", "Inspired by <author>Ryo Lu</author>'s <project>ryOS</project>, thanks!"))
		})
		sStack(c, 19.5, func() {
			if sCheckbox(c.Key("sound-enabled"), p, T("settings.chatUi.enableStreamingSoundEffects", ""), enabled, false) {
				chatSetIn(s, "chat.soundEffects", chatSoundFields, "enabled", !enabled)
			}
			sHint(c, p, T("settings.chatUi.streamingSoundEffectsDesc", ""), 0)
			if !enabled {
				return
			}
			ui.Column(c).Gap(13).Margin(0, 0, 0, 22.75).Children(func() {
				ui.Column(c).Children(func() {
					sLabel(c, p, T("settings.chatUi.soundPreset", "Sound Preset")).Margin(0, 0, 6.5, 0)
					chatRadioGroup(c, func() {
						for _, pr := range chatSynthPresets {
							sel := preset
							row := ui.Row(c.Key(pr.key)).Padding(9.75).Border(1, p.Border).Radius(swCardRadius).AlignItems(ui.Center).
								Justify(ui.SpaceBetween)
							chatHoverBg(row, p)
							row.Children(func() {
								r := ui.RadioBase(c.Key("radio"), &sel, pr.key).Gap(9.75).AlignItems(ui.Center).Label(pr.name)
								r.Children(func() {
									g2RadioDot(c, p, preset == pr.key, r.FocusVisible())
									desc := T("settings.chatUi.preset"+strings.ToUpper(pr.key[:1])+pr.key[1:]+"Desc", "")
									chatRadioText(c, p, pr.name, desc)
								})
								if r.Changed() || r.Clicked() {
									chatSetIn(s, "chat.soundEffects", chatSoundFields, "synthPreset", pr.key)
								}
								if chatPreviewButton(c.Key("preview"), p, T("settings.preview", "Preview"), textSm).Clicked() {
									chatPlayDemo(pr.key, volume)
								}
							})
						}
					})
					sDesc(c, p, T("settings.chatUi.presetHint", "", "preview", T("settings.preview", "Preview")), 0).Margin(6.5, 0, 0, 0)
				})
				ui.Column(c).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Margin(0, 0, 19.5, 0).Children(func() {
						sLabel(c, p, T("settings.chatUi.volumeLabel", "Volume: {{volume}}%", "volume", int(math.Round(volume*100))))
						if chatPreviewButton(c.Key("volume-preview"), p, T("settings.preview", "Preview"), textXs).Clicked() {
							chatPlayDemo(preset, volume)
						}
					})
					if v, ok := g2Slider(c.Key("volume"), p, volume, 0, 1, 0.05); ok {
						chatSetIn(s, "chat.soundEffects", chatSoundFields, "volume", v)
					}
					sDesc(c, p, T("settings.chatUi.adjustSynthVolume", ""), 0).Margin(3.25, 0, 0, 0)
				})
			})
		})
	})
}

// chatPreviewButton is the outline sm Preview button: Play w-3 h-3,
// the density's 6.5 gap, text-sm (or text-xs); size-sm's has-svg padding (8.45) beats
// the px-3 / px-2 classes.
func chatPreviewButton(c *ui.Context, p *theme.Palette, label string, size float32) ui.Element {
	b := ui.ButtonBase(c).Height(26).Padding(0, 8.45).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).Gap(6.5).
		Label(label).Shrink(0)
	polDenBtn(b, 26, false) // ui.density, size sm (cz)
	outlineSurface(b, p)
	var lh float32 = lhSm
	if size == textXs {
		lh = lhXs
	}
	return b.Children(func() {
		ui.Icon(c, siChatPlay).Size(9.75, 9.75).TextColor(p.Foreground)
		ui.Text(c, label).FontSize(size).FontWeight(500).LineHeight(lh).TextColor(p.Foreground).MaxLines(1)
	})
}

// chatCredit is the Trans credit line: text-xs muted, its <author> and
// <project> parts underlined links (hover:text-foreground).
func chatCredit(c *ui.Context, p *theme.Palette, msg string) {
	links := map[string]string{"author": "https://x.com/ryolu_", "project": "https://github.com/ryokun6/ryos"}
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		rest := msg
		for rest != "" {
			i := strings.Index(rest, "<")
			if i < 0 {
				sDesc(c, p, chatKeepSpaces(rest), 0).NoWrap().Shrink(0)
				break
			}
			if i > 0 {
				sDesc(c, p, chatKeepSpaces(rest[:i]), 0).NoWrap().Shrink(0)
			}
			rest = rest[i+1:]
			j := strings.Index(rest, ">")
			if j < 0 {
				break
			}
			tag := rest[:j]
			rest = rest[j+1:]
			end := strings.Index(rest, "</"+tag+">")
			if end < 0 {
				continue
			}
			inner := rest[:end]
			rest = rest[end+len(tag)+3:]
			url := links[tag]
			b := ui.ButtonBase(c.Key("credit-" + tag)).Label(inner)
			fg := p.MutedForeground
			if b.Hovered() {
				fg = p.Foreground
			}
			b.Children(func() {
				ui.Text(c, inner).FontSize(textXs).LineHeight(lhXs).TextColor(fg).Underline().NoWrap()
			})
			if b.Clicked() && url != "" {
				openExternal(url)
			}
		}
	})
}

// chatKeepSpaces makes a run's edge spaces no-break spaces, which the
// text layout keeps where it would trim plain ones.
func chatKeepSpaces(s string) string {
	t := strings.TrimLeft(s, " ")
	s = strings.Repeat("\u00a0", len(s)-len(t)) + t
	t = strings.TrimRight(s, " ")
	return t + strings.Repeat("\u00a0", len(s)-len(t))
}

func (a *App) chatAutoCompact(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	T := i18n.T
	enabled := s.on("chat.autoCompact.enabled")
	a2Card("settings-chat-auto-compact", c, p, func() { // a2_anchor.go
		ui.Row(c).Gap(6.5).AlignItems(ui.Center).Margin(0, 0, 13, 0).Children(func() {
			ui.Icon(c, siChatSparkles).Size(16.25, 16.25).TextColor(p.Primary)
			sH3(c, p, T("settings.chat.autoCompact.title", "Auto Compact"), 0)
		})
		sStack(c, 19.5, func() {
			if sCheckbox(c.Key("compact-enabled"), p, T("settings.chat.autoCompact.enable", ""), enabled, false) {
				chatSetIn(s, "chat.autoCompact", chatCompactFields, "enabled", !enabled)
			}
			sHint(c, p, T("settings.chat.autoCompact.enableDesc", ""), 0)
			if !enabled {
				return
			}
			ui.Column(c).Gap(19.5).Margin(0, 0, 0, 22.75).Children(func() {
				th := chatNum(s, "chat.autoCompact.threshold", 80)
				ui.Column(c).Children(func() {
					sLabel(c, p, T("settings.chat.autoCompact.threshold", "")+": "+g2Num(th)+"%").Margin(0, 0, 6.5, 0)
					if v, ok := g2Slider(c.Key("threshold"), p, th, 5, 95, 5); ok {
						chatSetIn(s, "chat.autoCompact", chatCompactFields, "threshold", v)
					}
					ui.Row(c).Justify(ui.SpaceBetween).Margin(3.25, 0, 0, 0).Children(func() {
						sDesc(c, p, T("settings.chat.autoCompact.thresholdEarly", ""), 0)
						sDesc(c, p, T("settings.chat.autoCompact.thresholdLate", ""), 0)
					})
					sDesc(c, p, T("settings.chat.autoCompact.thresholdDesc", ""), 0).Margin(6.5, 0, 0, 0)
				})
				ui.Column(c).Children(func() {
					sFieldLabel(c, p, T("settings.chat.autoCompact.keepRecentMessages", ""))
					ui.Box(c).Width(104).Children(func() {
						keep := int(chatNum(s, "chat.autoCompact.keepRecentMessages", 4))
						if v, ok := g2NumberField(s, c, p, "keepRecent", keep, 2, 20); ok {
							chatSetIn(s, "chat.autoCompact", chatCompactFields, "keepRecentMessages", float64(v))
						}
					})
					sDesc(c, p, T("settings.chat.autoCompact.keepRecentMessagesDesc", ""), 0).Margin(3.25, 0, 0, 0)
				})
				ui.Column(c).Children(func() {
					sFieldLabel(c, p, T("settings.chat.autoCompact.summaryModel", ""))
					cur := s.str("chat.autoCompact.summaryModel")
					if cur == "" {
						cur = chatCompactDefault
					}
					opts := []selOpt{{chatCompactDefault, T("settings.chat.autoCompact.summaryModelDefault", "")}}
					for _, m := range a.models {
						label := m.Name
						if label == "" {
							label = m.ID
						}
						opts = append(opts, selOpt{m.Key(), label})
					}
					ui.Box(c).FillWidth().MaxWidth(364).Children(func() {
						if v, ok := s.sSelect(c, p, "compact-model", cur, opts); ok {
							if v == chatCompactDefault {
								v = ""
							}
							chatSetIn(s, "chat.autoCompact", chatCompactFields, "summaryModel", v)
						}
					})
					sDesc(c, p, T("settings.chat.autoCompact.summaryModelDesc", ""), 0).Margin(6.5, 0, 0, 0)
				})
			})
		})
	})
}
