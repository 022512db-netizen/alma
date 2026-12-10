package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A new chat's model and thinking pickers: before its first message starts
// the agent, the composer's tool row offers the models the agent's computer
// lists (GET /api/herdr/models) and the thinking levels the picked one
// takes, and the first send starts the agent on them (--model, --effort…,
// as the host says each agent takes them). A host that doesn't say, or an
// agent with no such flag, shows neither; once the agent runs, the running
// chat's own model chip takes over.

// hdsLaunch is the pickers' state on a new chat page.
type hdsLaunch struct {
	agent    herdr.AgentKind
	host     string
	opts     herdr.AgentLaunch
	asked    bool
	loaded   bool
	restored bool
	// model and effort: "" is the agent's own default.
	model, effort string

	mpop, epop cmpHover
	search     string
	hi         int
	scroll     bool
	focused    bool
}

// hdsLaunchPref is what's remembered of an agent's last pick.
type hdsLaunchPref struct {
	Model  string   `json:"model,omitempty"`
	Effort string   `json:"effort,omitempty"`
	Recent []string `json:"recent,omitempty"`
}

func hdsLaunchPrefKey(agent herdr.AgentKind) string { return "herdr.launch." + string(agent) }

// hdsLaunchRecentN is how many recent models the picker keeps on top.
const hdsLaunchRecentN = 4

// hdsLaunchShown is how many of a long list (pi's, omp's: hundreds) the
// picker shows before a search narrows it.
const hdsLaunchShown = 120

// hdsLaunchOf is cr's pickers, asking the host what the agent takes once.
func (a *App) hdsLaunchOf(cr *hdsCreating, b *herdr.ChatBackend) *hdsLaunch {
	if !herdr.AgentHasChat(string(cr.agent)) {
		return nil
	}
	if cr.launch == nil {
		cr.launch = &hdsLaunch{agent: cr.agent, host: cr.host}
	}
	l := cr.launch
	if !l.asked && b != nil {
		l.asked = true
		agent := string(cr.agent)
		go func() {
			ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
			opts, ok := b.AgentLaunchOf(ctx, agent)
			cancel()
			a.update(func() {
				if !ok {
					l.asked = false // asked again on a later frame, after a pause
					time.AfterFunc(5*time.Second, func() { a.update(func() {}) })
					return
				}
				l.opts, l.loaded = opts, true
				l.restore()
			})
		}()
	}
	return l
}

// restore puts back the agent's last pick: a model only while the host
// still lists it, a level only while that model takes it.
func (l *hdsLaunch) restore() {
	if l.restored || !l.opts.CanPick() {
		return
	}
	l.restored = true
	var pref hdsLaunchPref
	if !artPrefGet(hdsLaunchPrefKey(l.agent), &pref) {
		return
	}
	if pref.Model != "" && l.opts.Model(pref.Model) != nil {
		l.model = pref.Model
	}
	if pref.Effort != "" && slices.Contains(l.opts.EffortsFor(l.model), pref.Effort) {
		l.effort = pref.Effort
	}
}

// remember keeps the pick for the agent's next new chat.
func (l *hdsLaunch) remember() {
	var pref hdsLaunchPref
	artPrefGet(hdsLaunchPrefKey(l.agent), &pref)
	pref.Model, pref.Effort = l.model, l.effort
	if l.model != "" {
		pref.Recent = append([]string{l.model}, slices.DeleteFunc(pref.Recent, func(m string) bool { return m == l.model })...)
		if len(pref.Recent) > hdsLaunchRecentN {
			pref.Recent = pref.Recent[:hdsLaunchRecentN]
		}
	}
	artPrefSet(hdsLaunchPrefKey(l.agent), pref)
}

// Args is what the first send starts the agent with.
func (l *hdsLaunch) Args() []string {
	if l == nil || !l.loaded {
		return nil
	}
	return l.opts.Args(l.model, l.effort)
}

func (l *hdsLaunch) setModel(id string) {
	l.model = id
	if l.effort != "" && !slices.Contains(l.opts.EffortsFor(id), l.effort) {
		l.effort = ""
	}
	l.remember()
}

func (l *hdsLaunch) setEffort(e string) {
	l.effort = e
	l.remember()
}

// modelName is the model as the chip says it.
func (l *hdsLaunch) modelName() string {
	if l.model == "" {
		return i18n.T("herdr.launch.defaultModel", "Default model")
	}
	if m := l.opts.Model(l.model); m != nil {
		return m.Name()
	}
	return l.model
}

// defaultEffort is the level the picked model starts on by itself, where
// the host says.
func (l *hdsLaunch) defaultEffort() string {
	if m := l.opts.Model(l.model); m != nil {
		return m.DefaultEffort
	}
	return ""
}

