package app

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// UsageSettings.tsx: the period Select over the summary cards, the
// activity heatmap, the cost-over-time chart, the provider and model
// breakdowns and the detailed table, space-y-6 apart, with the migration
// banners and the empty state. The charts are in settings_usage_charts.go.

func init() { settingsPages["usage"] = (*App).settingsUsage }

// usSState is the Usage section's state: SWR's cache of the stats by
// period and the migration status it polls.
type usSState struct {
	started bool
	period  string
	filter  string             // ux25_usagefilter.go: "", "p:<provider>" or "m:<provider>\x00<model>"
	known   []api.UsageByModel // every model seen unfiltered, for the filter's menu
	last    string             // the key of the stats last shown

	stats   map[string]*api.UsageStats
	errs    map[string]error
	loading map[string]bool
	fetched map[string]time.Time

	mig       *api.UsageMigrationStatus
	migStatus string // the last status seen, for the completed refresh

	heat     ui.ScrollState
	heatPin  bool // scroll the heatmap to its end once laid out
	heatTip  usSTip
	chartTip usSTip
	costTips map[string]*usSCostTip
	tableW   float32 // the table's width as last laid out
}

// The Electron build's colors, as Tailwind v4 resolves them in sRGB.
var (
	usSBlue500    = ui.Hex("#2b7fff")
	usSCyan500    = ui.Hex("#00b8db")
	usSIndigo500  = ui.Hex("#615fff")
	usSViolet500  = ui.Hex("#8e51ff")
	usSFuchsia500 = ui.Hex("#e12afb")
)

// Geometry of the shadcn Card the section is built from at the density.
const (
	usSCardPadY   = 16.25 // py-6
	usSCardPadX   = 29.25 // CardHeader / CardContent px-6
	usSCardGap    = 19.5  // gap-6
	usSSectionGap = 19.5  // space-y-6
	usSGridGap    = 13    // gap-4
)

// usSPeriods are the period menu's values, in its order.
var usSPeriods = []string{"day", "week", "month", "year", "all"}

func (a *App) settingsUsage(c *ui.Context, p *theme.Palette) {
	st := pageState[usSState](&a.sw, "usage")
	if !st.started {
		st.started = true
		st.period = "month"
		a.usSFetchMigration(st)
		a.usSFetchStats(st, st.period, false)
	}
	// ⌘⇧1–5 pick the period, in the menu's order (T3Code's
	// usage.period.day … quarter).
	for i, v := range usSPeriods {
		if c.Shortcut(ui.Cmd|ui.Shift, ui.Key1+ui.Key(i)) && v != st.period {
			st.period = v
			a.usSFetchStats(st, v, false)
		}
	}
	T := i18n.T
	key := usSKey(st.period, st.filter)
	data, err := st.stats[key], st.errs[key]
	if data == nil && err == nil && st.stats[st.last] != nil {
		data = st.stats[st.last] // the last answer stays up while the next one loads
	} else if data != nil {
		st.last = key
	}
	switch {
	case data == nil && err == nil:
		// isLoading: the Loader2 spinner, centered in h-64.
		ui.Row(c).Height(208).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			ic := ui.Icon(c, siUsLoaderCircle).Size(26, 26).TextColor(p.MutedForeground)
			ic.Rotate(ic.Loop("spin", time.Second, ui.Linear) * 360)
		})
		return
	case err != nil: // a2: `if (error)` comes before the data, as UsageSettings.tsx:259
		ui.Row(c).Height(208).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			ui.Text(c, T("common.error", "Error")+": "+err.Error()).FontSize(13).LineHeight(czDenLH()).TextColor(p.Destructive)
		})
		return
	}
	ui.Column(c).Gap(usSSectionGap).Children(func() {
		// Period Selector
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			sH3(c, p, T("settings.usage.title", "Usage"), 0).Grow(1)
			a.ux25UsageFilter(c, p, st) // ux25_usagefilter.go
			ui.Box(c).Width(180).Margin(0, 0, 0, 9.75).Children(func() {
				opts := []selOpt{
					{"day", T("settings.usage.today", "Today")},
					{"week", T("settings.usage.thisWeek", "This Week")},
					{"month", T("settings.usage.thisMonth", "This Month")},
					{"year", T("settings.usage.thisYear", "This Year")},
					{"all", T("settings.usage.allTime", "All Time")},
				}
				if v, ok := a.sw.sSelect(c, p, "usage-period", st.period, opts); ok && v != st.period {
					st.period = v
					a.usSFetchStats(st, v, false)
				}
			})
		})
		a.usSMigrationBanner(c, p, st)
		a.usSSummary(c, p, st, data)
		if len(data.ActivityData) > 0 {
			usSCard(c.Key("heatmap"), p, T("settings.usage.activityHeatmap", "Activity Heatmap"), T("settings.usage.activityHeatmapDesc", ""), func() {
				a.usSHeatmap(c, p, st, data.ActivityData)
			})
		}
		if len(data.ByDate) > 0 {
			usSCard(c.Key("cost-time"), p, T("settings.usage.costOverTime", "Cost Over Time"), T("settings.usage.costOverTimeDesc", ""), func() {
				a.usSAreaChart(c, p, st, data.ByDate)
			})
		}
		a.usSBreakdown(c, p, st, data)
		if len(data.ByModel) > 0 {
			usSCard(c.Key("detail"), p, T("settings.usage.detailedStats", "Detailed Statistics"), T("settings.usage.detailedStatsDesc", ""), func() {
				a.usSTable(c, p, st, data.ByModel)
			})
		}
		if data.Summary.MessageCount == 0 {
			usSCardBox(c.Key("empty"), p, usSCardGap).Children(func() {
				ui.Column(c).Padding(39, usSCardPadX).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Icon(c, siUsMessageSquare).Size(39, 39).TextColor(p.MutedForeground).Margin(0, 0, 13, 0)
					ui.Text(c, T("settings.usage.noData", "No usage data")).FontSize(swTitleSize).FontWeight(500).LineHeight(swTitleLH / swTitleSize).TextColor(p.Foreground)
					ui.Text(c, T("settings.usage.noDataDesc", "")).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
				})
			})
		}
	})
}

