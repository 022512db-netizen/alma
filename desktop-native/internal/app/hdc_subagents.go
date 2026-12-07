package app

// The subagents at work, beside the working bar (origin herdr/Subagents.tsx
// and ChatItems' SubagentDialog): a small pill with her face and how many
// there are, which lifts a card listing each one; a row opens that
// subagent's own log, followed every two seconds while it runs.

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdcSubagentPill is the subagents' place in the status bar over the
// composer: her face and how many, in words, as a ghost button that lifts
// the list. Beside a working turn it is one of the bar's segments, parted
// from the clock by a hairline; alone, the same bar capsule holds it.
func hdcSubagentPill(c *ui.Context, p *theme.Palette, ps *hdcPaneSt, count int, alone, leaving bool) {
	label := hdcPlural("herdr.subagent.pill", "{{count}} subagent working", "{{count}} subagents working", count)
	var host ui.Element
	if alone {
		host = hdcCapsule(c, p, "hdc-pill-bar").Padding(4.875)
	} else {
		host = ui.Row(c.Key("hdc-pill-seg")).Shrink(0).AlignItems(ui.Center).Gap(8.125)
	}
	host.TransformOrigin(.5, .5)
	// exit: opacity 0, scale 0.4 over LEAVE; alone, out of the flow (popLayout).
	hdcMoPlay(host, hdcMoPill, leaving, false, true)
	if leaving && alone {
		host.Absolute().Left(0).Top(0)
	}
	var clicked bool
	host.Children(func() {
		b := ui.ButtonBase(c.Key("hdc-pill")).Shrink(0).AlignItems(ui.Center).Gap(6.5).Radius(9999).
			MinHeight(hdcBarItemH).Padding(0, 6.5, 0, 4.875).Label(label)
		szTitleTip(c, p, b, label) // z6: title=, the system tooltip
		bg := rowHover(p).Alpha(0)
		if b.Hovered() || ps.subShown {
			bg = rowHover(p)
		}
		b.Background(bg).Transition(colorFade(hoverDuration))
		if b.Pressed() {
			b.Scale(.97, .97)
		}
		b.Children(func() {
			hdcFace(c, "face", 20, 0)
			ui.Row(c.Key("words")).Shrink(0).AlignItems(ui.Center).Gap(3.25).Children(func() {
				// popLayout: the old count rises out (y -6, LEAVE) over the new one.
				ui.Box(c.Key("n")).Shrink(0).Children(func() {
					kept := hdcKeepOn(c, ui.Box(c.Key("n-host")).Absolute().Size(0, 0), []int{count}, strconv.Itoa, hdcLeaveD)
					for _, k := range kept {
						if !k.Leaving {
							hdcRise(c, "n-"+k.Key, 6, hdcEnterD, ps.pillN != 0 && ps.pillN != count, func() {
								hdcPillCountText(c, p, k.Key)
							})
							continue
						}
						g := ui.Column(c.Key("n-" + k.Key)).Absolute().Top(0).Left(0).IgnoreInput(true)
						if first := ui.Local(g, hdcExitStKey{}, func() bool { return true }); *first {
							*first = false
							g.Jump(hdcExitKey{}, 1)
						}
						v := g.AnimateWith(hdcExitKey{}, 0, hdcLeaveD, hdcEaseOut)
						g.Opacity(v).Translate(0, -6*(1-v)).Children(func() {
							hdcPillCountText(c, p, k.Key)
						})
					}
				})
				// What the number counts, in words: a face and a bare "2" said
				// nothing until hovered.
				noun := hdcPlural("herdr.subagent.noun", "subagent", "subagents", count)
				ui.Text(c.Key("noun"), noun).FontSize(13).LineHeight(1.4).TextColor(p.MutedForeground).SingleLine().Shrink(0)
			})
		})
		clicked = b.Clicked()
		if !alone {
			hdcBarDivider(c, p)
		}
	})
	if leaving {
		return
	}
	ps.pillN = count
	if clicked {
		ps.subShown = !ps.subShown
	}
}

func hdcPillCountText(c *ui.Context, p *theme.Palette, n string) {
	ui.Text(c, n).FontSize(13).FontWeight(500).LineHeight(1.4).FontFeatures("tnum").TextColor(p.Foreground)
}

