package app

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// SkillsSettings.tsx: Auto Skill Extraction, the count + Refresh / Open
// Folder row, the search box, the skills grouped by source in a 500-high
// scroller, each a card with its Switch, View Content and PathChip, and
// the Delete Skill AlertDialog.

func init() { settingsPages["skills"] = (*App).settingsSkills }

type skState struct {
	asked, loaded bool
	sockOn        bool
	skills        []api.SKSkill
	path          string
	refreshing    bool
	query         string
	focus         int // FocusBind: 1 asks for the search box
	expanded      string
	content       map[string]string
	loading       string
	del           g4Dlg
	delSkill      api.SKSkill
	deleting      bool
}

// skSources is the sections in order: source, title key, fallback, icon.
var skSources = []struct {
	src, key, fb string
	icon         *ui.SVG
}{
	{"bundled", "settings.skills.bundledSkills", "Built-in Skills", siSKPackage},
	{"personal", "settings.skills.personalSkills", "Personal Skills", siSKUser},
	{"claude-code", "settings.skills.claudeCodeSkills", "Claude Code Skills", siSKTerminal},
	{"codex", "settings.skills.codexSkills", "Codex CLI", siSKTerminal},
	{"marketplace", "settings.skills.marketplaceSkills", "Marketplace Skills", siSKStore},
	{"project", "settings.skills.projectSkills", "Project Skills", siSKFolderGit2},
}

func (a *App) skLoad(st *skState) {
	client, ctx := a.client, a.ctx
	if client == nil {
		return
	}
	go func() {
		list, err := client.SKSkills(ctx)
		path, _ := client.SKPath(ctx)
		a.update(func() {
			if err == nil {
				st.skills = list
			}
			st.loaded = true
			st.path = path
		})
	}()
	if !st.sockOn {
		// useSkills' skillsSyncClient: changes made elsewhere.
		st.sockOn = true
		sock := &api.Socket{URL: client.WSURL("/ws/skills")}
		sock.OnEvent = func(ev api.Event) { a.update(func() { skApplyEvent(st, ev) }) }
		go sock.Run(ctx)
	}
}

func skApplyEvent(st *skState, ev api.Event) {
	switch ev.Type {
	case "skills_refreshed":
		var list []api.SKSkill
		if json.Unmarshal(ev.Data, &list) == nil {
			st.skills = list
		}
	case "skill_updated":
		var sk api.SKSkill
		if json.Unmarshal(ev.Data, &sk) == nil {
			skReplace(st, sk)
		}
	case "skill_deleted":
		var d struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(ev.Data, &d) == nil {
			skRemove(st, d.ID)
		}
	}
}

func skReplace(st *skState, sk api.SKSkill) {
	for i := range st.skills {
		if st.skills[i].ID == sk.ID {
			st.skills[i] = sk
		}
	}
}

func skRemove(st *skState, id string) {
	out := st.skills[:0:0]
	for _, s := range st.skills {
		if s.ID != id {
			out = append(out, s)
		}
	}
	st.skills = out
}

func (a *App) skToggle(st *skState, id string, on bool) {
	client, ctx := a.client, a.ctx
	go func() {
		sk, err := client.SKSetEnabled(ctx, id, on)
		a.update(func() {
			if err != nil {
				// toast.error, then re-sync the list.
				a.showError(err.Error())
				a.skLoad(st)
				return
			}
			skReplace(st, sk)
		})
	}()
}

func (a *App) skRefresh(st *skState) {
	if st.refreshing {
		return
	}
	st.refreshing = true
	client, ctx := a.client, a.ctx
	go func() {
		// Refresh with a 500ms floor so the spin shows.
		start := time.Now()
		list, err := client.SKRefresh(ctx)
		if d := 500*time.Millisecond - time.Since(start); d > 0 {
			time.Sleep(d)
		}
		a.update(func() {
			st.refreshing = false
			if err == nil {
				st.skills = list
			}
		})
	}()
}

func (a *App) skDelete(st *skState) {
	if st.deleting {
		return
	}
	st.deleting = true
	id := st.delSkill.ID
	client, ctx := a.client, a.ctx
	go func() {
		err := client.SKDelete(ctx, id)
		a.update(func() {
			if err == nil {
				skRemove(st, id)
			}
			st.deleting = false
			st.del.open = false
		})
	}()
}

