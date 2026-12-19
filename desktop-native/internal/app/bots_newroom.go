package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// botsNewRoom is the sidebar's "New room" popover: bots pulled into a room
// from the Bots group (its header's +, Rooms' +, or a bot's "New room with
// @slug"), without a trip to Settings → Bots, whose form stays as it is.
type botsNewRoom struct {
	open bool
	// anchor is the header it drops from: "bots" or "rooms".
	anchor string
	pres   presence

	title    string
	members  []string // bot ids, in the order picked
	mode     string   // lead | roundtable | manual
	more     bool     // Max turns and Budget shown
	maxTurns string
	budget   string

	// refocus: a pick or a mode was clicked; the name field takes the
	// keys back, so Enter creates the room rather than pressing the
	// button clicked last.
	refocus bool

	busy bool
	err  string
}

// botsNewRoomMin is how many bots a room needs before it can be created.
const botsNewRoomMin = 2

var botsNewRoomModes = []string{"lead", "roundtable", "manual"}

// botsNewRoomOpen opens the popover under header anchor ("bots" or
// "rooms"), a fresh form, with bot preselect picked if it is one.
func (a *App) botsNewRoomOpen(anchor, preselect string) {
	if anchor == "rooms" && len(a.bots.rooms) == 0 {
		anchor = "bots"
	}
	nr := &a.bots.newRoom
	*nr = botsNewRoom{pres: nr.pres, open: true, anchor: anchor, mode: "lead", maxTurns: "8"}
	if preselect != "" && a.botsNewRoomBot(preselect) != nil {
		nr.members = []string{preselect}
	}
	// The popover drops from the header: open its group so the list it
	// talks about is in view.
	if anchor == "bots" && !a.sbBotsOpen("bots") {
		a.sbBotsSetOpen("bots", true)
	}
}

// botsNewRoomClose closes the popover; it plays its exit.
func (a *App) botsNewRoomClose() {
	a.bots.newRoom.open = false
}

// botsNewRoomBot is the enabled bot id, or nil.
func (a *App) botsNewRoomBot(id string) *api.BotProfile {
	for i := range a.bots.bots {
		if b := &a.bots.bots[i]; b.ID == id && b.Enabled {
			return b
		}
	}
	return nil
}

// botsNewRoomPicked is the picked bots still there, in the order picked.
func (a *App) botsNewRoomPicked() []*api.BotProfile {
	var out []*api.BotProfile
	for _, id := range a.bots.newRoom.members {
		if b := a.botsNewRoomBot(id); b != nil {
			out = append(out, b)
		}
	}
	return out
}

func (a *App) botsNewRoomToggle(id string) {
	nr := &a.bots.newRoom
	nr.refocus = true
	for i, m := range nr.members {
		if m == id {
			nr.members = append(nr.members[:i:i], nr.members[i+1:]...)
			return
		}
	}
	nr.members = append(nr.members, id)
}

// botsNewRoomAutoTitle is the title a room left unnamed takes: its
// members' names, "Designer + Product Manager".
func botsNewRoomAutoTitle(names []string) string {
	return strings.Join(names, " + ")
}

// botsNewRoomBody is the POST /api/rooms body the form makes, and whether
// it can be created: two bots at least.
func (a *App) botsNewRoomBody() (map[string]any, bool) {
	nr := &a.bots.newRoom
	picked := a.botsNewRoomPicked()
	if len(picked) < botsNewRoomMin {
		return nil, false
	}
	ids := make([]string, len(picked))
	names := make([]string, len(picked))
	for i, b := range picked {
		ids[i], names[i] = b.ID, b.Name
	}
	title := strings.TrimSpace(nr.title)
	if title == "" {
		title = botsNewRoomAutoTitle(names)
	}
	mode := nr.mode
	if mode == "" {
		mode = "lead"
	}
	body := map[string]any{
		"title":        title,
		"mode":         mode,
		"memberBotIds": ids,
	}
	if n, err := strconv.Atoi(strings.TrimSpace(nr.maxTurns)); err == nil && n > 0 {
		body["maxConsecutiveTurns"] = n
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(nr.budget), 64); err == nil && v >= 0 {
		body["budgetUsd"] = v
	}
	return body, true
}

// botsNewRoomCreate creates the room and opens its conversation, as
// Settings → Bots' form does (botsCreateRoom).
func (a *App) botsNewRoomCreate() {
	nr := &a.bots.newRoom
	client := a.client
	if client == nil || nr.busy {
		return
	}
	body, ok := a.botsNewRoomBody()
	if !ok {
		return
	}
	nr.busy, nr.err = true, ""
	go func() {
		room, err := client.CreateRoom(a.ctx, body)
		a.update(func() {
			nr.busy = false
			if err != nil {
				nr.err = err.Error()
				return
			}
			nr.open = false
			// The row shows at once, before the refresh lands.
			known := false
			for _, r := range a.bots.rooms {
				if r.ThreadID == room.ThreadID {
					known = true
					break
				}
			}
			if !known {
				a.bots.rooms = append(a.bots.rooms, *room)
			}
			if !a.sbBotsOpen("rooms") {
				a.sbBotsSetOpen("rooms", true)
			}
			a.fetchThreads()
			a.bots.loading = false
			a.botsRefresh()
			a.d6OpenThread(room.ThreadID)
		})
	}()
}

