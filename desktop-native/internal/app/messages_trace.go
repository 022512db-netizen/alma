package app

// The message menu's View Trace (the turn's Execution Snapshot) and
// Rollback Files (a user message's snapshot) dialogs, from
// ChatMessageCard.

import (
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

type msgTraceUI struct {
	open    bool
	pres    presence
	id      string
	loading bool
	data    *api.MsgTrace
	err     string
}

type msgRollbackUI struct {
	open            bool
	pres            presence
	threadID, id    string
	mode            string // files-only, files-and-messages
	busy            bool
	doneID          string // the message whose rollback just succeeded
	doneUntil       time.Time
	closeAfterUntil time.Time
}

// msgMenuTraceRollback is the menu's Rollback Files (a user message with
// a snapshot) and View Trace (an assistant message) items.
func (a *App) msgMenuTraceRollback(c *ui.Context, p *theme.Palette, ts *threadState, m *api.Message, fg, hover ui.Color, close func()) {
	user := m.Message.Role == "user"
	if user && metaString(m, "snapshotId") != "" {
		rb := &a.msgState().rollback
		col, icon := fg, luUndo2
		if rb.doneID == m.ID && c.Now().Before(rb.doneUntil) {
			col, icon = ui.Hex("#16a34a"), luCheck
			if p.Dark {
				col = ui.Hex("#4ade80")
			}
		}
		if a.msgMenuItem(c, p, "rollback", icon, i18n.T("chat.messageMenu.rollback", "Rollback Files"), col, hover, true, nil).Clicked() {
			close()
			*rb = msgRollbackUI{open: true, pres: rb.pres, threadID: ts.id, id: m.ID, mode: "files-only"}
		}
	}
	if !user {
		if a.msgMenuItem(c, p, "trace", luActivity, i18n.T("chat.messageMenu.viewTrace", "View Trace"), fg, hover, true, nil).Clicked() {
			close()
			a.msgLoadTrace(m.ID)
		}
	}
}

func (a *App) msgLoadTrace(id string) {
	tr := &a.msgState().trace
	*tr = msgTraceUI{open: true, pres: tr.pres, id: id, loading: true}
	client, ctx := a.client, a.ctx
	if client == nil {
		tr.loading, tr.err = false, i18n.T("chat.trace.none", "No trace recorded for this message.")
		return
	}
	go func() {
		d, err := client.MsgGetTrace(ctx, id)
		a.update(func() {
			if tr.id != id {
				return
			}
			tr.loading = false
			switch {
			case err != nil:
				tr.err = err.Error()
			case d == nil:
				tr.err = i18n.T("chat.trace.none", "No trace recorded for this message.")
			default:
				tr.data = d
			}
		})
	}()
}

var (
	msgReasonStop   = regexp.MustCompile(`^(stop|end_turn|STOP|stop_sequence)$`)
	msgReasonLength = regexp.MustCompile(`^(length|max_tokens|MAX_TOKENS)$`)
	msgReasonTool   = regexp.MustCompile(`^(tool_calls|tool_use|function_call)$`)
	msgReasonFilter = regexp.MustCompile(`^(content_filter|SAFETY|RECITATION)$`)
)

// msgTraceDot is traceReasonDotClass.
func msgTraceDot(p *theme.Palette, reason string) ui.Color {
	switch {
	case msgReasonStop.MatchString(reason):
		return ui.Hex("#10b981")
	case msgReasonLength.MatchString(reason):
		return ui.Hex("#f59e0b")
	case msgReasonTool.MatchString(reason):
		return ui.Hex("#0ea5e9")
	case msgReasonFilter.MatchString(reason):
		return ui.Hex("#f97316")
	case reason == "error":
		return p.Destructive
	}
	return p.MutedForeground.Alpha(.5)
}

// msgFmtTok is fmtTok: 1480 → "1.5k".
func msgFmtTok(n int) string {
	if n >= 1000 {
		return strconv.FormatFloat(float64(n)/1000, 'f', 1, 64) + "k"
	}
	return strconv.Itoa(n)
}

func msgSecs(ms float64) string { return strconv.FormatFloat(ms/1000, 'f', 1, 64) + "s" }

// msgPick is a light/dark pair.
func msgPick(p *theme.Palette, light, dark string) ui.Color {
	if p.Dark {
		return ui.Hex(dark)
	}
	return ui.Hex(light)
}

// msgDialogs draws the trace and rollback dialogs: once a frame.
func (a *App) msgDialogs(c *ui.Context, p *theme.Palette) {
	a.msgTraceDialog(c, p)
	a.msgRollbackDialog(c, p)
	a.ux35Dialog(c, p) // ux35_actions.go
}

func (a *App) msgTraceDialog(c *ui.Context, p *theme.Palette) {
	tr := &a.msgState().trace
	T := i18n.T
	muted := p.MutedForeground
	_, wh := c.Size()
	msgDialog(c, p, "msg-trace-dlg", &tr.pres, tr.open, func() { tr.open = false }, msgTraceDlgW, func() {
		ui.Row(c).Padding(16.25, 16.25, 9.75, 16.25).Gap(6.5).AlignItems(ui.Center).Children(func() {
			tc := msgPick(p, "#364153", "#e5e7eb")
			ui.Icon(c, luActivity).Size(13, 13).TextColor(tc)
			ui.Text(c, T("chat.trace.title", "Execution Trace")).FontSize(13).FontWeight(500).LineHeight(1).LetterSpacing(-0.325).TextColor(tc)
		})
		ui.Scroll(c.Key("trace-body")).MaxHeight(wh*.7).Padding(0, 19.5, 6.5, 19.5).Children(func() {
			if tr.loading || tr.data == nil {
				msg := T("chat.trace.loading", "Loading trace…")
				if !tr.loading {
					msg = tr.err
				}
				ui.Text(c, msg).FontSize(textSm).LineHeight(lhSm).TextColor(muted).Padding(32.5, 0).TextAlign(ui.Center).AlignSelf(ui.Stretch)
				return
			}
			d := tr.data
			ui.Column(c).Gap(9.75).Children(func() {
				// Summary header.
				ui.Column(c).Padding(9.75).Gap(6.5).Radius(radiusXl).Border(1, p.Border).Background(p.Muted.Alpha(.3)).Children(func() {
					ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
						model := d.Op.Model
						if model == "" {
							model = "—"
						}
						ui.Text(c, model).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).Grow(1).TextAlign(ui.Start)
						bg, fg := p.Muted, muted
						switch d.Op.Status {
						case "completed":
							bg, fg = ui.Hex("#10b981").Alpha(.15), msgPick(p, "#059669", "#34d399")
						case "error":
							bg, fg = p.Destructive.Alpha(.15), p.Destructive
						case "aborted":
							bg, fg = ui.Hex("#f59e0b").Alpha(.15), msgPick(p, "#d97706", "#fbbf24")
						}
						ui.Text(c, d.Op.Status).FontSize(textXs).LineHeight(lhXs).TextColor(fg).Padding(1.625, 6.5).Radius(999).Background(bg)
					})
					ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(6.5, 6.5).Radius(3.25).Background(msgTraceDot(p, d.Op.TurnEndReason)).Shrink(0)
						ui.Text(c, d.Op.TurnEndReason).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground)
						ui.Text(c, "("+d.Op.TurnEndReasonSource+")").FontSize(textXs).LineHeight(lhXs).TextColor(muted.Alpha(.6))
						ui.Text(c, fmt.Sprintf("%d %s · %s · %s tok · ctx %s", d.Op.StepCount, T("chat.trace.steps", "steps"),
							msgSecs(d.Op.DurationMs), msgFmtTok(d.Op.TotalTokens), msgFmtTok(d.Op.ContextTokens))).
							FontSize(textXs).LineHeight(lhXs).TextColor(muted).Grow(1).TextAlign(ui.End).MaxLines(1)
					})
					if d.Op.ErrorMessage != "" {
						ui.Text(c, d.Op.ErrorMessage).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive).Selectable()
					}
				})
				// Per-step list.
				ui.Column(c).Gap(6.5).Children(func() {
					for i := range d.Steps {
						s := &d.Steps[i]
						ui.Column(c.Key(s.ID+":"+strconv.Itoa(i))).Padding(8.125).Radius(radiusXl).Border(1, p.Border).Children(func() {
							ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
								ui.Text(c, "#"+strconv.Itoa(s.Seq)).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(muted)
								bg, fg, ic := p.Muted, muted, msgIcBrain
								if s.StepType == "call_tool" {
									bg, fg, ic = ui.Hex("#0ea5e9").Alpha(.15), msgPick(p, "#0284c7", "#38bdf8"), luWrench
								}
								ui.Row(c).Gap(3.25).AlignItems(ui.Center).Padding(1.625, 4.875).Radius(radiusSm).Background(bg).Children(func() {
									ui.Icon(c, ic).Size(9.75, 9.75).TextColor(fg)
									ui.Text(c, s.StepType).FontSize(textXs).LineHeight(lhXs).TextColor(fg)
								})
								if s.RawFinishReason != "" {
									ui.Row(c).Gap(3.25).AlignItems(ui.Center).Children(func() {
										ui.Box(c).Size(4.875, 4.875).Radius(2.4375).Background(msgTraceDot(p, s.RawFinishReason))
										ui.Text(c, s.RawFinishReason).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(muted)
									})
								}
								ui.Text(c, fmt.Sprintf("in %s · out %s · %s", msgFmtTok(s.InputTokens), msgFmtTok(s.OutputTokens), msgSecs(s.DurationMs))).
									FontSize(textXs).LineHeight(lhXs).TextColor(muted.Alpha(.7)).Grow(1).TextAlign(ui.End).MaxLines(1)
							})
							if len(s.ToolNames) > 0 {
								ui.Row(c).Wrap().Gap(3.25).Margin(4.875, 0, 0, 0).Children(func() {
									for _, n := range s.ToolNames {
										ui.Text(c, n).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(msgPick(p, "#0284c7", "#38bdf8")).
											Padding(1.625, 4.875).Radius(radiusSm).Background(ui.Hex("#0ea5e9").Alpha(.1))
									}
								})
							}
							if s.TextPreview != "" {
								ui.Text(c, s.TextPreview).FontSize(textXs).LineHeight(lhXs).TextColor(muted).MaxLines(2).Margin(4.875, 0, 0, 0).TextAlign(ui.Start)
							}
						})
					}
				})
			})
		})
	})
}