// ---- data ----

// usSLive reports whether st is still the open Settings window's Usage
// state, for answers and timers that come after it closed.
func (a *App) usSLive(st *usSState) bool {
	v, ok := a.sw.pages["usage"].(*usSState)
	return ok && v == st
}

// usSFetchStats is SWR's fetch of ['usage-stats', period]: deduped for 30
// seconds unless force, and asked again every 1.5s while the server says
// the price list is not ready.
func (a *App) usSFetchStats(st *usSState, period string, force bool) {
	filter := st.filter
	key := usSKey(period, filter)
	if a.client == nil || st.loading[key] {
		return
	}
	if !force && st.stats[key] != nil && time.Since(st.fetched[key]) < 30*time.Second {
		return
	}
	if st.loading == nil {
		st.loading = map[string]bool{}
		st.stats = map[string]*api.UsageStats{}
		st.errs = map[string]error{}
		st.fetched = map[string]time.Time{}
	}
	st.loading[key] = true
	client := a.client
	pid, mid := usSParseFilter(filter)
	go func() {
		r, err := client.UsageStatsFor(a.ctx, period, pid, mid)
		a.update(func() {
			st.loading[key] = false
			st.fetched[key] = time.Now()
			if err != nil {
				// SWR keeps the last data beside the error; the page shows
				// the error only when there is none.
				st.errs[key] = err
				return
			}
			st.errs[key] = nil
			st.stats[key] = r
			if filter == "" {
				usSRemember(st, r.ByModel)
			}
			// ActivityHeatmapContainer scrolls to its end as each render
			// hands it a new calendarData.
			if period == st.period && filter == st.filter {
				st.heatPin = true
			}
			if r.PricingReady != nil && !*r.PricingReady {
				time.AfterFunc(1500*time.Millisecond, func() {
					a.update(func() {
						if a.usSLive(st) && st.period == period && st.filter == filter {
							a.usSFetchStats(st, period, true)
						}
					})
				})
			}
		})
	}()
}