// sbBotsAddButton is a header's + (New room), there while the pointer is
// on the header (hov) or its popover is open, as Projects' Add Project is.
func (a *App) sbBotsAddButton(c *ui.Context, p *theme.Palette, key string, hov bool) {
	label := i18n.T("bots.sidebar.newRoom", "New room")
	b := ui.ButtonBase(c.Key("sb-bots-add-"+key)).Size(18, 18).Shrink(0).Radius(radiusMd).Justify(ui.Center).AlignItems(ui.Center).Label(label).Tooltip(label)
	if b.Hovered() {
		b.Background(p.Foreground.Alpha(0.06))
	}
	nr := &a.bots.newRoom
	o := float32(0)
	if hov || (nr.open && nr.anchor == key) {
		o = 1
	}
	b.Opacity(fadeValue(b, sbHoverKey{}, o, 200*time.Millisecond))
	b.Children(func() {
		ui.Icon(c, sbIPlus).Size(11, 11).TextColor(p.Foreground)
	})
	if b.Clicked() {
		if nr.open && nr.anchor == key {
			a.botsNewRoomClose()
		} else {
			a.botsNewRoomOpen(key, "")
		}
	}
}

// botsNewRoomPopover draws the popover under header (the "bots" or
// "rooms" one) while it is that one's.
func (a *App) botsNewRoomPopover(c *ui.Context, p *theme.Palette, header ui.Element, key string) {
	nr := &a.bots.newRoom
	if nr.anchor != key {
		return
	}
	open := nr.open
	shown := nr.pres.shown(open)
	if !shown {
		return
	}
	T := i18n.T
	picked := a.botsNewRoomPicked()
	_, valid := a.botsNewRoomBody()
	submit := func() {
		if valid {
			a.botsNewRoomCreate()
		}
	}
	ui.PopoverBase(c.Key("sb-newroom-"+key), header, &shown, func(panel ui.Element) {
		panel.AttachTo(header, ui.AnchorBottomStart, ui.AnchorTopStart).Margin(4, 0, 0, 0).MarginStart(4)
		nr.pres.menuPop(panel, open, 0, -4, 0, 0)
		popShadow(panel.Width(320).Radius(radiusXl).Background(p.Popover).Border(1, p.Border).Clip(), p)
		panel.Role(ui.RoleDialog).Label(T("bots.newRoom.title", "New room"))
		panel.Children(func() {
			ui.Column(c).FillWidth().Padding(12, 12, 10, 12).Gap(10).Children(func() {
				ui.Text(c, T("bots.newRoom.title", "New room")).FontSize(textSm).FontWeight(600).LineHeight(lhSm).TextColor(p.Foreground)

				in := artGInputSz(c.Key("nr-name"), p, &nr.title, T("bots.newRoom.namePlaceholder", "Room name (e.g. Launch Squad)"), 30, textSm, lhSm).
					FillWidth().OnSubmit(submit)
				if open && (nr.pres.entering || nr.refocus) {
					in.Focus()
					nr.refocus = false
				}

				if len(picked) > 0 {
					ui.Row(c.Key("nr-chips")).FillWidth().Wrap().Gap(4).Children(func() {
						for _, b := range picked {
							a.botsNewRoomChip(c, p, b)
						}
					})
				}

				a.botsNewRoomList(c, p)

				labels := make([]string, len(botsNewRoomModes))
				tips := make([]string, len(botsNewRoomModes))
				on := 0
				for i, m := range botsNewRoomModes {
					labels[i], tips[i] = botRoomModeShortLabel(m), botRoomModeLabel(m)
					if m == nr.mode {
						on = i
					}
				}
				ui.Row(c).FillWidth().Children(func() {
					if i := hdcSegments(c, p, "nr-mode", T("bots.newRoom.mode", "Mode"), labels, tips, on, false); i >= 0 {
						nr.mode = botsNewRoomModes[i]
						nr.refocus = true
					}
				})

				a.botsNewRoomMore(c, p, submit)

				if nr.err != "" {
					ui.Text(c, nr.err).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive).MaxLines(3)
				}

				ui.Row(c).FillWidth().Justify(ui.End).Gap(6).Padding(2, 0, 0, 0).Children(func() {
					if d6SmButton(c.Key("nr-cancel"), p, btnGhost, T("common.cancel", "Cancel"), false).Clicked() {
						a.botsNewRoomClose()
					}
					label := T("bots.newRoom.create", "Create room")
					if n := len(picked); n > 0 {
						label = T("bots.newRoom.createCount", "Create room ({{count}})", "count", n)
					}
					if d6SmButton(c.Key("nr-create"), p, btnPrimary, label, !valid || nr.busy).Clicked() {
						submit()
					}
				})
			})
		})
		if open {
			switch {
			case panel.OverlayShortcut(0, ui.KeyEscape), panel.PressedOutside():
				a.botsNewRoomClose()
			case panel.OverlayShortcut(0, ui.KeyEnter):
				submit()
			}
		}
	})
}