var hdsEffortNames = map[string]string{
	"off": "Off", "none": "None", "minimal": "Minimal", "low": "Low", "medium": "Medium",
	"high": "High", "xhigh": "Extra high", "max": "Max", "ultra": "Ultra", "auto": "Auto",
}

func hdsEffortName(e string) string {
	if en, ok := hdsEffortNames[e]; ok {
		return i18n.T("herdr.launch.effort."+e, en)
	}
	return e
}

// hdsEffortBars is how many of the meter's four bars level fills among levels.
func hdsEffortBars(levels []string, level string) int {
	if level == "" || level == "off" || level == "none" {
		return 0
	}
	i := slices.Index(levels, level)
	if i < 0 {
		return 2
	}
	n := len(levels)
	if len(levels) > 0 && (levels[0] == "off" || levels[0] == "none") {
		i, n = i-1, n-1
	}
	if n <= 0 {
		return 0
	}
	return min(4, max(1, (i+1)*4/n+min(1, ((i+1)*4)%n)))
}

// hdsEffortMeter is four rising bars, filled to the level.
func hdsEffortMeter(c *ui.Context, p *theme.Palette, filled int, fg ui.Color) {
	ui.Row(c.Key("meter")).Height(10).Gap(1.5).AlignItems(ui.End).Shrink(0).PassThrough().Children(func() {
		for i := 0; i < 4; i++ {
			col := fg.Alpha(.22)
			if i < filled {
				col = fg
			}
			ui.Box(c.Key(fmt.Sprint("b", i))).Size(2.5, 4+float32(i)*2).Radius(1).Background(col)
		}
	})
}

// hdsLaunchChip is a tool-row chip that opens one of the pickers.
// A chip set off its default reads in the text colour.
func hdsLaunchChip(c *ui.Context, p *theme.Palette, key, label, title string, open, set bool, lead func()) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(22.75).Padding(0, 6.5).Gap(4.875).Radius(radiusMd).AlignItems(ui.Center).MinWidth(0).Shrink(1).Label(label)
	fg := p.MutedForeground
	if set {
		fg = p.Foreground.Alpha(.85)
	}
	if b.Hovered() || open {
		b.Background(p.Muted)
		fg = p.Foreground
	}
	z6Title(c, p, b, title).Children(func() {
		if lead != nil {
			lead()
		}
		ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(fg).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1).MaxWidth(180)
		ui.Icon(c, siChevronDown).Size(10.5, 10.5).Shrink(0).TextColor(fg).Opacity(.55)
	})
	return b
}

// hdsLaunchPickers are the model and level chips of a new chat's tool row,
// and their popovers; nothing while the host hasn't said, or the agent
// can't be started on a pick.
func (a *App) hdsLaunchPickers(c *ui.Context, p *theme.Palette, l *hdsLaunch, busy bool) {
	if l == nil || !l.loaded || !l.opts.CanPick() {
		return
	}
	T := i18n.T
	ui.Row(c.Key("hds-launch")).AlignItems(ui.Center).Gap(1.625).MinWidth(0).Shrink(1).Children(func() {
		mt := T("herdr.launch.modelTitle", "Model to start on")
		mb := hdsLaunchChip(c, p, "model", l.modelName(), mt, l.mpop.open, l.model != "", nil)
		if mb.Clicked() && !busy {
			l.mpop.open = !l.mpop.open
			l.epop.open = false
			if l.mpop.open {
				l.search, l.hi, l.focused, l.scroll = "", 0, false, true
			}
		}
		l.mpop.top = true
		a.cmpCard(c, p, mb, &l.mpop, 340, 6, func(panel ui.Element) { a.hdsLaunchModelList(c, p, l) })

		levels := l.opts.EffortsFor(l.model)
		if len(levels) == 0 {
			l.epop.open = false
			return
		}
		shown := l.effort
		label := hdsEffortName(l.effort)
		if l.effort == "" {
			shown = l.defaultEffort()
			label = T("herdr.launch.defaultEffort", "Default")
		}
		eb := hdsLaunchChip(c, p, "effort", label, T("herdr.launch.effortTitle", "Thinking effort"), l.epop.open, l.effort != "", func() {
			fg := p.MutedForeground
			if l.effort != "" {
				fg = p.Foreground.Alpha(.8)
			}
			hdsEffortMeter(c, p, hdsEffortBars(levels, shown), fg)
		})
		if eb.Clicked() && !busy {
			l.epop.open = !l.epop.open
			l.mpop.open = false
		}
		l.epop.top = true
		a.cmpCard(c, p, eb, &l.epop, 220, 6, func(panel ui.Element) { a.hdsLaunchEffortList(c, p, l, levels) })
	})
}