// hdcSubagentList is SubagentList: the card over the working bar.
func (a *App) hdcSubagentList(c *ui.Context, p *theme.Palette, ps *hdcPaneSt, subagents []herdr.ChatItem, leaving bool) {
	card := ui.Column(c.Key("hdc-sublist-card")).FillWidth().Margin(0, 0, 6.5, 0).Radius(22).Border(1, p.Border.Alpha(.7)).
		Background(p.Background.Alpha(.95)).BackdropBlur(8).Shadow(0, 4, 6, -1, ui.RGBA(0, 0, 0, .1)).Clip().TransformOrigin(0, 1)
	hdcMoPlay(card, hdcMoCard, leaving, false, true)
	card.Children(func() {
		// A long list scrolls inside the card rather than filling the pane.
		ui.Scroll(c.Key("scroll")).FillWidth().MaxHeight(236).Children(func() {
			rows := ui.Column(c.Key("rows")).FillWidth().Padding(4.875)
			// A finished subagent fades and shrinks out over 0.18s easeOut
			// (AnimatePresence, in the flow till then);
			kept := hdcKeepOn(c, rows, subagents, func(it herdr.ChatItem) string { return it.ID }, 180*time.Millisecond)
			// layout: then the rows glide to their places on SPRING. The
			// card stands on the working bar, so a short list closes
			// ranks from the bottom; one scrolling past 236px, from the top.
			keys := make([]string, 0, len(kept))
			for i := range kept {
				if kept[i].V.Tool != nil {
					keys = append(keys, kept[i].Key)
				}
			}
			flip := hdcFlipOn(c, rows, keys, rows.LayoutBounds().H <= 236).Inset(4.875, 4.875)
			rows.Children(func() {
				for i := range kept {
					it := &kept[i].V
					if it.Tool == nil {
						continue
					}
					row := ui.Column(c.Key("r-"+it.ID)).FillWidth().TransformOrigin(.5, 1)
					hdcMoPlay(row, hdcMoRow(i), kept[i].Leaving, flip.Held(kept[i].Key), true)
					flip.Item(row, kept[i].Key, false, 0) // in the flow till gone
					row.Children(func() {
						a.hdcSubagentRow(c, p, ps, it, i)
					})
				}
			})
			flip.Done()
		})
	})
}

// hdcSubagentRow is SubagentRow: what it was asked, its kind, how long.
func (a *App) hdcSubagentRow(c *ui.Context, p *theme.Palette, ps *hdcPaneSt, it *herdr.ChatItem, index int) {
	t := it.Tool
	title, ok := hdcStr(t.Input["description"])
	if !ok {
		title = t.Summary
		if title == "" {
			title = i18n.T("herdr.subagent.title", "Subagent")
		}
	}
	kind, ok := hdcStr(t.Input["subagent_type"])
	if !ok {
		kind = "general-purpose"
	}
	hint := i18n.T("herdr.subagent.openLog", "Open the subagent's log")
	b := ui.ButtonBase(c.Key("btn")).FillWidth().MinHeight(50).AlignItems(ui.Center).Gap(8.125).Radius(17).Padding(4.875, 6.5).
		Label(title)
	szTitleTip(c, p, b, hint) // z6: title=, the system tooltip
	if b.Hovered() {
		b.Background(p.Muted.Alpha(.7))
	}
	b.Transition(colorFade(hoverDuration))
	if b.Pressed() {
		b.Scale(.985, .985)
	}
	since := !it.Time.IsZero() && it.Time.Before(time.Now().Add(time.Minute))
	if since {
		hdcTick(c, it.Time)
	}
	b.Children(func() {
		ui.Box(c.Key("face")).Size(29.25, 29.25).Shrink(0).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			hdcFace(c, "f", 32, float32(index)*.9)
		})
		ui.Column(c.Key("txt")).Grow(1).MinWidth(0).Gap(1).Children(func() {
			// leading-[1.4] on both lines: 18.2 and 16.8 tall, as in Chrome.
			ui.Text(c, title).FontSize(13).FontWeight(500).LineHeight(1.4).TextColor(p.Foreground).SingleLine().Ellipsis("…").TextAlign(ui.Start)
			// Its kind, and what it is doing now (its latest step).
			line := kind
			if act := ps.subAct[t.ID]; act != "" && !t.Done {
				line = kind + " · " + act
			}
			hdcShimmer(c, p, "kind", line, 12).LineHeight(1.4).SingleLine().Ellipsis("…").MinWidth(0)
		})
		if since {
			ui.Text(c, hdcStopwatch(time.Since(it.Time))).FontSize(12).FontFeatures("tnum").TextColor(p.MutedForeground.Alpha(.8)).Shrink(0)
		}
		ui.Icon(c, hdciChevronRight).Size(11.375, 11.375).TextColor(p.MutedForeground.Alpha(.7)).Shrink(0)
	})
	if b.Clicked() {
		a.hdcOpenSubagent(ps, t)
	}
}