// usSFetchMigration is the 'usage-migration-status' SWR: polled every
// second while the migration runs; as it reports completed the stats are
// fetched again.
func (a *App) usSFetchMigration(st *usSState) {
	if a.client == nil {
		return
	}
	client := a.client
	go func() {
		m, err := client.UsageMigrationStatus(a.ctx)
		a.update(func() {
			if !a.usSLive(st) {
				return
			}
			if err == nil {
				st.mig = m
				if m.Status != st.migStatus {
					st.migStatus = m.Status
					if m.Status == "completed" {
						a.usSFetchStats(st, st.period, true)
					}
				}
			}
			if st.mig != nil && st.mig.Status == "running" {
				time.AfterFunc(time.Second, func() {
					a.update(func() {
						if a.usSLive(st) {
							a.usSFetchMigration(st)
						}
					})
				})
			}
		})
	}()
}

// ---- formatting ----

// usSFormatNumber is formatNumber: 1.2M, 3.4K, else toLocaleString.
func usSFormatNumber(n float64) string {
	switch {
	case n >= 1_000_000:
		return strconv.FormatFloat(n/1_000_000, 'f', 1, 64) + "M"
	case n >= 1_000:
		return strconv.FormatFloat(n/1_000, 'f', 1, 64) + "K"
	}
	return usSLocale(n)
}

// usSFormatCost is formatCost: four decimals under a cent, three under a
// dollar, else two.
func usSFormatCost(c float64) string {
	switch {
	case c < 0.01:
		return fmt.Sprintf("$%.4f", c)
	case c < 1:
		return fmt.Sprintf("$%.3f", c)
	}
	return fmt.Sprintf("$%.2f", c)
}

// usSLocale is Number.prototype.toLocaleString in en-US: grouped
// thousands and at most three decimals.
func usSLocale(n float64) string {
	neg := n < 0
	n = math.Abs(n)
	s := strconv.FormatFloat(math.Round(n*1000)/1000, 'f', -1, 64)
	whole, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	out := b.String()
	if frac != "" {
		out += "." + frac
	}
	if neg {
		out = "-" + out
	}
	return out
}

// ---- cards ----

// usSCardBox is the shadcn Card at the density: bg-card (the settings
// shell's #f8fafc in light), a 1px border, 12px corners, shadow-sm and
// py-6, its children gap apart. Its header and content add px-6.
func usSCardBox(c *ui.Context, p *theme.Palette, gap float32) ui.Element {
	bg := p.Card
	if !p.Dark {
		bg = ui.Hex("#f8fafc")
	}
	return ui.Column(c).Padding(usSCardPadY, 0).Gap(gap).Radius(swCardRadius).Border(1, p.Border).Background(bg).
		Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 1, 2, -1, ui.RGBA(0, 0, 0, 0.1))
}

// usSCard is a Card with a CardHeader (CardTitle over CardDescription)
// and a CardContent built by fn.
func usSCard(c *ui.Context, p *theme.Palette, title, desc string, fn func()) ui.Element {
	return usSCardBox(c, p, usSCardGap).Children(func() {
		ui.Column(c).Padding(0, usSCardPadX).Gap(4.875).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(600).LineHeight(1).TextColor(p.Foreground)
			ui.Text(c, desc).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
		})
		ui.Column(c).Padding(0, usSCardPadX).Children(fn)
	})
}

// usSMigrationBanner is the running / failed migration Card.
func (a *App) usSMigrationBanner(c *ui.Context, p *theme.Palette, st *usSState) {
	m := st.mig
	if m == nil || (m.Status != "running" && m.Status != "failed") {
		return
	}
	T := i18n.T
	running := m.Status == "running"
	edge, tint := usSBlue500, usSBlue500
	if !running {
		edge, tint = p.Destructive, p.Destructive
	}
	usSCardBox(c.Key("migration"), p, usSCardGap).Border(1, edge.Alpha(0.2)).Background(tint.Alpha(0.05)).Children(func() {
		ui.Row(c).Padding(13, usSCardPadX).Gap(9.75).AlignItems(ui.Center).Children(func() {
			if running {
				ic := ui.Icon(c, siUsRefreshCw).Size(16.25, 16.25).TextColor(usSBlue500)
				ic.Rotate(ic.Loop("spin", time.Second, ui.Linear) * 360)
			}
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				if running {
					ui.Text(c, T("settings.usage.migratingData", "")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
					// Progress h-2 mt-2: bg-secondary, a bg-primary indicator.
					pct := float32(min(max(m.Percentage, 0), 100)) / 100
					ui.Box(c).Height(6.5).Margin(6.5, 0, 0, 0).Radius(3.25).Clip().Background(p.Secondary).Children(func() {
						ui.Box(c).Height(6.5).WidthPercent(pct * 100).Background(p.Primary)
					})
					ui.Text(c, fmt.Sprintf("%s / %s (%s%%)", usSLocale(m.Progress), usSLocale(m.Total), strconv.FormatFloat(m.Percentage, 'f', -1, 64))).
						FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Margin(3.25, 0, 0, 0)
					return
				}
				ui.Text(c, T("settings.usage.migrationFailed", "")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Destructive)
				if m.Error != "" {
					ui.Text(c, m.Error).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Margin(3.25, 0, 0, 0)
				}
			})
		})
	})
}