// hdsLaunchRow is one line of the model list.
type hdsLaunchRow struct {
	header string
	id     string
	model  *herdr.AgentModelOption
	custom bool
}

// hdsLaunchRows is the model list for the search q: the default, the
// recent picks (no search), the listed models by group, and q itself to
// start on as typed when it names none of them.
func hdsLaunchRows(l *hdsLaunch, q string, recent []string) (rows []hdsLaunchRow, more int) {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" || modelMatch(q, i18n.T("herdr.launch.defaultModel", "Default model")) {
		rows = append(rows, hdsLaunchRow{})
	}
	if q == "" {
		var rec []hdsLaunchRow
		for _, id := range recent {
			if m := l.opts.Model(id); m != nil {
				rec = append(rec, hdsLaunchRow{id: id, model: m})
			}
		}
		if len(rec) > 0 && len(l.opts.Models) > 8 {
			rows = append(rows, hdsLaunchRow{header: i18n.T("herdr.launch.recent", "Recent")})
			rows = append(rows, rec...)
		}
	}
	groups := 0
	last := "\x00"
	for _, m := range l.opts.Models {
		if m.Group != last {
			groups++
			last = m.Group
		}
	}
	last, shown := "\x00", 0
	exact := false
	for i := range l.opts.Models {
		m := &l.opts.Models[i]
		if !modelMatch(q, m.Name(), m.ID, m.Group, m.Description) {
			continue
		}
		if strings.EqualFold(m.ID, q) {
			exact = true
		}
		if shown >= hdsLaunchShown && m.ID != l.model {
			more++
			continue
		}
		shown++
		if groups > 1 && m.Group != last {
			last = m.Group
			h := m.Group
			if h == "" {
				h = i18n.T("herdr.launch.other", "Other")
			}
			rows = append(rows, hdsLaunchRow{header: h})
		}
		rows = append(rows, hdsLaunchRow{id: m.ID, model: m})
	}
	typed := strings.TrimSpace(q)
	if l.model != "" && l.opts.Model(l.model) == nil && (typed == "" || modelMatch(typed, l.model)) {
		rows = append(rows, hdsLaunchRow{header: i18n.T("herdr.launch.custom", "Custom")}, hdsLaunchRow{id: l.model, custom: true})
	} else if typed != "" && !exact && herdr.ValidLaunchModel(typed) && typed != l.model {
		rows = append(rows, hdsLaunchRow{header: i18n.T("herdr.launch.custom", "Custom")}, hdsLaunchRow{id: typed, custom: true})
	}
	return rows, more
}