func (a *App) skLoadContent(st *skState, id string) {
	if st.content == nil {
		st.content = map[string]string{}
	}
	if _, ok := st.content[id]; ok {
		return
	}
	st.loading = id
	client, ctx := a.client, a.ctx
	go func() {
		sk, err := client.SKGet(ctx, id)
		a.update(func() {
			if err != nil {
				st.content[id] = "(Failed to load content)"
			} else {
				st.content[id] = sk.Content
			}
			if st.loading == id {
				st.loading = ""
			}
		})
	}()
}

func skMatch(s api.SKSkill, q string) bool {
	return strings.Contains(strings.ToLower(s.Name), q) || strings.Contains(strings.ToLower(s.Description), q) ||
		strings.Contains(strings.ToLower(s.Path), q)
}

func (a *App) settingsSkills(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[skState](s, "skills")
	T := g4T
	if !st.asked && a.client != nil {
		st.asked = true
		a.skLoad(st)
	}
	if !st.loaded {
		// isLoading: Loader2 h-8 w-8 centred in py-12.
		ui.Row(c).Justify(ui.Center).AlignItems(ui.Center).Padding(39, 0).Children(func() {
			ic := ui.Icon(c, siLoaderCircle).Size(26, 26).TextColor(p.MutedForeground)
			g4Spin(ic, ic)
		})
		return
	}
	// "/" (outside a text field) or ⌘F focuses the search.
	if c.Shortcut(0, ui.KeySlash) || c.Shortcut(ui.Cmd, ui.KeyF) {
		st.focus = 1
	}

	q := strings.ToLower(strings.TrimSpace(st.query))
	groups := make([][]api.SKSkill, len(skSources))
	total := 0
	for _, sk := range st.skills {
		for i, src := range skSources {
			if sk.Source == src.src && a.n1SkillFolderOn(sk.Source) && (q == "" || skMatch(sk, q)) {
				groups[i] = append(groups[i], sk)
				total++
			}
		}
	}

	ui.Column(c).Gap(13).Children(func() {
		a.skExtraction(c, p)
		a.n1SkillFoldersCard(c, p) // n1: other tools' skill folders (a38188b1)

		// Header
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Margin(0, 13, 0, 0).Children(func() {
			if len(st.skills) == 0 {
				g4Sm(c, T("settings.skills.noSkills", "No skills found"), p.MutedForeground)
			} else {
				g4Sm(c, T("settings.skills.skillsCount", "", "count", len(st.skills)), p.MutedForeground)
			}
			ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
				if g4Btn(c.Key("sk-refresh"), p, g4B{v: g4Outline, sm: true, icon: siSKRefreshCw, gap: 8.125, spin: st.refreshing,
					label: T("settings.skills.refresh", "Refresh"), disabled: st.refreshing}).Clicked() {
					a.skRefresh(st)
				}
				if g4Btn(c.Key("sk-folder"), p, g4B{v: g4Outline, sm: true, icon: siSKFolderOpen, gap: 8.125,
					label: T("settings.skills.openFolder", "Open Folder"), disabled: st.path == ""}).Clicked() {
					openExternal("file://" + st.path)
				}
			})
		})

		// Search
		if len(st.skills) > 0 {
			ui.Box(c).Margin(0, 13, 0, 0).Children(func() {
				in := g4Input(c.Key("sk-search"), p, &st.query, T("settings.skills.searchPlaceholder", "")).
					Padding(3.25, 9.75, 3.25, 26).FocusBind(&st.focus, 1)
				_ = in
				ui.Icon(c, siSKSearch).Size(14, 14).TextColor(p.MutedForeground).Absolute().Left(8.125).Top((swControlH - 14) / 2)
				if st.query != "" {
					g4Xs(c, fmt.Sprintf("%d/%d", total, len(st.skills)), p.MutedForeground).Absolute().Right(6.5).Top((swControlH - 13) / 2)
				}
			})
		}

		if len(st.skills) == 0 {
			ui.Column(c).AlignItems(ui.Center).Padding(39, 0).Children(func() {
				ui.Icon(c, siSKSparkles).Size(48, 48).TextColor(p.MutedForeground).Opacity(0.5).Margin(0, 0, 13, 0)
				g4Text(c, T("settings.skills.noSkillsHint", ""), 13, 18.2, 0, p.MutedForeground).Margin(0, 0, 6.5, 0)
				g4Xs(c, T("settings.skills.addSkillsHint", ""), p.MutedForeground)
			})
		} else {
			ui.Scroll(c.Key("sk-list")).Height(500).Children(func() {
				ui.Column(c).Gap(19.5).Padding(0, 13, 0, 0).Children(func() {
					if q != "" && total == 0 {
						ui.Column(c).AlignItems(ui.Center).Padding(26, 0).Children(func() {
							ui.Icon(c, siSKSearch).Size(32, 32).TextColor(p.MutedForeground).Opacity(0.5).Margin(0, 0, 6.5, 0)
							g4Sm(c, T("settings.skills.noResults", ""), p.MutedForeground)
						})
					}
					for i, src := range skSources {
						if len(groups[i]) == 0 {
							continue
						}
						ui.Column(c.Key("sk-sec-" + src.src)).Gap(6.5).Children(func() {
							ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
								ui.Icon(c, src.icon).Size(14, 14).TextColor(p.MutedForeground)
								g4Text(c, T(src.key, src.fb), textSm, 16.25, 500, p.MutedForeground)
								g4Badge(c, p, g4BadgeSecondary, strconv.Itoa(len(groups[i])), nil)
							})
							for _, sk := range groups[i] {
								a.skCard(c.Key(sk.ID), p, st, sk)
							}
						})
					}
				})
			})
		}
	})

	a.g4Modal(c, p, "sk-delete", &st.del, true, func(panel ui.Element) {
		g4AlertHeader(c, p, T("settings.skills.deleteConfirmTitle", "Delete Skill"), func() {
			g4Sm(c, T("settings.skills.deleteConfirmDesc", "", "name", st.delSkill.Name), p.MutedForeground)
		})
		g4AlertFooter(c, func() {
			if g4Btn(c.Key("sk-del-cancel"), p, g4B{v: g4Outline, label: T("common.cancel", "Cancel"), disabled: st.deleting}).Clicked() {
				st.del.open = false
			}
			ic := siSKTrash2
			if st.deleting {
				ic = siLoaderCircle
			}
			if g4Btn(c.Key("sk-del-ok"), p, g4B{v: g4Danger, icon: ic, spin: st.deleting, gap: 13, label: T("common.delete", "Delete"),
				disabled: st.deleting}).Clicked() && st.del.open {
				a.skDelete(st)
			}
		})
	})
}

