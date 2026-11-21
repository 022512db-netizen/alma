package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Settings → Scheduled Tasks. A task is made by asking the agent ("every
// morning at 9, summarize my inbox"); until now nothing in the app showed
// them, so one could only be paused, run or removed by asking again. T3Code
// lists its automations with a switch, Run now and Delete each; so does
// this page, over /api/cron/jobs.

func init() { settingsPages["cron"] = (*App).settingsCron }

var snClock = lucideStroke(`<path d="M12 6v6l4 2"></path><circle cx="12" cy="12" r="10"></circle>`, "1.6")

type cronState struct {
	asked, loaded bool
	jobs          []api.CronJob
	err           string
	running       map[string]bool
	open          map[string]bool                // jobs whose recent runs show
	runs          map[string][]api.CronRunRecord // by job, once fetched
	del           g4Dlg
	delID         string
	move          g4Dlg  // the Move-to-conversation picker (after T3Code #31379)
	moveID        string // the job being moved
	moveQ         string // the picker's search
}

func (a *App) cronLoad(st *cronState) {
	client, ctx := a.client, a.ctx
	go func() {
		jobs, err := client.CronJobs(ctx)
		a.update(func() {
			st.loaded = true
			st.err = ""
			if err != nil {
				st.err = err.Error()
				return
			}
			st.jobs = jobs
			for id := range st.open {
				if st.open[id] {
					a.cronLoadRuns(st, id)
				}
			}
		})
	}()
}

func (a *App) cronToggle(st *cronState, i int) {
	j := &st.jobs[i]
	j.Enabled = !j.Enabled // at once; the reload settles it
	id, on := j.ID, j.Enabled
	client, ctx := a.client, a.ctx
	go func() {
		err := client.CronToggle(ctx, id, on)
		a.update(func() {
			if err != nil {
				a.showToast(err.Error())
			}
			a.cronLoad(st)
		})
	}()
}

func (a *App) cronRun(st *cronState, id string) {
	if st.running[id] {
		return
	}
	st.running[id] = true
	client, ctx := a.client, a.ctx
	go func() {
		err := client.CronRun(ctx, id)
		a.update(func() {
			delete(st.running, id)
			if err != nil {
				a.showToast(err.Error())
			} else {
				a.showToast(g4T("settings.cron.started", "Started"))
			}
			a.cronLoad(st)
		})
	}()
}

func (a *App) cronDelete(st *cronState) {
	id := st.delID
	st.del.open = false
	for i := range st.jobs {
		if st.jobs[i].ID == id {
			st.jobs = append(st.jobs[:i:i], st.jobs[i+1:]...)
			break
		}
	}
	client, ctx := a.client, a.ctx
	go func() {
		err := client.CronDelete(ctx, id)
		a.update(func() {
			if err != nil {
				a.showToast(err.Error())
			}
			a.cronLoad(st)
		})
	}()
}

// cronSchedule says when a job runs: "Every 30m", a cron expression, or
// the time a one-shot is due.
func cronSchedule(j api.CronJob) string {
	s := j.ScheduleText()
	switch j.ScheduleType {
	case "every":
		return g4T("settings.cron.every", "Every {{interval}}", "interval", s)
	case "at":
		if t := sbParseTime(s); !t.IsZero() {
			return g4T("settings.cron.at", "Once at {{time}}", "time", t.Local().Format("Jan 2 15:04"))
		}
	}
	return s
}

// cronThread is the conversation a job posts into, or else the one it
// was made in; an isolated job's own runs stay out of the sidebar.
func cronThread(j api.CronJob) string {
	if j.Payload.ThreadID != "" {
		return j.Payload.ThreadID
	}
	return j.Payload.SourceThreadID
}

// cronResult is the first line of the last run's result.
func cronResult(j api.CronJob) string {
	if j.LastRunResult == nil {
		return ""
	}
	r := strings.TrimSpace(*j.LastRunResult)
	if i := strings.IndexByte(r, '\n'); i >= 0 {
		r = r[:i]
	}
	return r
}

func (a *App) settingsCron(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[cronState](s, "cron")
	T := g4T
	if st.running == nil {
		st.running, st.open, st.runs = map[string]bool{}, map[string]bool{}, map[string][]api.CronRunRecord{}
	}
	if !st.asked && a.client != nil {
		st.asked = true
		a.cronLoad(st)
	}
	if !st.loaded {
		ui.Row(c).Justify(ui.Center).AlignItems(ui.Center).Padding(39, 0).Children(func() {
			ic := ui.Icon(c, siLoaderCircle).Size(26, 26).TextColor(p.MutedForeground)
			g4Spin(ic, ic)
		})
		return
	}
	now := time.Now()
	ui.Column(c).Gap(9.75).Children(func() {
		if st.err != "" {
			g4Sm(c, st.err, p.Destructive)
		}
		if len(st.jobs) == 0 && st.err == "" {
			ui.Column(c).AlignItems(ui.Center).Padding(39, 0).Children(func() {
				ui.Icon(c, snClock).Size(40, 40).TextColor(p.MutedForeground).Opacity(0.5).Margin(0, 0, 13, 0)
				g4Text(c, T("settings.cron.empty", "No scheduled tasks"), 13, dnLH(13), 0, p.Foreground).Margin(0, 0, 6.5, 0)
				g4Xs(c, T("settings.cron.emptyHint", "Ask the agent to do something on a schedule, such as \"every morning at 9, summarize my inbox\"."), p.MutedForeground).TextAlign(ui.Center).MaxWidth(340)
			})
			return
		}
		for i := range st.jobs {
			j := st.jobs[i]
			a2Mark(c, p, "settings-cron-"+j.ID, sCard(c.Key("cron-"+j.ID), p, func() {
				ui.Row(c).Gap(13).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3.25).Children(func() {
						fg := p.Foreground
						if !j.Enabled {
							fg = p.MutedForeground
						}
						g4Text(c, j.Name, textSm, 16.25, 500, fg).MaxLines(1).Ellipsis("…")
						meta := cronSchedule(j)
						if j.NextRunAt != nil {
							if t := sbParseTime(*j.NextRunAt); t.After(now) {
								meta += " · " + T("settings.cron.nextRun", "Next run in {{time}}", "time", sbFormatDistance(t, now))
							}
						}
						if j.LastRunAt != nil {
							if t := sbParseTime(*j.LastRunAt); !t.IsZero() {
								meta += " · " + T("settings.cron.lastRun", "Last run {{time}} ago", "time", sbFormatDistance(t, now))
							}
						} else {
							meta += " · " + T("settings.cron.neverRun", "Not run yet")
						}
						g4Xs(c, meta, p.MutedForeground).MaxLines(1).Ellipsis("…")
						if r := cronResult(j); r != "" {
							g4Xs(c, r, p.MutedForeground).MaxLines(1).Ellipsis("…").Opacity(0.8)
						}
					})
					o := g4B{v: g4Outline, sm: true, icon: siChatPlay, label: T("settings.cron.runNow", "Run now"), disabled: st.running[j.ID]}
					if st.running[j.ID] {
						o.icon, o.spin = siLoaderCircle, true
					}
					if g4Btn(c.Key("cron-run-"+j.ID), p, o).Clicked() {
						a.cronRun(st, j.ID)
					}
					hb := g4B{v: g4Outline, sm: true, icon: sbIClock, iconOnly: true, tip: T("settings.cron.history", "Recent runs")}
					if st.open[j.ID] {
						hb.v = g4Secondary
					}
					if j.RunCount > 0 && g4Btn(c.Key("cron-hist-"+j.ID), p, hb).Clicked() {
						st.open[j.ID] = !st.open[j.ID]
						if st.open[j.ID] {
							a.cronLoadRuns(st, j.ID)
						}
					}
					if tid := cronThread(j); tid != "" {
						if g4Btn(c.Key("cron-open-"+j.ID), p, g4B{v: g4Outline, sm: true, icon: siMemMessageSquare, iconOnly: true,
							tip: T("settings.cron.openThread", "Open conversation")}).Clicked() {
							a.d6OpenThread(tid)
						}
					}
					if j.ExecutionMode == "main" && g4Btn(c.Key("cron-move-"+j.ID), p, g4B{v: g4Outline, sm: true, icon: hdtIconArrowLeftRight,
						iconOnly: true, tip: T("settings.cron.move", "Move to another conversation")}).Clicked() {
						st.moveID, st.moveQ = j.ID, ""
						st.move.open = true
					}
					if g4Btn(c.Key("cron-del-"+j.ID), p, g4B{v: g4Outline, sm: true, icon: luTrash2, iconOnly: true,
						tip: T("common.delete", "Delete")}).Clicked() {
						st.delID = j.ID
						st.del.open = true
					}
					if sSwitch(c.Key("cron-on-"+j.ID), p, j.Name, j.Enabled) {
						a.cronToggle(st, i)
					}
				})
				if st.open[j.ID] {
					a.cronRunsView(c, p, st.runs[j.ID], now)
				}
			})) // a Settings search hit names the job (settings_search.go)
		}
	})

	a.cronMoveDialog(c, p, st)
	a.g4Modal(c, p, "cron-delete", &st.del, true, func(panel ui.Element) {
		g4AlertHeader(c, p, T("settings.cron.deleteTitle", "Delete this scheduled task?"), func() {
			g4Sm(c, T("settings.cron.deleteDesc", "It won't run again. Threads it already wrote stay."), p.MutedForeground)
		})
		g4AlertFooter(c, func() {
			if g4Btn(c.Key("cron-del-cancel"), p, g4B{v: g4Outline, px: 13, label: T("common.cancel", "Cancel")}).Clicked() {
				st.del.open = false
			}
			if g4Btn(c.Key("cron-del-ok"), p, g4B{v: g4Danger, px: 13, label: T("common.delete", "Delete")}).Clicked() && st.del.open {
				a.cronDelete(st)
			}
		})
	})
}