// usSSummary is the summary grid: grid-cols-3 at the Settings window's
// width (md), gap-4, each Card gap-1 with its CardDescription header
// (icon and label) over the text-2xl figure.
func (a *App) usSSummary(c *ui.Context, p *theme.Palette, st *usSState, d *api.UsageStats) {
	T := i18n.T
	s := d.Summary
	var notes []string
	if s.IncludedModelCount > 0 {
		notes = append(notes, T("settings.usage.includedModelsNote", "{{count}} in plan", "count", usSLocale(s.IncludedModelCount)))
	}
	if s.UnknownPricingModelCount > 0 {
		notes = append(notes, T("settings.usage.unpricedModelsNote", "{{count}} unpriced", "count", usSLocale(s.UnknownPricingModelCount)))
	}
	type cell struct {
		icon  *ui.SVG
		label string
		value string
		notes []string
	}
	cells := []cell{
		{siUsCoins, T("settings.usage.totalCost", "Total Cost"), usSFormatCost(s.TotalCost), notes},
		{siUsMessageSquare, T("settings.usage.messages", "Messages"), usSFormatNumber(s.MessageCount), nil},
		{siUsArrowDownToLine, T("settings.usage.inputTokens", "Input Tokens"), usSFormatNumber(s.TotalInputTokens), nil},
		{siUsArrowUpFromLine, T("settings.usage.outputTokens", "Output Tokens"), usSFormatNumber(s.TotalOutputTokens), nil},
		{siUsDatabase, T("settings.usage.cacheRead", "Cache Read"), usSFormatNumber(s.TotalCachedTokens), nil},
		{siUsDatabase, T("settings.usage.cacheWrite", "Cache Write"), usSFormatNumber(s.TotalCacheWriteTokens), nil},
	}
	ui.Column(c).Gap(usSGridGap).Children(func() {
		for r := 0; r < len(cells); r += 3 {
			ui.Row(c.Key(r)).Gap(usSGridGap).AlignItems(ui.Stretch).Children(func() {
				for _, it := range cells[r : r+3] {
					usSCardBox(c.Key(it.label), p, 3.25).Grow(1).Basis(0).MinWidth(0).Children(func() {
						// CardHeader: a grid with an empty second row, gap-1.5.
						ui.Row(c).Padding(0, usSCardPadX).Height(16.25 + 4.875).AlignItems(ui.Start).Children(func() {
							ui.Row(c).Gap(6.5).AlignItems(ui.Center).Height(16.25).Children(func() {
								ui.Icon(c, it.icon).Size(13, 13).TextColor(p.MutedForeground)
								ui.Text(c, it.label).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
							})
						})
						ui.Column(c).Padding(0, usSCardPadX).Children(func() {
							ui.Text(c, it.value).FontSize(19.5).FontWeight(700).LineHeight(26.0 / 19.5).TextColor(p.Foreground)
							if len(it.notes) > 0 {
								ui.Column(c).Margin(3.25, 0, 0, 0).Gap(1.625).Children(func() {
									for _, n := range it.notes {
										ui.Text(c, n).FontSize(11).LineHeight(1.375).TextColor(p.MutedForeground)
									}
								})
							}
						})
					})
				}
			})
		}
	})
}