// msgRollbackDialog is the AlertDialog: two radio choices, Cancel and
// Rollback; a success closes it after 800ms.
func (a *App) msgRollbackDialog(c *ui.Context, p *theme.Palette) {
	rb := &a.msgState().rollback
	T := i18n.T
	if rb.open && !rb.closeAfterUntil.IsZero() {
		if left := rb.closeAfterUntil.Sub(c.Now()); left > 0 {
			c.After(left)
		} else {
			rb.open, rb.closeAfterUntil = false, time.Time{}
		}
	}
	cancel := func() {
		if !rb.busy {
			rb.open = false
		}
	}
	msgAlertDialog(c, p, "msg-rollback-dlg", &rb.pres, rb.open, cancel,
		T("chat.rollback.title", "Rollback to this message"), T("chat.rollback.description", ""), func() {
			ui.Column(c).Padding(13, 0).Gap(9.75).Children(func() {
				opt := func(mode, title, desc string) {
					row := ui.ButtonBase(c.Key("rb-" + mode)).Gap(6.5).AlignItems(ui.Center).Label(title).Cursor(ui.CursorPointer)
					if row.Clicked() && !rb.busy {
						rb.mode = mode
					}
					row.Children(func() {
						teamRadio(c, p, rb.mode == mode)
						ui.Column(c).Children(func() {
							ui.Text(c, title).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
							ui.Text(c, desc).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
						})
					})
				}
				opt("files-only", T("chat.rollback.filesOnly", "Rollback files only"), T("chat.rollback.filesOnlyDescription", ""))
				opt("files-and-messages", T("chat.rollback.filesAndMessages", "Rollback files and messages"), T("chat.rollback.filesAndMessagesDescription", ""))
			})
		}, func() {
			cb := g5DialogButton(c, p, false, T("common.cancel", "Cancel"))
			if rb.busy {
				cb.Opacity(.5)
			}
			if cb.Clicked() {
				cancel()
			}
			label := T("chat.rollback.confirm", "Rollback")
			if rb.busy {
				label = T("chat.rollback.rollingBack", "Rolling back…")
			}
			ok := g5DialogButton(c, p, true, label)
			if rb.busy {
				ok.Opacity(.5)
			}
			if ok.Clicked() && !rb.busy && a.client != nil {
				rb.busy = true
				id, mode := rb.id, rb.mode
				client, ctx := a.client, a.ctx
				go func() {
					// files-and-messages: the later messages leave through
					// the socket's broadcast, as in Chat.tsx.
					err := client.MsgRollback(ctx, id, mode)
					a.update(func() {
						rb.busy = false
						if err != nil {
							a.showError(err.Error())
							return
						}
						now := time.Now()
						rb.doneID, rb.doneUntil = id, now.Add(800*time.Millisecond)
						rb.closeAfterUntil = now.Add(800 * time.Millisecond)
					})
				}()
			}
		})
}

