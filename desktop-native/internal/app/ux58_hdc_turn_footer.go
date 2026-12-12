package app

// ---- ux58: a herdr chat turn's footer ----
//
// T3Code ends an agent's reply with a copy button and when it was said,
// and the turn with how long it worked; Alma's own chat does the same. A
// herdr chat's text could only be selected by hand, its times weren't
// shown, and the stopwatch went with the working bar. Now the last reply
// of a finished turn carries "Worked for 4m 12s" and, on hover, Copy (the
// turn's whole reply) and the time; a sent message shows Copy and its
// time on hover too.

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ux58End is a finished turn, at its last reply.
type ux58End struct {
	text   string           // the turn's replies, in order
	worked time.Duration    // from the message that started it to its last item
	at     time.Time        // the last reply's time
	files  []hdcChangedFile // what the turn changed (hdc_changed.go)
}

// ux58Ends maps the last reply of each finished turn to the turn. The turn
// still going (working) has none yet.
func ux58Ends(items []herdr.ChatItem, working bool) map[string]ux58End {
	ends := map[string]ux58End{}
	var start, last time.Time
	var texts []string
	lastID := ""
	var lastAt time.Time
	var chg hdcChanges
	flush := func() {
		if lastID != "" {
			e := ux58End{text: strings.Join(texts, "\n\n"), at: lastAt, files: chg.files}
			if !start.IsZero() && last.After(start) {
				e.worked = last.Sub(start)
			}
			ends[lastID] = e
		}
		texts, lastID, chg = nil, "", hdcChanges{}
	}
	for i := range items {
		it := &items[i]
		if it.Kind == herdr.KindUser && !it.Queued {
			flush()
			start, last = it.Time, time.Time{}
			continue
		}
		if !it.Time.IsZero() {
			last = it.Time
		}
		if it.Kind == herdr.KindTool {
			chg.add(it.Tool)
		}
		if it.Kind == herdr.KindAssistant && strings.TrimSpace(it.Text) != "" {
			texts = append(texts, it.Text)
			lastID, lastAt = it.ID, it.Time
		}
	}
	if !working {
		flush()
	}
	return ends
}

// ux58Copy is the copy button: a check and green for a moment once it has.
func (a *App) ux58Copy(c *ui.Context, p *theme.Palette, key, text string) {
	btn := ghostIcon{w: iconBtn, radius: radiusXl, icon: 9.8, fg: p.MutedForeground, hoverBg: p.Muted.Alpha(.5), dur: 200 * time.Millisecond}
	icon := luCopy
	if a.ux21Copied(c, key) {
		btn.fg, btn.scale, icon = ui.Hex("#709476"), 1.1, luCheck
		if p.Dark {
			btn.fg = ui.Hex("#9ac3a4")
		}
	}
	if btn.build(c.Key(key), p, icon, i18n.T("chat.messageMenu.copy", "Copy")).Clicked() {
		a.ux21Copy(c, key, text)
	}
}

// ux58Time is a message's time, the full date on hover.
func ux58Time(c *ui.Context, p *theme.Palette, t time.Time) {
	if t.IsZero() {
		return
	}
	at := t.UTC().Format(time.RFC3339Nano)
	ui.MarkBlock(ui.Text(c, clockTime(at)).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Tooltip(fxSentAtFull(at)), true)
}

