package app

// The note at the top of the agents list while the old herdr still holds
// chats: one line and a button that moves them into Herdr Core
// (herdr/migrate.go). Once asked, the host moves the chats at work by
// themselves as each settles, so the note says how many will still move and
// which can't. Closed, it stays closed (alma.herdr.migrateClosed.<host>).

import (
	"context"
	"fmt"
	"log"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdsMigrateShown says whether the note shows for this host's state.
func hdsMigrateShown(m herdr.Migration, closed bool) bool {
	if closed || !m.Known || m.Core == string(herdr.SetupUnsupported) || m.Core == "" {
		return false
	}
	return m.Running || m.Legacy > 0 || (m.Started && m.Finished)
}

// hdsMigrateClosed: the user closed the note about this host.
func (s *hdsState) hdsMigrateClosed(host string) bool {
	if v, ok := s.migrateClosed[host]; ok {
		return v
	}
	var v string
	artPrefGet("alma.herdr.migrateClosed."+host, &v)
	if s.migrateClosed == nil {
		s.migrateClosed = map[string]bool{}
	}
	s.migrateClosed[host] = v == "1"
	return v == "1"
}

// hdsMigrateWhy is a reason a chat stayed, in the user's words.
func hdsMigrateWhy(reason string) string {
	switch reason {
	case "busy":
		return i18n.T("herdr.migrate.busy", "at work")
	case "running":
		return i18n.T("herdr.migrate.running", "running a program")
	case "unsupported":
		return i18n.T("herdr.migrate.unsupported", "can't reopen its session")
	}
	return i18n.T("herdr.migrate.failed", "didn't move")
}

// hdsFollowMove shows a moved chat's new pane in place of its old one.
func (a *App) hdsFollowMove(sel hdsSel) {
	if sel.Host == nil {
		return
	}
	pane := hdsActivePane(sel, a.cvRoute())
	if pane == "" || sel.State.Snapshot.FindPane(pane) != nil {
		return
	}
	if to := sel.State.MovedTo(pane); to != "" && sel.State.Snapshot.FindPane(to) != nil {
		a.hdsReplace(herdr.PaneRoute(sel.Host.ID, to))
	}
}

func (a *App) hdsMigrateNote(c *ui.Context, p *theme.Palette, sel hdsSel) {
	if sel.Host == nil || sel.Store == nil {
		return
	}
	s := &a.hds
	m := sel.State.Migration
	if !hdsMigrateShown(m, s.hdsMigrateClosed(sel.Host.ID)) {
		return
	}
	store := sel.Store
	host := sel.Host.ID
	start := func() {
		go func() {
			if err := store.Migrate(context.Background()); err != nil {
				log.Printf("herdr: moving into Herdr Core: %v", err)
			}
		}()
	}
	closeIt := func() {
		s.migrateClosed[host] = true
		artPrefSet("alma.herdr.migrateClosed."+host, "1")
	}
	// What is left: those that will move by themselves, and those that won't.
	waiting := m.Waiting()
	left := m.Skipped
	if m.Auto {
		left = m.Stuck
	}
	all := m.Started && m.Finished && m.Error == "" && m.Legacy == 0
	muted := p.MutedForeground
	ui.Column(c.Key("hds-migrate")).Shrink(0).Margin(4, 0, 6, 0).Padding(9, 10).Gap(3).Radius(8).
		Background(p.Muted.Alpha(0.5)).Border(1, p.Border).Transition(hdsItem()).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Start).Children(func() {
			var title string
			switch {
			case m.Running:
				hdsSpin(ui.Icon(c, hdsILoader2).Size(12, 12).Shrink(0).Margin(2.5, 0, 0, 0).TextColor(muted))
				title = i18n.T("herdr.migrate.moving", "Moving to Herdr Core… {{done}}/{{total}}",
					"done", strconv.Itoa(m.Done), "total", strconv.Itoa(m.Total))
			case m.Started && m.Finished && m.Error != "":
				title = i18n.T("herdr.migrate.error", "Couldn't move to Herdr Core")
			case all:
				title = i18n.T("herdr.migrate.all", "Every chat is on Herdr Core")
			case waiting > 0:
				title = i18n.T("herdr.migrate.waiting", "{{count}} chats will move to Herdr Core", "count", strconv.Itoa(waiting))
			case m.Auto:
				title = i18n.T("herdr.migrate.stuck", "{{count}} chats can't move to Herdr Core", "count", strconv.Itoa(len(left)))
			case m.Started && m.Finished:
				title = i18n.T("herdr.migrate.done", "Moved {{count}} to Herdr Core", "count", strconv.Itoa(m.Moved))
			default:
				title = i18n.T("herdr.migrate.prompt", "{{count}} chats are on the old herdr", "count", strconv.Itoa(m.Legacy))
			}
			ui.Text(c, title).Grow(1).FontSize(12).FontWeight(500).LineHeight(1.45).TextColor(p.Foreground)
			if !m.Running {
				x := ui.ButtonBase(c.Key("hds-migrate-x")).Size(18, 18).Radius(5).AlignItems(ui.Center).Justify(ui.Center).
					Label(i18n.T("common.close", "Close"))
				fg := muted
				if x.Hovered() {
					fg = p.Foreground
				}
				x.Children(func() { ui.Icon(c, hdsIX).Size(11, 11).TextColor(fg) })
				if x.Clicked() {
					closeIt()
				}
			}
		})
		detail := ""
		switch {
		case m.Running && m.Current != "":
			detail = m.Current
		case m.Started && m.Finished && m.Error != "":
			detail = m.Error
		case all || m.Running:
		case waiting > 0:
			detail = i18n.T("herdr.migrate.waitingWhy", "Each moves once it has been idle for a few minutes.")
		case m.Auto:
		case m.Started && m.Finished && len(m.Skipped) > 0:
			detail = i18n.T("herdr.migrate.left", "{{count}} stayed; they can move once they're idle:", "count", strconv.Itoa(len(m.Skipped)))
		case !m.Started:
			detail = i18n.T("herdr.migrate.why", "Herdr Core fits each terminal to the window, and each chat reopens with its conversation. Moved chats leave the herdr TUI: in a terminal, run hc to attach to them.")
		}
		if detail != "" {
			ui.Text(c, detail).FontSize(textXs).LineHeight(1.5).TextColor(muted).MaxLines(4).Ellipsis("…")
		}
		if !m.Running && !all && (m.Finished || m.Auto) {
			for i, sk := range left {
				if i == 4 {
					ui.Text(c, fmt.Sprintf("+%d", len(left)-i)).FontSize(textXs).LineHeight(1.5).TextColor(muted)
					break
				}
				hdsMigrateLine(c, p, a, sel, i, sk)
			}
		}
		if !m.Running && !m.Auto && m.CanStart() {
			label := i18n.T("herdr.migrate.start", "Move to Herdr Core")
			if m.Started {
				label = i18n.T("herdr.migrate.again", "Move the rest")
			}
			if g4Btn(c, p, g4B{v: g4Outline, sm: true, label: label}).Margin(6, 0, 0, 0).Clicked() {
				start()
			}
		}
	})
}