type skChevKey struct{}

// skCard is renderSkillCard: Card gap-2 with the header (name, license
// badge, line-clamp-2 description, Switch) over the collapsible row.
func (a *App) skCard(c *ui.Context, p *theme.Palette, st *skState, sk api.SKSkill) {
	T := g4T
	open := st.expanded == sk.ID
	sCard(c, p, func() {
		ui.Row(c).AlignItems(ui.Start).Justify(ui.SpaceBetween).Padding(0, 13).Margin(0, 0, 4.875, 0).Children(func() {
			ui.Column(c).Gap(3.25).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Row(c).Gap(6.5).AlignItems(ui.Center).MinWidth(0).Children(func() {
					g4Text(c, sk.Name, textSm, 16.25, 600, p.Foreground).MaxLines(1).Ellipsis("…").Shrink(1).MinWidth(0)
					if sk.License != "" {
						g4Badge(c, p, g4BadgeOutline, sk.License, nil)
					}
				})
				g4Xs(c, sk.Description, p.MutedForeground).MaxLines(2).Ellipsis("…")
			})
			ui.Row(c).Gap(6.5).AlignItems(ui.Center).Margin(0, 0, 0, 6.5).Shrink(0).Children(func() {
				if sSwitch(c, p, sk.Name, sk.Enabled) {
					a.skToggle(st, sk.ID, !sk.Enabled)
				}
			})
		})
		ui.Column(c).Padding(0, 13).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				b := ui.ButtonBase(c.Key("sk-view")).Height(19.5).Padding(0, 8.125).Radius(swCardRadius).AlignItems(ui.Center).
					Label(T("settings.skills.viewContent", "View Content")).Shrink(0)
				if b.Hovered() {
					b.Background(p.Muted.Alpha(0.5))
				}
				b.Transition(colorFade(hoverDuration))
				rot := float32(0)
				if open {
					rot = 180
				}
				rot = fadeValue(b, skChevKey{}, rot, hoverDuration)
				b.Children(func() {
					ui.Icon(c, siSKChevronDown).Size(13, 13).TextColor(p.MutedForeground).Rotate(rot).Margin(0, 8.125, 0, 0)
					g4Text(c, T("settings.skills.viewContent", "View Content"), textXs, 13, 500, p.MutedForeground)
				})
				if b.Clicked() {
					if open {
						st.expanded = ""
					} else {
						st.expanded = sk.ID
						a.skLoadContent(st, sk.ID)
					}
				}
				ui.Row(c).Gap(3.25).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
					g4PathChip(c, p, sk.Path, 240)
					if sk.Source == "personal" {
						d := ui.ButtonBase(c.Key("sk-trash")).Size(19.5, 19.5).Radius(swCardRadius).Center().Label(T("common.delete", "Delete")).Shrink(0)
						fg := p.MutedForeground
						if d.Hovered() {
							fg = g4Red500
							d.Background(p.Muted.Alpha(0.5))
						}
						d.Transition(colorFade(hoverDuration))
						d.Children(func() { ui.Icon(c, siSKTrash2).Size(13, 13).TextColor(fadeColor(d, g4BtnFgKey{}, fg, hoverDuration)) })
						if d.Clicked() {
							st.delSkill = sk
							st.del.open = true
						}
					}
				})
			})
			if open {
				box := ui.Box(c).Margin(6.5, 0, 0, 0).Radius(3.25).Background(p.Muted.Alpha(0.5)).MaxHeight(200).Clip()
				box.Children(func() {
					ui.Scroll(c.Key("sk-content")).MaxHeight(200).Children(func() {
						ui.Box(c).Padding(9.75).Children(func() {
							if st.loading == sk.ID {
								ic := ui.Icon(c, siLoaderCircle).Size(13, 13).TextColor(p.MutedForeground)
								g4Spin(ic, ic)
								return
							}
							text, ok := st.content[sk.ID]
							if !ok {
								text = sk.Content
							}
							g4Xs(c, text, p.Foreground).Font(theme.FontMono)
						})
					})
				})
			}
		})
	}).Gap(6.5)
}