// usSBreakdown is the provider and model Cards, stacked (grid-cols-1
// below lg) gap-6 apart.
func (a *App) usSBreakdown(c *ui.Context, p *theme.Palette, st *usSState, d *api.UsageStats) {
	T := i18n.T
	var prov, model []usSBar
	for _, b := range d.ByProvider {
		prov = append(prov, usSBar{b.ProviderName, b.Cost, b.PricingStatus})
	}
	for i, m := range d.ByModel {
		if i == 10 {
			break
		}
		model = append(model, usSBar{m.ModelID, m.Cost, m.PricingStatus})
	}
	if len(prov) == 0 && len(model) == 0 {
		return
	}
	ui.Column(c).Gap(usSSectionGap).Children(func() {
		if len(prov) > 0 {
			usSCard(c.Key("by-provider"), p, T("settings.usage.byProvider", "Usage by Provider"), T("settings.usage.byProviderDesc", ""), func() {
				ui.Column(c).Gap(19.5).Children(func() {
					usSDonut(c, p, prov)
					a.usSBars(c, p, st, "prov", prov[:min(len(prov), 5)], usSMaxCost(prov))
				})
			})
		}
		if len(model) > 0 {
			usSCard(c.Key("by-model"), p, T("settings.usage.byModel", "Usage by Model"), T("settings.usage.byModelDesc", ""), func() {
				a.usSBars(c, p, st, "model", model, usSMaxCost(model))
			})
		}
	})
}

// ---- table ----

// usSTable is the Detailed Statistics table: w-full text-sm with the auto
// table layout, its spare width shared by the columns in proportion to
// their widest cells.
func (a *App) usSTable(c *ui.Context, p *theme.Palette, st *usSState, rows []api.UsageByModel) {
	T := i18n.T
	heads := []string{
		T("settings.usage.model", "Model"), T("settings.usage.provider", "Provider"),
		T("settings.usage.messages", "Messages"), T("settings.usage.inputTokens", "Input Tokens"),
		T("settings.usage.outputTokens", "Output Tokens"), T("settings.usage.cacheRead", "Cache Read"),
		T("settings.usage.cacheWrite", "Cache Write"), T("settings.usage.cost", "Cost"),
	}
	cells := make([][]string, len(rows))
	for i, m := range rows {
		cost := usSFormatCost(m.Cost)
		switch m.PricingStatus {
		case "included":
			cost = T("settings.usage.includedInPlan", "Included")
		case "unknown":
			cost = "—"
		}
		cells[i] = []string{m.ModelID, m.ProviderName, usSFormatNumber(m.MessageCount), usSFormatNumber(m.InputTokens),
			usSFormatNumber(m.OutputTokens), usSFormatNumber(m.CachedTokens), usSFormatNumber(m.CacheWriteTokens), cost}
	}
	// Column widths: max-content plus px-3 each side, then the spare width
	// of the w-full table in proportion.
	widths := make([]float32, len(heads))
	for j, h := range heads {
		w, _ := c.MeasureText(0, ui.Span{Text: h, Size: textSm, Weight: 500})
		widths[j] = w
	}
	for i, r := range cells {
		for j, s := range r {
			sp := ui.Span{Text: s, Size: textSm}
			switch {
			case j == 0:
				sp = ui.Span{Text: s, Size: textXs, Font: theme.FontMono}
			case j == 7 && rows[i].PricingStatus == "included":
				sp.Size = textXs
			case j == 7 && rows[i].PricingStatus != "unknown":
				sp.Weight = 500
			}
			w, _ := c.MeasureText(0, sp)
			widths[j] = max(widths[j], w)
		}
	}
	var sum float32
	for j := range widths {
		widths[j] += 19.5
		sum += widths[j]
	}
	avail := st.tableW
	if avail <= 0 {
		avail = 667.5
	}
	if sum < avail {
		k := avail / sum
		for j := range widths {
			widths[j] *= k
		}
	}
	tbl := ui.ScrollHorizontal(c.Key("usage-table"))
	tbl.Children(func() {
		ui.Column(c).Children(func() {
			row := func(i int, head bool, fn func(j int)) {
				r := ui.Row(c.Key(i)).AlignItems(ui.Stretch)
				if head || i < len(rows)-1 {
					r.BorderWidth(0, 0, 1, 0).BorderColor(p.Border)
				}
				if !head && r.Hovered() {
					r.Background(p.Muted.Alpha(0.5))
				}
				r.Children(func() {
					for j := range heads {
						cell := ui.Row(c.Key(j)).Width(widths[j]).Shrink(0).Padding(6.5, 9.75).AlignItems(ui.Center)
						if j >= 2 {
							cell.Justify(ui.End)
						}
						cell.Children(func() { fn(j) })
					}
				})
			}
			row(-1, true, func(j int) {
				ui.Text(c, heads[j]).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1)
			})
			for i, m := range rows {
				row(i, false, func(j int) {
					switch j {
					case 0:
						ui.Text(c, cells[i][0]).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).MaxLines(1)
					case 7:
						a.usSCostValue(c, p, st, fmt.Sprintf("table-%d", i), m.Cost, m.PricingStatus)
					default:
						ui.Text(c, cells[i][j]).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1)
					}
				})
			}
		})
	})
	if w := tbl.Bounds().W; w > 0 {
		st.tableW = w
	}
}