func (a *App) hdsLaunchModelList(c *ui.Context, p *theme.Palette, l *hdsLaunch) {
	T := i18n.T
	var pref hdsLaunchPref
	artPrefGet(hdsLaunchPrefKey(l.agent), &pref)
	// The search as typed: its case is the id's (custom ids are passed on as is).
	rows, more := hdsLaunchRows(l, l.search, pref.Recent)
	if strings.TrimSpace(l.search) != "" {
		for i := range rows {
			if rows[i].custom && strings.EqualFold(rows[i].id, strings.TrimSpace(l.search)) {
				rows[i].id = strings.TrimSpace(l.search)
			}
		}
	}
	var sel []int
	for i, r := range rows {
		if r.header == "" {
			sel = append(sel, i)
		}
	}
	if l.hi >= len(sel) {
		l.hi = max(len(sel)-1, 0)
	}
	pick := func(r hdsLaunchRow) {
		l.setModel(r.id)
		l.mpop.open = false
	}
	ui.Row(c.Key("search")).Padding(0, 9.75).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.Border.Alpha(.7)).Children(func() {
		ui.Icon(c, siSearch).Size(13, 13).Shrink(0).TextColor(p.Foreground).Opacity(.45)
		in := ui.TextInputBase(c.Key("q"), &l.search).PlainSelection().Placeholder(T("herdr.launch.search", "Search models")).
			PlaceholderColor(p.MutedForeground.Alpha(.8)).TextColor(p.Foreground).FontSize(textSm).LineHeight(lhSm).
			Grow(1).Height(34).Padding(0, 6.5).Background(ui.Transparent).BorderWidth(0)
		if !l.focused {
			in.Focus()
			l.focused = true
		}
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Composing() || k.Mods&^ui.Shift != 0 {
				return false
			}
			switch k.Key {
			case ui.KeyDown:
				l.hi, l.scroll = min(l.hi+1, len(sel)-1), true
			case ui.KeyUp:
				l.hi, l.scroll = max(l.hi-1, 0), true
			case ui.KeyEnter:
				if l.hi < len(sel) {
					pick(rows[sel[l.hi]])
				}
			case ui.KeyEscape:
				l.mpop.open = false
			default:
				l.hi, l.scroll = 0, true
				return false
			}
			return true
		})
	})
	if len(sel) == 0 {
		ui.Text(c.Key("empty"), T("herdr.launch.noModels", "No models found")).Padding(16.25, 0).TextAlign(ui.Center).
			FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
		return
	}
	ui.Scroll(c.Key("list")).MaxHeight(340).Padding(4).Children(func() {
		si := 0
		for i, r := range rows {
			if r.header != "" {
				ui.Text(c.Key(fmt.Sprint("h", i)), r.header).Padding(7, 8, 3.25, 8).FontSize(textXs).FontWeight(500).LineHeight(lhXs).
					TextColor(p.MutedForeground).SingleLine().Ellipsis("…")
				continue
			}
			idx := si
			si++
			name := T("herdr.launch.defaultModel", "Default model")
			if r.model != nil {
				name = r.model.Name()
			} else if r.custom {
				name = r.id
				if r.id != l.model {
					name = T("herdr.launch.useTyped", "Use “{{model}}”", "model", r.id)
				}
			}
			it := ui.ButtonBase(c.Key(fmt.Sprint("r", i, r.id))).FillWidth().Padding(5.5, 8).Gap(7).Radius(7).AlignItems(ui.Start).Label(name)
			if idx == l.hi {
				it.Background(hoverFill(p))
			}
			if it.Hovered() && l.hi != idx {
				l.hi = idx
			}
			it.Children(func() {
				op := float32(0)
				if r.id == l.model {
					op = 1
				}
				ui.Icon(c, siChCheck).Size(13, 13).Shrink(0).Margin(1.5, 0, 0, 0).TextColor(p.Foreground).Opacity(op)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1.625).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, name).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
						if r.model != nil && r.model.Label != "" {
							ui.Text(c, r.model.ID).Font(theme.FontMono).FontSize(10).LineHeight(1.4).TextColor(p.MutedForeground.Alpha(.6)).
								SingleLine().Ellipsis("…").Grow(1).Shrink(2).MinWidth(0).TextAlign(ui.End)
						}
					})
					if r.model != nil && r.model.Description != "" {
						ui.Text(c, r.model.Description).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(2).Ellipsis("…").TextAlign(ui.Start)
					}
				})
			})
			if idx == l.hi && l.scroll {
				it.ScrollIntoView()
				l.scroll = false
			}
			if it.Clicked() {
				pick(r)
			}
		}
		if more > 0 {
			ui.Text(c.Key("more"), T("herdr.launch.more", "{{count}} more — search to find them", "count", fmt.Sprint(more))).
				Padding(6.5, 8).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground.Alpha(.8))
		}
	})
}

func (a *App) hdsLaunchEffortList(c *ui.Context, p *theme.Palette, l *hdsLaunch, levels []string) {
	T := i18n.T
	ui.Column(c.Key("efforts")).Padding(4).Gap(1).Children(func() {
		row := func(key, level, label, hint string) {
			it := ui.ButtonBase(c.Key(key)).FillWidth().Height(30).Padding(0, 8).Gap(8).Radius(7).AlignItems(ui.Center).Label(label)
			fg := p.Foreground
			if it.Hovered() {
				it.Background(hoverFill(p))
			}
			it.Children(func() {
				shown := level
				if level == "" {
					shown = l.defaultEffort()
					fg = p.MutedForeground
				}
				hdsEffortMeter(c, p, hdsEffortBars(levels, shown), fg)
				ui.Text(c, label).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				if hint != "" {
					ui.Text(c, hint).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).SingleLine().Shrink(0)
				}
				op := float32(0)
				if l.effort == level {
					op = 1
				}
				ui.Icon(c, siChCheck).Size(13, 13).Shrink(0).TextColor(p.Foreground).Opacity(op)
			})
			if it.Clicked() {
				l.setEffort(level)
				l.epop.open = false
			}
		}
		hint := ""
		if d := l.defaultEffort(); d != "" {
			hint = hdsEffortName(d)
		}
		row("default", "", T("herdr.launch.defaultEffort", "Default"), hint)
		ui.Box(c.Key("sep")).FillWidth().Height(1).Margin(3, 4).Background(p.Border.Alpha(.6))
		for _, lv := range levels {
			row("e-"+lv, lv, hdsEffortName(lv), "")
		}
	})
}