// skExtraction is the Auto Skill Extraction card (Card mr-4): the
// title + description with the Checkbox, and while enabled the
// minToolCalls Slider (3..15).
func (a *App) skExtraction(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	if s.local == nil { // rendered only with settings && onUpdate
		return
	}
	T := g4T
	enabled := s.get("skillExtraction.enabled") != false
	minCalls := 5.0
	if v, ok := s.get("skillExtraction.minToolCalls").(float64); ok {
		minCalls = v
	} else if v, ok := s.get("skillExtraction.minToolCalls").(int); ok {
		minCalls = float64(v)
	}
	autoSave := s.get("skillExtraction.autoSave") == true
	update := func(field string, v any) {
		m := map[string]any{}
		if cur, ok := s.get("skillExtraction").(map[string]any); ok {
			for k, x := range cur {
				m[k] = x
			}
		}
		m["enabled"] = enabled
		m["minToolCalls"] = minCalls
		m[field] = v
		s.set("skillExtraction", m)
	}
	sCard(c, p, func() {
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(0, 13, 9.75, 13).Margin(0, 0, 4.875, 0).Children(func() {
			ui.Column(c).Gap(3.25).Children(func() {
				g4Text(c, T("settings.skills.extraction.title", ""), textSm, 16.25, 600, p.Foreground)
				g4Xs(c, T("settings.skills.extraction.description", ""), p.MutedForeground)
			})
			if g4CheckBox(c.Key("sk-extract"), p, T("settings.skills.extraction.title", ""), enabled) {
				update("enabled", !enabled)
			}
		})
		if enabled {
			ui.Column(c).Gap(6.5).Padding(0, 13).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					g4Text(c, T("settings.skills.extraction.minToolCalls", ""), textXs, 13, 500, p.MutedForeground)
					g4Xs(c, strconv.Itoa(int(minCalls)), p.Foreground).FontWeight(500)
				})
				if v, ok := g4Slider(c.Key("sk-min"), p, minCalls, 3, 15, 1); ok {
					update("minToolCalls", v)
				}
				g4Text(c, T("settings.skills.extraction.minToolCallsHint", ""), 11, dnLH(11), 0, p.MutedForeground)
				// autoSave: off (the default) leaves an extracted skill a
				// suggestion its message's card creates or dismisses.
				ui.Row(c).AlignItems(ui.Center).Gap(6.5).Margin(6.5, 0, 0, 0).Children(func() {
					lbl := T("settings.skills.extraction.autoSave", "")
					if g4CheckBox(c.Key("sk-autosave"), p, lbl, autoSave) {
						update("autoSave", !autoSave)
					}
					g4Text(c, lbl, textXs, 13, 500, p.MutedForeground)
				})
			})
		}
	}).Margin(0, 13, 0, 0)
}