// ---- CostValue ----

// usSCostTip is one CostValue's Radix tooltip.
type usSCostTip struct {
	pres presence
	open bool
}

// usSCostValue is CostValue: "Included" or "—" with a tooltip to their
// left, else the font-medium cost, in the surrounding text-sm.
func (a *App) usSCostValue(c *ui.Context, p *theme.Palette, st *usSState, id string, cost float64, status string) {
	T := i18n.T
	var anchor ui.Element
	var hint string
	maxW := float32(0)
	switch status {
	case "included":
		anchor = ui.Text(c.Key("cv-"+id), T("settings.usage.includedInPlan", "Included")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(1)
		hint = T("settings.usage.includedInPlanHint", "")
	case "unknown":
		anchor = ui.Text(c.Key("cv-"+id), "—").FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground.Alpha(0.6)).MaxLines(1)
		hint = T("settings.usage.noPricingHint", "")
		maxW = 260
	default:
		ui.Text(c, usSFormatCost(cost)).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1)
		return
	}
	if st.costTips == nil {
		st.costTips = map[string]*usSCostTip{}
	}
	tip := st.costTips[id]
	if tip == nil {
		tip = &usSCostTip{}
		st.costTips[id] = tip
	}
	tip.open = anchor.Hovered()
	if !tip.pres.shown(tip.open) {
		return
	}
	ab := anchor.Bounds()
	if maxW == 0 {
		// Radix keeps the tip on screen: as wide as the room on the left.
		maxW = max(ab.X-6, 40)
	}
	usSRadixTip(c, p, &tip.pres, tip.open, anchor, hint, maxW)
}

// usSRadixTip is TooltipContent side="left": bg-popover, a border,
// rounded-md, px-3 py-1.5, text-xs text-balance, shadow-md, 6 off its
// trigger, fading and zooming in from the right.
func usSRadixTip(c *ui.Context, p *theme.Palette, pres *presence, open bool, anchor ui.Element, text string, maxW float32) {
	inner := maxW - 19.5 - 2
	tw, th := c.MeasureText(inner, ui.Span{Text: text, Size: textXs})
	w := usSBalance(c, text, textXs, inner, th)
	boxW := min(tw, inner) + 19.5 + 2
	ui.Overlay(c, func() {
		panel := ui.Column(c.Key("radix-tip")).AttachTo(anchor, ui.AnchorLeft, ui.AnchorRight).Margin(0, 6, 0, 0).
			Width(boxW).Padding(4.875, 9.75).Radius(radiusMd).Border(1, p.Border).Background(p.Popover).PassThrough().
			Shadow(0, 4, 6, -1, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 2, 4, -2, ui.RGBA(0, 0, 0, 0.1))
		pres.radix(panel, open, slide, 0, 1, 0.5)
		panel.Children(func() {
			ui.Text(c, text).Width(w).FontSize(textXs).LineHeight(lhXs).TextColor(p.PopoverForeground)
		})
	})
}

// usSBalance is text-wrap: balance: the narrowest width up to maxW that
// keeps text on as many lines as at maxW (h tall there).
func usSBalance(c *ui.Context, text string, size, maxW, h float32) float32 {
	lo, hi := float32(1), maxW
	for range 14 {
		mid := (lo + hi) / 2
		if _, mh := c.MeasureText(mid, ui.Span{Text: text, Size: size}); mh > h+0.5 {
			lo = mid
		} else {
			hi = mid
		}
	}
	return min(hi+0.5, maxW)
}