// hdcSubagentActivityEffect follows what each running subagent is doing:
// the last few items of its own transcript, every three seconds while any
// runs. A host that keeps no transcript for one is not asked again.
func (a *App) hdcSubagentActivityEffect(ps *hdcPaneSt, subagents []herdr.ChatItem) {
	sel := ps.sel
	ids := make([]string, 0, len(subagents))
	for i := range subagents {
		if t := subagents[i].Tool; t != nil && t.ID != "" {
			ids = append(ids, t.ID)
		}
	}
	dep := ""
	if len(ids) > 0 && sel != nil && sel.Backend != nil {
		dep = sel.Pane.ID + "|" + strings.Join(ids, ",")
	}
	ps.effect("subagent-activity", dep, func(ctx context.Context) {
		if dep == "" {
			return
		}
		skip := map[string]bool{}
		for ctx.Err() == nil {
			for _, id := range ids {
				if skip[id] {
					continue
				}
				r := sel.Backend.SubagentTail(ctx, sel.Pane.ID, id, 8)
				if ctx.Err() != nil {
					return
				}
				switch r.Phase {
				case "missing", "outdated":
					skip[id] = true
					continue
				case "ready":
				default:
					continue
				}
				act := hdcSubagentActivity(r.Items)
				a.update(func() {
					if ps.subAct == nil {
						ps.subAct = map[string]string{}
					}
					ps.subAct[id] = act
				})
			}
			if !hdcSleep(ctx, 3*time.Second) {
				return
			}
		}
	})
}

// hdcSubagentActivity is a subagent's latest step: the tool it called, or
// the first line of what it last said.
func hdcSubagentActivity(items []herdr.ChatItem) string {
	for i := len(items) - 1; i >= 0; i-- {
		it := &items[i]
		switch it.Kind {
		case herdr.KindTool:
			if it.Tool != nil {
				return strings.TrimSpace(it.Tool.Name + " " + it.Tool.Summary)
			}
		case herdr.KindAssistant:
			for _, l := range strings.Split(it.Text, "\n") {
				if l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#*->` ")); l != "" {
					return l
				}
			}
		}
	}
	return ""
}

// hdcSubagentCard is a Task/Agent call in the chat: its kind, what it was
// sent to do, and while it runs, its latest step. It stands on its own
// line rather than folding into the steps around it.
func (a *App) hdcSubagentCard(c *ui.Context, p *theme.Palette, ps *hdcPaneSt, t *herdr.ToolCall) {
	kind, _ := hdcStr(t.Input["subagent_type"])
	if kind == "" {
		kind = t.Name
	}
	title, _ := hdcStr(t.Input["description"])
	if title == "" {
		title = t.Summary
	}
	act := ""
	if !t.Done {
		act = ps.subAct[t.ID]
	}
	edge := p.Border.Alpha(.7)
	if t.IsError {
		edge = p.Destructive.Alpha(.35)
	}
	ui.Column(c.Key("tool:"+t.ID)).FillWidth().Radius(10).Border(1, edge).Background(p.Muted.Alpha(.35)).Clip().Children(func() {
		b := ui.ButtonBase(c.Key("btn")).FillWidth().MinWidth(0).Gap(6.5).AlignItems(ui.Center).Padding(6.5, 9.75).
			Label(title).Transition(colorFade(hoverDuration))
		szTitleTip(c, p, b, i18n.T("herdr.subagent.openLog", "Open the subagent's log"))
		if b.Hovered() {
			b.Background(rowHover(p))
		}
		b.Children(func() {
			ui.Icon(c, hdciUsers).Size(11.375, 11.375).TextColor(p.MutedForeground).Shrink(0)
			ui.Column(c.Key("txt")).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
				ui.Row(c.Key("head")).FillWidth().MinWidth(0).Gap(6.5).AlignItems(ui.Center).Children(func() {
					ui.Text(c, kind).FontSize(12.5).FontWeight(600).TextColor(p.Foreground).Shrink(0)
					ui.Text(c, title).FontSize(12.5).TextColor(p.MutedForeground).SingleLine().Ellipsis("…").MinWidth(0).Grow(1).Shrink(1).TextAlign(ui.Start)
				})
				if act != "" {
					ui.Text(c.Key("act"), act).FontSize(12).TextColor(p.MutedForeground.Alpha(.8)).SingleLine().Ellipsis("…").MinWidth(0).FillWidth().TextAlign(ui.Start)
				}
			})
			hdcToolStatus(c, p, t)
		})
		if b.Clicked() {
			a.hdcOpenSubagent(ps, t)
		}
	})
}