// g4CheckBox is the bare Radix Checkbox: size-4 (13), 4px corners,
// border-foreground/50, checked bg-primary with the size-3.5 Check. It
// reports a toggle.
func g4CheckBox(c *ui.Context, p *theme.Palette, label string, on bool) bool {
	box := ui.ButtonBase(c).Size(13, 13).Radius(4).Center().Shrink(0).Label(label).
		Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
	if on {
		box.Background(p.Primary).Border(1, p.Primary)
	} else {
		box.Border(1, p.Foreground.Alpha(0.5))
		if p.Dark {
			box.Background(p.Input.Alpha(0.3))
		}
	}
	if box.FocusVisible() {
		box.Shadow(0, 0, 0, 3, p.Ring.Alpha(0.5))
	}
	box.Children(func() {
		if on {
			ui.Icon(c, siCheck).Size(11.375, 11.375).TextColor(p.PrimaryForeground)
		}
	})
	return box.Clicked()
}

type g4ThumbRingKey struct{}

// g4Slider is the Radix Slider (single thumb): a 4.875 bg-muted
// rounded-full track with its bg-primary range, and a size-4 (13)
// bg-background border-primary thumb with shadow-sm, which grows a
// ring-4 ring/50 on hover, focus or drag. It returns the new value and
// whether it changed, rounded to step as Radix does.
func g4Slider(c *ui.Context, p *theme.Palette, value, lo, hi, step float64) (float64, bool) {
	if w3On() {
		return z6rSlider(c, value, lo, hi, step, "") // z6: the retro slider (z6r_slider.go)
	}
	v := value
	out, changed := value, false
	ui.Box(c).Height(4.875).FillWidth().Children(func() {
		s := ui.SliderBase(c, &v, lo, hi).Step(step).Absolute().Left(0).Right(0).Top(-4.0625).Height(13)
		w := s.Bounds().W
		pct := float32(0)
		if hi > lo {
			pct = float32((min(hi, max(lo, v)) - lo) / (hi - lo))
		}
		cx := pct*w + 6.5*(1-2*pct)
		px, py, over := s.PointerPosition()
		hov := over && px >= cx-6.5 && px <= cx+6.5 && py >= 0 && py <= 13
		ring := float32(0)
		if hov || s.FocusVisible() || s.Dragging() {
			ring = 1
		}
		ring = fadeValue(s, g4ThumbRingKey{}, ring, hoverDuration)
		s.Children(func() {
			ui.Box(c).Absolute().Left(0).Right(0).Top(4.0625).Height(4.875).Radius(2.4375).Clip().Background(p.Muted).Children(func() {
				ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Width(pct * w).Background(p.Primary)
			})
			th := ui.Box(c).Absolute().Left(cx-6.5).Top(0).Size(13, 13).Radius(6.5).Border(1, p.Primary).Background(p.Background).
				Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 1, 2, -1, ui.RGBA(0, 0, 0, 0.1))
			if ring > 0 {
				th.Shadow(0, 0, 0, 4, p.Ring.Alpha(0.5*ring))
			}
		})
		if s.Changed() && step > 0 {
			v = lo + math.Round((v-lo)/step)*step
			if v != value {
				out, changed = v, true
			}
		}
	})
	return out, changed
}