// cronRunsLimit is how many runs a card shows.
const cronRunsLimit = 5

func (a *App) cronLoadRuns(st *cronState, id string) {
	client, ctx := a.client, a.ctx
	go func() {
		runs, err := client.CronHistory(ctx, id, cronRunsLimit)
		a.update(func() {
			if err == nil {
				st.runs[id] = runs
			}
		})
	}()
}

// cronRunsView lists a job's recent runs under its card: when, how long,
// and the first line of what it said, red when it failed. A run that names
// its conversation opens it (Discord: a run's conversation could not be
// found — an isolated run writes into a "⏰ Cron" thread the sidebar hides).
func (a *App) cronRunsView(c *ui.Context, p *theme.Palette, runs []api.CronRunRecord, now time.Time) {
	ui.Column(c).Gap(4.875).Margin(9.75, 0, 0, 0).Padding(9.75, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
		if runs == nil {
			ic := ui.Icon(c, siLoaderCircle).Size(13, 13).TextColor(p.MutedForeground)
			g4Spin(ic, ic)
			return
		}
		for _, r := range runs {
			row := ui.Row(c.Key("run-"+r.ID)).Gap(8.125).AlignItems(ui.Center).Padding(3.25, 6.5).Radius(radiusSm)
			if r.ThreadID != "" {
				row.Cursor(ui.CursorPointer).Tooltip(g4T("settings.cron.openThread", "Open conversation"))
				if row.Hovered() {
					row.Background(p.Muted)
				}
				if row.Clicked() {
					a.d6OpenThread(r.ThreadID)
				}
			}
			row.Children(func() {
				dot, text := ui.Hex("#22c55e"), ""
				errText := ""
				if r.Error != nil {
					errText = *r.Error
				}
				switch {
				// The run's delivery outcome is recorded in `error`:
				// "[Delivery Success]" and "[Delivery Skipped] Nothing to
				// report" are not failures (Discord: pseudoyu).
				case strings.HasPrefix(errText, "[Delivery Success]"):
					text = errText
					if r.Result != nil && strings.TrimSpace(*r.Result) != "" {
						text = *r.Result
					}
				case strings.HasPrefix(errText, "[Delivery Skipped]"):
					dot = p.MutedForeground
					text = g4T("settings.cron.nothingToReport", "Nothing to report")
				case errText != "":
					dot, text = p.Destructive, errText
				case r.CompletedAt == nil:
					dot = p.MutedForeground
					text = g4T("settings.cron.running", "Running…")
				case r.Result != nil:
					text = *r.Result
				}
				if i := strings.IndexByte(strings.TrimSpace(text), '\n'); i >= 0 {
					text = strings.TrimSpace(text)[:i]
				}
				ui.Box(c).Size(6.5, 6.5).Radius(3.25).Background(dot).Shrink(0)
				when := ""
				if t := sbParseTime(r.StartedAt); !t.IsZero() {
					when = g4T("settings.cron.ago", "{{time}} ago", "time", sbFormatDistance(t, now))
					if r.CompletedAt != nil {
						if e := sbParseTime(*r.CompletedAt); !e.IsZero() && e.After(t) {
							when += " · " + cronDur(e.Sub(t))
						}
					}
				}
				g4Xs(c, when, p.MutedForeground).Shrink(0).NoWrap()
				fg := p.MutedForeground
				if dot == p.Destructive {
					fg = p.Destructive
				}
				g4Xs(c, strings.TrimSpace(text), fg).Grow(1).Shrink(1).MinWidth(0).MaxLines(1).Ellipsis("…")
			})
		}
	})
}