// msgAlertDialog is g3AlertDialog with a body between the header and the
// footer.
func msgAlertDialog(c *ui.Context, p *theme.Palette, key string, pres *presence, open bool, onCancel func(), title, desc string, body, footer func()) {
	if !pres.shown(open) {
		return
	}
	ww, wh := c.Size()
	ui.Overlay(c, func() {
		root := ui.Box(c.Key(key)).Absolute().Left(0).Top(0).Right(0).Bottom(0)
		if open {
			root.Modal()
		} else {
			root.PassThrough()
		}
		v := pres.progress(root, open, dialogDuration, cssEase)
		target := float32(0)
		if open {
			target = 1
		}
		if pres.entering {
			root.Jump(g3OverlayKey{}, 0)
		}
		ov := root.AnimateWith(g3OverlayKey{}, target, radixDuration, cssEase)
		if open && root.OverlayShortcut(0, ui.KeyEscape) {
			onCancel()
		}
		root.Children(func() {
			ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Background(ui.RGBA(0, 0, 0, 0.5*ov))
			w := min(float32(g3AlertW), ww)
			panel := ui.Column(c.Key("panel"))
			h := panel.LayoutBounds().H
			panel.Absolute().Left((ww-w)/2).Top((wh-h)/2).SnapLifted(h/2).Width(w).Padding(19.5).Gap(13).Radius(8.125).
				Border(1, p.Border).Background(p.Background).
				Shadow(n1DlgShadow(p.Dark)).
				TransformOrigin(0.5, 0.5)
			if v < 1 {
				sc := .95 + .05*v
				panel.Opacity(v).Scale(sc, sc)
			}
			panel.Children(func() {
				ui.Column(c).Gap(6.5).Children(func() {
					ui.Text(c, title).FontSize(swTitleSize).FontWeight(600).LineHeight(swTitleLH / swTitleSize).TextColor(p.Foreground)
					ui.Text(c, desc).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
				})
				body()
				ui.Row(c).Justify(ui.End).Gap(6.5).Children(footer)
			})
		})
	})
}