// hdsMigrateLine is a chat that stayed: its workspace, its title and why.
// Clicked, it opens the chat, so the user can find it.
func hdsMigrateLine(c *ui.Context, p *theme.Palette, a *App, sel hdsSel, i int, sk herdr.MigrateSkipped) {
	text := hdsMigrateLineText(sel.State.Snapshot, sk)
	pane := sel.State.Snapshot.FindPane(sk.PaneID)
	if pane == nil {
		ui.Text(c, text).FontSize(textXs).LineHeight(1.5).TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…")
		return
	}
	b := ui.ButtonBase(c.Key("hds-migrate-line-"+strconv.Itoa(i))).FillWidth().Radius(4).Label(text)
	fg := p.MutedForeground
	if b.Hovered() {
		fg = p.Foreground
	}
	b.Children(func() {
		ui.Text(c, text).FontSize(textXs).LineHeight(1.5).TextColor(fg).MaxLines(1).Ellipsis("…")
	})
	if b.Clicked() {
		a.hdsOpenPane(sel.Host.ID, sk.PaneID)
	}
}

func hdsMigrateLineText(snap herdr.Snapshot, sk herdr.MigrateSkipped) string {
	text := sk.Title + " · " + hdsMigrateWhy(sk.Reason)
	if pane := snap.FindPane(sk.PaneID); pane != nil {
		if ws := snap.SpaceOf(pane.WorkspaceID); ws != nil && ws.Label != "" {
			text = ws.Title() + " · " + text
		}
	}
	return text
}