// cronDur is a run's length: "8s", "2m 5s", "1h 3m".
func cronDur(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm %ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
}

// cronMoveTargets are the conversations a job can move into: the sidebar's
// threads, archived ones and its current one left out, filtered by q.
func (a *App) cronMoveTargets(cur, q string) []*api.Thread {
	q = strings.ToLower(strings.TrimSpace(q))
	var out []*api.Thread
	vis := a.visibleThreads()
	for i := range vis {
		t := &vis[i]
		if t.ID == cur || ux38Archived(t) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(sbTitle(t)), q) {
			continue
		}
		out = append(out, t)
	}
	return out
}

// cronMove points a main-mode job at another conversation: its next runs
// post there (after T3Code #31379).
func (a *App) cronMove(st *cronState, id, tid string) {
	st.move.open = false
	for i := range st.jobs {
		if st.jobs[i].ID == id {
			st.jobs[i].Payload.ThreadID = tid // at once; the reload settles it
		}
	}
	client, ctx := a.client, a.ctx
	go func() {
		err := client.CronUpdate(ctx, id, map[string]any{"payload": map[string]any{"threadId": tid}})
		a.update(func() {
			if err != nil {
				a.showToast(err.Error())
			} else {
				a.showToast(g4T("settings.cron.moved", "Moved"))
			}
			a.cronLoad(st)
		})
	}()
}