// ---- SubagentDialog ----

type hdcSubDlg struct {
	tool     *herdr.ToolCall
	open     bool
	pres     presence
	phase    string // loading | ready | missing | outdated | failed
	message  string
	typ      string
	finished bool
	items    []herdr.ChatItem
}

func (a *App) hdcOpenSubagent(ps *hdcPaneSt, t *herdr.ToolCall) {
	tc := *t
	ps.subDlg = hdcSubDlg{tool: &tc, open: true, phase: "loading", pres: ps.subDlg.pres}
}

// hdcSubagentDialog follows the subagent's transcript every two seconds
// until it finishes.
func (a *App) hdcSubagentDialog(c *ui.Context, p *theme.Palette, s *hdcState, ps *hdcPaneSt) {
	d := &ps.subDlg
	if d.tool == nil {
		return
	}
	t, opened := d.tool, d.tool
	sel := ps.sel
	dep := ""
	if d.open {
		dep = sel.Pane.ID + "|" + t.ID
	}
	ps.effect("subagent", dep, func(ctx context.Context) {
		if dep == "" {
			return
		}
		got := false
		for ctx.Err() == nil {
			r := sel.Backend.Subagent(ctx, sel.Pane.ID, opened.ID)
			if ctx.Err() != nil {
				return
			}
			if r.Phase == "ready" {
				got = true
			}
			a.update(func() {
				if ps.subDlg.tool != opened {
					return
				}
				switch {
				case r.Phase == "ready":
					ps.subDlg.items, ps.subDlg.typ, ps.subDlg.finished, ps.subDlg.phase = r.Items, r.Type, r.Finished, "ready"
				case !got:
					ps.subDlg.phase, ps.subDlg.message = r.Phase, r.Message
					if r.Phase == "failed" && r.Message == "" && r.Status != 0 {
						ps.subDlg.message = i18n.T("herdr.errors.http", "The computer answered with HTTP {{status}}.", "status", strconv.Itoa(r.Status))
					}
				}
			})
			if r.Done || (r.Phase == "ready" && r.Finished) {
				return
			}
			if !hdcSleep(ctx, 2*time.Second) {
				return
			}
		}
	})
	// TaskDetail reads the tool from the live transcript each render: its
	// result and done state land while the dialog is open.
	if lt := hdcLiveTool(s, d.tool.ID); lt != nil {
		t = lt
	}
	typ := d.typ
	if typ == "" {
		typ, _ = hdcStr(t.Input["subagent_type"])
	}
	// What it was sent to do names the dialog; its kind goes on the line
	// below, with how far it got.
	title, _ := hdcStr(t.Input["description"])
	var meta []string
	if title == "" {
		title, typ = typ, ""
	}
	if title == "" {
		title = i18n.T("herdr.subagent.title", "Subagent")
	}
	if typ != "" {
		meta = append(meta, typ)
	}
	running := !t.Done && !d.finished
	calls := 0
	for _, it := range d.items {
		if it.Kind == herdr.KindTool {
			calls++
		}
	}
	switch {
	case running:
		meta = append(meta, i18n.T("herdr.subagent.working", "Working"))
	case t.IsError:
		meta = append(meta, i18n.T("herdr.subagent.failed", "Failed"))
	default:
		meta = append(meta, i18n.T("herdr.subagent.done", "Done"))
	}
	if calls > 0 {
		meta = append(meta, hdcPlural("herdr.subagent.calls", "{{count}} tool call", "{{count}} tool calls", calls))
	}
	hdcDialog(c, p, "hdc-subagent", &d.pres, d.open, func() { d.open = false }, 720, .8, title, func() {
		ui.Column(c.Key("hdc-sub-body")).FillWidth().Padding(0, 19.5, 19.5, 19.5).Children(func() {
			ui.Text(c.Key("meta"), strings.Join(meta, " · ")).FontSize(12.5).TextColor(p.MutedForeground).TextAlign(ui.Start).Margin(-3.25, 0, 16.25, 0)
			switch d.phase {
			case "loading":
				ui.Row(c.Key("load")).FillWidth().Justify(ui.Center).Padding(32.5, 0).Children(func() {
					hdcSpin(c, 16.25, p.MutedForeground)
				})
			case "missing", "outdated":
				ui.Column(c.Key("miss")).FillWidth().Gap(9.75).Children(func() {
					msg := i18n.T("herdr.subagent.missing", "This Claude Code version keeps no transcript for the subagent.")
					if d.phase == "outdated" {
						msg = i18n.T("herdr.subagent.outdated", "Update Alma on your computer to follow the subagent's own steps. Its result is below.")
					}
					ui.Text(c, msg).FontSize(12.5).TextColor(p.MutedForeground).TextAlign(ui.Start)
					if t.Result != "" {
						a.hdcAssistant(c, p, ps, "", t.Result, false)
					}
				})
			case "failed":
				ui.Column(c.Key("fail")).FillWidth().AlignItems(ui.Center).Gap(3.25).Padding(32.5, 0).Children(func() {
					ui.Icon(c, hdciCircleAlert).Size(16.25, 16.25).TextColor(p.MutedForeground)
					ui.Text(c, i18n.T("herdr.subagent.loadFailed", "Couldn't load the subagent")).FontSize(13).FontWeight(500).TextColor(p.Foreground)
					ui.Text(c, d.message).FontSize(12).TextColor(p.MutedForeground).TextAlign(ui.Center)
				})
			case "ready":
				items := d.items
				ui.Column(c.Key("items")).FillWidth().Gap(16.25).Children(func() {
					// The prompt it was given: a quiet block, not a message
					// from the person.
					if len(items) > 0 && items[0].Kind == herdr.KindUser {
						hdcSubagentPrompt(c.Key("prompt"), p, ps, &items[0])
						items = items[1:]
					}
					// Its steps fold into lines as in the chat itself.
					for _, g := range hdcStepGroups(items) {
						ui.Column(c.Key("sg-" + g[0].ID)).FillWidth().Children(func() {
							if hdcIsStepsGroup(g) {
								a.hdcStepsGroup(c.Key("steps"), p, ps, g)
							} else {
								a.hdcItemView(c.Key("item"), p, ps, &g[0], nil) // no terminal for a subagent
							}
						})
					}
					// Its own spinner, unless the last step already spins.
					last := len(d.items) > 0 && d.items[len(d.items)-1].Kind == herdr.KindTool &&
						d.items[len(d.items)-1].Tool != nil && !d.items[len(d.items)-1].Tool.Done
					if running && !last {
						ui.Row(c.Key("more")).FillWidth().Justify(ui.Center).Padding(6.5, 0).Children(func() {
							hdcSpin(c, 13, p.MutedForeground)
						})
					}
				})
			}
		})
	})
	if !d.open && !d.pres.leaving {
		ps.stopEffect("subagent")
		d.tool = nil
	}
}

// hdcSubagentPrompt is what the subagent was asked, as plain text: four
// lines of it, the rest a click away.
func hdcSubagentPrompt(c *ui.Context, p *theme.Palette, ps *hdcPaneSt, it *herdr.ChatItem) {
	key := "prompt:" + it.ID
	open := ps.open[key]
	b := ui.ButtonBase(c).FillWidth().Radius(9.75).Background(p.Muted.Alpha(.6)).Padding(9.75, 13)
	fg := p.MutedForeground
	if b.Hovered() {
		fg = p.Foreground
	}
	fg = fadeColor(b, fgKey{}, fg, hoverDuration)
	b.Children(func() {
		t := ui.Text(c, strings.TrimSpace(hdcDisplayQueued(it.Text))).FontSize(13).LineHeight(1.6).TextColor(fg).TextAlign(ui.Start).FillWidth()
		if !open {
			t.MaxLines(4).Ellipsis("…")
		}
	})
	if b.Clicked() {
		hdcToggle(ps, key)
	}
}
