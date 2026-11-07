package app

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// 43f548c6 herdr chat cards: lib/herdr/taskCards.ts (which chats a turn
// handed coding work to) and components/herdr/HerdrChatCards.tsx.

// n3aHerdrChat is HerdrChatMade.
type n3aHerdrChat struct {
	paneID, agent, workspace string
	reused                   bool
}

// n3aHerdrLine is the fixed line `alma herdr new|send` prints.
var n3aHerdrLine = regexp.MustCompile(`Herdr chat (started|continued): (\S+) \[([a-z]+)\] in "([^"\n]*)"`)

// n3aTextOf is textOf: strings, arrays and object values, line-joined.
// Object keys go in sorted order (Go maps have none).
func n3aTextOf(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		parts := make([]string, len(x))
		for i, it := range x {
			parts[i] = n3aTextOf(it)
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = n3aTextOf(x[k])
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// n3aHerdrChats is herdrChatsInMessage: every chat the turn's tool calls
// handed work to, in order, each once.
func n3aHerdrChats(m *api.Message) []n3aHerdrChat {
	var out []n3aHerdrChat
	for i := range m.Message.Parts {
		pt := &m.Message.Parts[i]
		if !(strings.HasPrefix(pt.Type, "tool-") || pt.Type == "dynamic-tool") || len(pt.Output) == 0 {
			continue
		}
		var v any
		if json.Unmarshal(pt.Output, &v) != nil {
			continue
		}
		for _, mt := range n3aHerdrLine.FindAllStringSubmatch(y1ANSI.ReplaceAllString(n3aTextOf(v), ""), -1) {
			dup := false
			for _, o := range out {
				dup = dup || o.paneID == mt[2]
			}
			if !dup {
				out = append(out, n3aHerdrChat{paneID: mt[2], agent: mt[3], workspace: mt[4], reused: mt[1] == "continued"})
			}
		}
	}
	return out
}

// n3aHerdrDot is STATUS_DOT: amber-500, blue-500, emerald-500.
// z6: Tailwind v4 amber/blue/emerald-500 (the v3 hexes were here).
var n3aHerdrDot = map[herdr.AgentStatus]string{"blocked": "#fe9a00", "working": "#2b7fff", "done": "#00bc7d"}

// n3aHerdrCards is HerdrChatCards at the end of an assistant reply: `mt-4
// grid grid-cols-[repeat(auto-fit,minmax(16rem,1fr))] gap-2`. Electron's
// MessageContent adds its own gap-2 above mt-4 (19.5 in all); the native
// column already puts 13 between parts, so the margin here is 6.5.
func (a *App) n3aHerdrCards(c *ui.Context, p *theme.Palette, m *api.Message) {
	if m.Role() != "assistant" {
		return
	}
	chats := n3aHerdrChats(m)
	if len(chats) == 0 {
		return
	}
	var st *herdr.State
	if z6CardState != nil { // z6: a test's live herdr
		st = z6CardState()
	} else if reg := a.hds.reg; reg != nil && reg.State().Ready {
		store, _ := a.hdsWatch(herdr.LocalHostID)
		s := store.State()
		st = &s
	}
	s := a.n3aS()
	// auto-fit: as many 208-wide tracks as fit, the empty ones collapsed.
	const gap, track = 6.5, 208
	cols := 1
	if w := s.herdrW[m.ID]; w > 0 {
		cols = max(1, int((w+gap)/(track+gap)))
	}
	cols = min(cols, len(chats))
	grid := ui.Grid(c.Key("n3a-herdr-cards")).Columns(cols).Gap(gap).Margin(6.5, 0, 0, 0).FillWidth()
	if b := grid.Bounds(); b.W > 0 && b.W != s.herdrW[m.ID] {
		s.herdrW[m.ID] = b.W
		c.AnimationFrame()
	}
	grid.Children(func() {
		for _, ch := range chats {
			a.n3aHerdrCard(c.Key(ch.paneID), p, ch, st)
		}
	})
}

func (a *App) n3aHerdrCard(c *ui.Context, p *theme.Palette, ch n3aHerdrChat, st *herdr.State) {
	var pane *herdr.Pane
	gone := false
	if st != nil {
		for i := range st.Snapshot.Panes {
			if st.Snapshot.Panes[i].ID == ch.paneID {
				pane = &st.Snapshot.Panes[i]
			}
		}
		gone = st.Live && st.HerdrOnline && len(st.Snapshot.Panes) > 0 && pane == nil
	}
	status := herdr.AgentStatus("unknown")
	agent := ch.agent
	title := ""
	if pane != nil {
		if pane.AgentStatus != "" {
			status = pane.AgentStatus
		}
		if pane.Agent != "" {
			agent = pane.Agent
		}
		title = pane.TurnTitle
		if title == "" {
			title = pane.Title
		}
	}
	if title == "" {
		who := ch.agent
		switch who {
		case "claude":
			who = "Claude Code"
		case "codex":
			who = "Codex"
		}
		title = i18n.T("chat.herdrChat.onIt", "{{agent}} is on it", "agent", who)
	}
	kind := i18n.T("chat.herdrChat.started", "Started")
	switch {
	case gone:
		kind = i18n.T("chat.herdrChat.closed", "Closed")
	case ch.reused:
		kind = i18n.T("chat.herdrChat.continued", "Continued")
	}
	statusText := ""
	if !gone && pane != nil && status != "unknown" {
		statusText = i18n.T("chat.herdrChat.status."+string(status), string(status))
	}
	b := ui.ButtonBase(c).FillWidth().MinWidth(0).Gap(8.125).AlignItems(ui.Center).Justify(ui.Start).Radius(8.125).Clip().
		Border(1, p.Border).Padding(6.5, 8.125).Disabled(gone).
		Label(i18n.T("chat.herdrChat.open", "Open {{title}}", "title", title)).
		Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 1, 2, -1, ui.RGBA(0, 0, 0, 0.1))
	b.Transition(colorFade(hoverDuration))
	hov := b.Hovered() && !gone
	bg := p.Card.Alpha(.5)
	if hov {
		bg = p.Muted.Alpha(.5)
	}
	b.Background(bg)
	if gone {
		b.Opacity(.6).M3DisabledUndimmed() // z6: disabled:opacity-60 alone, not Disabled's half on top (0.3)
	}
	b.Children(func() {
		ui.Box(c).Size(26, 26).Shrink(0).Radius(radiusMd).Background(p.Muted).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			hdsAgentMarkSized(c, p, agent, 14, false)
		})
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			tt := ui.Text(c, title).FontSize(13).LineHeight(1.25).FontWeight(500).TextColor(p.Foreground).MaxLines(1).TextAlign(ui.Start)
			szTitleTip(c, p, tt, title) // z6: title=, the system tooltip
			ui.Row(c).Margin(1.625, 0, 0, 0).Gap(4.875).AlignItems(ui.Center).MinWidth(0).Children(func() {
				ui.Text(c, kind+" · "+ch.workspace).FontSize(11).LineHeight(1.25).TextColor(p.MutedForeground).MaxLines(1).Shrink(1).MinWidth(0)
				if statusText != "" {
					ui.Row(c).Shrink(0).Gap(3.25).AlignItems(ui.Center).Children(func() {
						if hex, ok := n3aHerdrDot[status]; ok {
							ui.Box(c).Size(4.875, 4.875).Radius(2.4375).Background(ui.Hex(hex))
						}
						ui.Text(c, statusText).FontSize(11).LineHeight(1.25).TextColor(p.MutedForeground).MaxLines(1)
					})
				}
			})
		})
		if !gone {
			op := float32(.6)
			if hov {
				op = 1
			}
			op = fadeValue(b, dimKey{}, op, hoverDuration)
			ui.Icon(c, msgIcArrowUpRight).Size(11.375, 11.375).Shrink(0).TextColor(p.MutedForeground).Opacity(op)
		}
	})
	if b.Clicked() && !gone {
		a.hdsOpenPane(herdr.LocalHostID, ch.paneID)
	}
}