func (a *App) cronMoveDialog(c *ui.Context, p *theme.Palette, st *cronState) {
	T := g4T
	st.move.maxH = .7
	var cur string
	for _, j := range st.jobs {
		if j.ID == st.moveID {
			cur = cronThread(j)
		}
	}
	a.g4Modal(c, p, "cron-move", &st.move, true, func(panel ui.Element) {
		open := st.move.open
		g4AlertHeader(c, p, T("settings.cron.move", "Move to another conversation"), nil)
		in := g4Input(c.Key("cron-move-q"), p, &st.moveQ, T("settings.cron.moveSearch", "Search conversations"))
		if open && st.move.pres.entering {
			in.Focus()
		}
		targets := a.cronMoveTargets(cur, st.moveQ)
		if open && in.Submitted() && len(targets) > 0 { // Return takes the first match
			a.cronMove(st, st.moveID, targets[0].ID)
		}
		if len(targets) == 0 {
			g4Sm(c, T("settings.cron.moveEmpty", "No conversations"), p.MutedForeground).Padding(6.5, 0)
			return
		}
		ui.Scroll(c.Key("cron-move-list")).MaxHeight(300).Shrink(1).Children(func() {
			ui.Column(c).Gap(1.625).Children(func() {
				for _, t := range targets {
					title := sbTitle(t)
					it := ui.ButtonBase(c.Key("cron-mvt-"+t.ID)).Padding(6.5, 8.125).Radius(radiusMd).AlignItems(ui.Center).Label(title)
					if it.Hovered() {
						it.Background(p.Muted)
					}
					it.Transition(colorFade(hoverDuration))
					it.Children(func() {
						ui.Text(c, title).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).Grow(1).Shrink(1).MinWidth(0).
							TextAlign(ui.Start).MaxLines(1).Ellipsis("…")
					})
					if it.Clicked() && open {
						a.cronMove(st, st.moveID, t.ID)
					}
				}
			})
		})
	})
}