// msgTraceDlgW is DialogContent's max-w-2xl: 42rem at the 13px root.
const msgTraceDlgW = 546

// msgDialog is ui/dialog.tsx's DialogContent at width w: cvDialog's
// frosted backdrop and 200ms opacity + scale(.95) entrance, max-h-[90vh].
// That Dialog has no close button; Escape and the backdrop close it.
func msgDialog(c *ui.Context, p *theme.Palette, key string, pres *presence, open bool, onClose func(), w float32, fn func()) {
	if !pres.shown(open) {
		return
	}
	ww, wh := c.Size()
	ui.Overlay(c, func() {
		root := ui.Box(c.Key(key)).Absolute().Left(0).Top(0).Right(0).Bottom(0)
		if open {
			root.Modal()
		} else {
			root.PassThrough()
		}
		v := pres.progress(root, open, dialogDuration, twDefault)
		if open && root.OverlayShortcut(0, ui.KeyEscape) {
			onClose()
		}
		root.Children(func() {
			back := ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0)
			dnFrostFade(back, v, 3, ui.RGBA(0, 0, 0, 0.3)) // dn_modal.go: the panel fades, not the root
			if open && back.Clicked() {
				onClose()
			}
			w := min(w, ww-26) // mx-4
			bg, fg, edge := ui.Hex("#ffffff"), ui.Hex("#1e2939"), ui.Hex("#e5e7eb").Alpha(0.6)
			shadow := ui.RGBA(0, 0, 0, 0.25)
			if p.Dark {
				bg, fg, edge = ui.Hex("#262626"), ui.Hex("#f3f4f6"), ui.Hex("#404040").Alpha(0.5)
				shadow = ui.RGBA(0, 0, 0, 0.3)
			}
			panel := ui.Column(c.Key("panel"))
			h := panel.LayoutBounds().H
			panel.Absolute().Left((ww-w)/2).Top((wh-h)/2).Width(w).MaxHeight(wh*0.9).Radius(radiusXl).Border(1, edge).Background(bg).
				TextColor(fg).Shadow(n1DlgShadow(p.Dark, shadow)).TransformOrigin(0.5, 0.5).Clip()
			if h == 0 {
				c.After(time.Millisecond) // centred from the next frame's layout
			}
			if v < 1 {
				sc := .95 + .05*v
				panel.Opacity(v).Scale(sc, sc)
			}
			panel.Children(func() {
				ui.Scroll(c.Key("scroll")).Shrink(1).MinHeight(0).Children(fn)
			})
		})
	})
}