// ux58Footer is what closes a finished turn, under its last reply: the
// reply's actions on hover, with the turn's "+N −M" (hdc_changed.go) when
// it changed files, then Worked for as a centred divider, hairlines either
// side, that sets the turn apart from the next one.
// reply, when set, is Reply among the hover actions (hdc_cite.go).
func (a *App) ux58Footer(c *ui.Context, p *theme.Palette, id string, e ux58End, hovered bool, reply, changes func()) {
	worked := e.worked >= 10*time.Second
	ui.Column(c.Key("ux58-end")).FillWidth().Children(func() {
		// The changes stat lasts; Copy and the time fade in after it on
		// hover, so nothing moves.
		ui.Row(c.Key("ux58-foot")).Height(iconBtn).Gap(3.25).AlignItems(ui.Center).Margin(-6.5, 0, 0, 0).Children(func() {
			if changes != nil {
				changes()
			}
			acts := ui.Row(c.Key("acts")).Gap(3.25).AlignItems(ui.Center)
			if len(e.files) > 0 {
				acts.MarginStart(6.5)
			}
			toolbarFade(acts, hovered || a.ux21Copied(c, "ux58:"+id))
			acts.Children(func() {
				ux58Time(c, p, e.at)
				a.ux58Copy(c, p, "ux58:"+id, e.text)
				btn := ghostIcon{w: iconBtn, radius: radiusXl, icon: 9.8, fg: p.MutedForeground, hoverBg: p.Muted.Alpha(.5)}
				a.ltButton(c, p, btn) // lt_live.go: Original → Bilingual → Translation
				if reply != nil {
					if btn.build(c.Key("ux58-reply"), p, n3aIcReply, i18n.T("chat.reply.action", "Reply")).Clicked() {
						reply()
					}
				}
			})
		})
		if worked {
			ux58WorkedDivider(c, p, e.worked)
		}
	})
}

// ux58WorkedDivider is "—— Worked for 1m 00s ——": the words centred, a
// hairline either side.
func ux58WorkedDivider(c *ui.Context, p *theme.Palette, d time.Duration) {
	line := func(k string) {
		ui.Box(c.Key(k)).Grow(1).MinWidth(0).Height(.5).Background(p.Border)
	}
	ui.Row(c.Key("ux58-worked")).FillWidth().AlignItems(ui.Center).Gap(9.75).Margin(6.5, 0, 0, 0).Unselectable().Children(func() {
		line("l")
		ui.Text(c, i18n.T("chat.workedFor", "Worked for {{duration}}", "duration", fmtElapsed(int64(d.Round(time.Second)/time.Second)))).
			FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).NoWrap().Shrink(0)
		line("r")
	})
}

// ux58UserActs is a sent message's time, Copy, Retry and Edit
// (hdc_resend.go), Rewind (hdc_rewind.go), on hover, under it — as
// Alma's own chat has them.
func (a *App) ux58UserActs(c *ui.Context, p *theme.Palette, ps *hdcPaneSt, it *herdr.ChatItem, hovered bool) {
	key := "ux58u:" + it.ID
	row := ui.Row(c.Key("ux58-user")).Height(iconBtn).Gap(3.25).AlignItems(ui.Center).Margin(-1.625, -3.25, 0, 0)
	toolbarFade(row, hovered || a.ux21Copied(c, key))
	row.Children(func() {
		ux58Time(c, p, it.Time)
		a.ux58Copy(c, p, key, hdcUserText(it.Text))
		if ps != nil && hdcRewindable(ps.sel) && !strings.HasPrefix(it.ID, "sending:") && !it.Queued {
			btn := ghostIcon{w: iconBtn, radius: radiusXl, icon: 9.8, fg: p.MutedForeground, hoverBg: p.Muted.Alpha(.5)}
			busy := a.hdcSt().draft(ps.key).sending
			rb := btn
			rb.disabled = busy
			if rb.build(c.Key("ux58-retry"), p, hdciRotateCw, i18n.T("common.retry", "Retry")).Clicked() && !busy {
				a.hdcRetry(ps, it)
			}
			if btn.build(c.Key("ux58-edit"), p, msgIcPencil, i18n.T("common.edit", "Edit")).Clicked() {
				a.hdcStartEdit(ps, it)
			}
			if btn.build(c.Key("ux58-rewind"), p, luRotateCcw, i18n.T("herdr.rewind.toHere", "Rewind to here")).Clicked() {
				a.hdcOpenRewind(a.hdcSt(), ps, it.ID)
			}
		}
	})
}