// botsNewRoomChip is a picked bot: its face and name, × to drop it.
func (a *App) botsNewRoomChip(c *ui.Context, p *theme.Palette, b *api.BotProfile) {
	id := b.ID
	label := i18n.T("bots.newRoom.remove", "Remove {{name}}", "name", b.Name)
	ch := ui.ButtonBase(c.Key("nr-chip-" + id)).Height(22).PaddingStart(3).PaddingEnd(5).Gap(4).AlignItems(ui.Center).Radius(11).
		Background(p.Foreground.Alpha(.06)).Label(label)
	if ch.Hovered() {
		ch.Background(p.Foreground.Alpha(.1))
	}
	ch.Transition(colorFade(hoverDuration))
	ch.Children(func() {
		botAvatar(c.Key("av"), p, b.Avatar, b.Color, b.Slug, 16, false)
		ui.Text(c, b.Name).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).MaxLines(1).Ellipsis("…").MaxWidth(110)
		ui.Icon(c, luX).Size(9, 9).TextColor(p.MutedForeground)
	})
	if ch.Clicked() {
		a.botsNewRoomToggle(id)
	}
}

// botsNewRoomList is every enabled bot, a check on the picked ones.
func (a *App) botsNewRoomList(c *ui.Context, p *theme.Palette) {
	nr := &a.bots.newRoom
	picked := map[string]bool{}
	for _, id := range nr.members {
		picked[id] = true
	}
	ui.Scroll(c.Key("nr-bots")).FillWidth().MaxHeight(196).Children(func() {
		ui.Column(c).FillWidth().Gap(1).Children(func() {
			for i := range a.bots.bots {
				b := &a.bots.bots[i]
				if !b.Enabled {
					continue
				}
				id := b.ID
				on := picked[id]
				row := ui.ButtonBase(c.Key("nr-bot-"+id)).FillWidth().Height(28).Padding(0, 6).Gap(7).AlignItems(ui.Center).Radius(radiusMd).Label(b.Name)
				row.Role(ui.RoleCheckBox).Checked(on)
				if row.Hovered() {
					row.Background(sbHoverFill(p))
				}
				row.Transition(colorFade(hoverDuration))
				row.Children(func() {
					botAvatar(c.Key("av"), p, b.Avatar, b.Color, b.Slug, 18, false)
					ui.Text(c, b.Name).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).MaxLines(1).Ellipsis("…").Grow(1).MinWidth(0)
					box := ui.Box(c.Key("ck")).Size(14, 14).Shrink(0).Radius(4).Justify(ui.Center).AlignItems(ui.Center)
					if on {
						box.Background(p.Primary)
					} else {
						box.Border(1, p.Input)
					}
					box.Children(func() {
						if on {
							ui.Icon(c, luCheck).Size(10, 10).TextColor(p.PrimaryForeground)
						}
					})
				})
				if row.Clicked() {
					a.botsNewRoomToggle(id)
				}
			}
		})
	})
}

// botsNewRoomMore is More, folded: Max turns and Budget, set seldom.
func (a *App) botsNewRoomMore(c *ui.Context, p *theme.Palette, submit func()) {
	nr := &a.bots.newRoom
	T := i18n.T
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		label := T("bots.newRoom.more", "More")
		b := ui.ButtonBase(c.Key("nr-more")).AlignSelf(ui.Start).Gap(3).AlignItems(ui.Center).Label(label).Expanded(nr.more)
		fg := p.MutedForeground
		if b.Hovered() {
			fg = p.Foreground
		}
		fg = fadeColor(b, fgKey{}, fg, hoverDuration)
		b.Children(func() {
			icon := luChevronRight
			if nr.more {
				icon = luChevronDown
			}
			ui.Icon(c, icon).Size(10, 10).TextColor(fg)
			ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(fg)
		})
		if b.Clicked() {
			nr.more = !nr.more
		}
		if !nr.more {
			return
		}
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, T("bots.newRoom.maxTurns", "Max turns")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
				artGInputSz(c.Key("nr-turns"), p, &nr.maxTurns, "8", 26, textXs, lhXs).Width(52).OnSubmit(submit)
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, T("bots.newRoom.budget", "Budget $")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
				artGInputSz(c.Key("nr-budget"), p, &nr.budget, T("bots.newRoom.optional", "Optional"), 26, textXs, lhXs).Width(76).OnSubmit(submit)
			})
		})
	})
}
