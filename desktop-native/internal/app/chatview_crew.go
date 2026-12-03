package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/sidecar"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// AgentCrewPanel: the "Crew N" pill in the title bar (TitleBar.tsx) and
// its popover — the missions a thread's Task tool delegated work to, as a
// timeline of handoffs and runs, or HarnessTimelineView for sprint-harness
// missions (chatview_harness.go). It shows only when the open thread has
// missions; the timeline refetches on generation/subagent broadcasts.

const (
	cvCrewMinW     = 360 // CREW_PANEL_MIN_WIDTH
	cvCrewDefW     = 420
	cvCrewPillH    = 22.75 // h-7
	cvCrewThrottle = 700 * time.Millisecond
	cvCrewDedupe   = time.Second // SWR dedupingInterval
	cvCrewText11   = 11          // text-[11px]
	cvCrewLh11     = 15.4 / 11   // its inherited 1.4 line height
	cvCrewLh5      = 16.25       // leading-5
	cvCrewRadiusLg = 8.125       // rounded-lg (--radius)
	cvCrewTrack    = 1.98        // tracking-[0.18em] at 11px
	cvCrewFade     = 500 * time.Millisecond
)

// cvCrewSpinStill holds every crew spinner at its first frame (the e2e
// shots compare against references paused there).
var cvCrewSpinStill bool

type (
	cvCrewSpinKey   struct{}
	cvCrewBarKey    struct{}
	cvCrewOpenKey   struct{}
	cvCrewRotKey    struct{}
	cvCrewFadeKey   struct{}
	cvCrewHandleKey struct{}
)

// cvCrewData is one thread's timeline, prepared once per fetch so frames
// format nothing.
type cvCrewData struct {
	missions []cvCrewMV
	summary  string // "1 missions, 3 runs, 1 active"
	runs     string // the pill's count
}

type cvCrewMV struct {
	m         *api.CVCrewMission
	harness   bool
	objective string
	status    string // capitalized
	nActive   string
	nDone     string
	nHandoffs string
	items     []cvCrewItem
	h         cvHarnessMV
}

type cvCrewItem struct {
	key     string
	handoff *api.CVCrewHandoff
	run     *api.CVCrewRun
	jump    *api.CVCrewRun // the run a click lands on
	time    string
	kicker  string // "HANDOFF" / "RUN"
	// handoff
	verb, goal, writeBack, status, deliverable, result string
	// run
	mode, input, output string
}

// cvCrewJumpReq is crewJumpAtom: the thread to land in, the run's task and
// the mission root to fall back to.
type cvCrewJumpReq struct {
	thread, task, root string
	parent             string // the message hosting the task's card, once known
	resolved           bool   // the subagent lookup finished
	deadline           time.Time
}

// cvCrewState is the App's crew field.
type cvCrewState struct {
	thread    string
	cache     map[string]*cvCrewData
	seq       map[string]int
	fetchedAt map[string]time.Time

	open     bool
	pres     presence
	openedAt time.Time
	fresh    bool // the first frame of an open: bars mount at their width

	width       float32
	widthLoaded bool
	dragging    bool
	dragStart   float32
	dragAcc     float32

	lastRun  time.Time
	trailing *time.Timer

	sprintOpen  map[string]bool
	attemptOpen map[string]int
	expandH     map[string]float32

	pillW float32
	jump  *cvCrewJumpReq
}

// ---- data ----

func (a *App) cvCrewFetch(id string) {
	cl := a.client
	if cl == nil || id == "" {
		return
	}
	s := &a.crew
	if s.seq == nil {
		s.seq, s.fetchedAt, s.cache = map[string]int{}, map[string]time.Time{}, map[string]*cvCrewData{}
	}
	s.seq[id]++
	seq := s.seq[id]
	s.fetchedAt[id] = time.Now()
	s.lastRun = time.Now()
	go func() {
		tl, err := cl.CVCrew(a.ctx, id)
		var d *cvCrewData
		if err == nil {
			d = cvCrewPrepare(tl)
		}
		a.update(func() {
			if a.crew.seq[id] != seq || err != nil {
				return
			}
			a.crew.cache[id] = d
		})
	}()
}

// cvCrewSync fetches the open thread's crew when the thread changes (the
// SWR key), keeping what is cached on screen meanwhile.
func (a *App) cvCrewSync(c *ui.Context) {
	s := &a.crew
	if s.thread == a.current {
		return
	}
	s.thread = a.current
	if s.open {
		s.openedAt = c.Now()
		s.sprintOpen, s.attemptOpen = nil, nil
	}
	if a.current == "" {
		return
	}
	if t, ok := s.fetchedAt[a.current]; ok && time.Since(t) < cvCrewDedupe {
		return
	}
	a.cvCrewFetch(a.current)
}

// cvCrewOnEvent is the panel's chatThreadManager listener: terminal
// generation events refetch at once, subagent streaming at most every
// 700ms with a trailing call.
func (a *App) cvCrewOnEvent(ev api.Event) {
	switch ev.Type {
	case "generation_completed", "generation_error", "error", "subagent_message_added", "subagent_message_completed":
	default:
		return
	}
	id := a.crew.thread
	if id == "" || id != a.current {
		return
	}
	var d struct {
		ThreadID string `json:"threadId"`
		Context  struct {
			ThreadID string `json:"threadId"`
		} `json:"context"`
	}
	_ = json.Unmarshal(ev.Data, &d)
	if d.ThreadID != id && d.Context.ThreadID != id {
		return
	}
	s := &a.crew
	if ev.Type == "subagent_message_added" || ev.Type == "subagent_message_completed" {
		el := time.Since(s.lastRun)
		if el < cvCrewThrottle {
			if s.trailing == nil {
				s.trailing = time.AfterFunc(cvCrewThrottle-el, func() {
					a.update(func() {
						a.crew.trailing = nil
						if a.crew.thread == id {
							a.cvCrewFetch(id)
						}
					})
				})
			}
			return
		}
	}
	if s.trailing != nil {
		s.trailing.Stop()
		s.trailing = nil
	}
	a.cvCrewFetch(id)
}

var (
	cvCrewReFence  = regexp.MustCompile("```[\\s\\S]*?```")
	cvCrewReCode   = regexp.MustCompile("`([^`]*)`")
	cvCrewReImg    = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	cvCrewReLink   = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	cvCrewReHead   = regexp.MustCompile(`(?m)^\s{0,3}#{1,6}\s+`)
	cvCrewReQuote  = regexp.MustCompile(`(?m)^\s{0,3}>\s?`)
	cvCrewReBullet = regexp.MustCompile(`(?m)^\s{0,3}[-*+]\s+`)
	cvCrewReNum    = regexp.MustCompile(`(?m)^\s{0,3}\d+\.\s+`)
	cvCrewReEmph   = regexp.MustCompile(`\*\*|__|~~|\*|_`)
	cvCrewReSpace  = regexp.MustCompile(`\s+`)
)

// cvCrewPreview is toPreviewText: markdown flattened to one line.
func cvCrewPreview(md string) string {
	s := cvCrewReFence.ReplaceAllString(md, " ")
	s = cvCrewReCode.ReplaceAllString(s, "$1")
	s = cvCrewReImg.ReplaceAllString(s, " ")
	s = cvCrewReLink.ReplaceAllString(s, "$1")
	s = cvCrewReHead.ReplaceAllString(s, "")
	s = cvCrewReQuote.ReplaceAllString(s, "")
	s = cvCrewReBullet.ReplaceAllString(s, "")
	s = cvCrewReNum.ReplaceAllString(s, "")
	s = cvCrewReEmph.ReplaceAllString(s, "")
	s = cvCrewReSpace.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// cvCrewCap is CSS capitalize: each word's first letter upper-cased.
func cvCrewCap(s string) string {
	b := []rune(s)
	start := true
	for i, r := range b {
		if start && unicode.IsLetter(r) {
			b[i] = unicode.ToUpper(r)
		}
		start = unicode.IsSpace(r)
	}
	return string(b)
}

// cvCrewMode is a run's agent type as a reader would write it: "coder" →
// "Coder", "general-purpose" → "General purpose". Spaced-out capitals at 11px
// were hard to read (Discord: Lifesign).
func cvCrewMode(s string) string {
	s = strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(s))
	if s == "" {
		return ""
	}
	b := []rune(strings.ToLower(s))
	b[0] = unicode.ToUpper(b[0])
	return string(b)
}

// cvCrewTime is formatTimeLabel: Intl's short month, day, 2-digit time.
func cvCrewTime(ts string) string {
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return ""
	}
	return fxSysDayHM(t.Local(), false) // Intl.DateTimeFormat(undefined) (fx_sysdates.go)
}

func cvCrewParse(ts string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, ts)
	return t
}

func cvCrewPrepare(tl *api.CVCrewTimeline) *cvCrewData {
	d := &cvCrewData{}
	var runs, active int
	for i := range tl.Missions {
		m := &tl.Missions[i]
		runs += m.Summary.TotalRuns
		active += m.Summary.ActiveRuns
		mv := cvCrewMV{
			m:         m,
			harness:   m.HarnessMode == "sprint-harness",
			objective: cvCrewPreview(m.Objective),
			status:    cvCrewCap(m.Status),
			nActive:   strconv.Itoa(m.Summary.ActiveRuns),
			nDone:     strconv.Itoa(m.Summary.CompletedRuns),
			nHandoffs: strconv.Itoa(len(m.Handoffs)),
		}
		for j := range m.Handoffs {
			h := &m.Handoffs[j]
			verb := i18n.T("chat.crew.spawned", "Spawned")
			if h.FromRunID != "" {
				verb = i18n.T("chat.crew.delegated", "Delegated")
			}
			mv.items = append(mv.items, cvCrewItem{
				key: "h" + h.ID, kicker: strings.ToUpper(i18n.T("chat.crew.handoff", "Handoff")), handoff: h, jump: cvCrewRunForHandoff(m, h), time: cvCrewTime(h.CreatedAt),
				verb: verb, goal: cvCrewPreview(h.Packet.Goal), writeBack: h.Packet.WriteBack, status: cvCrewCap(h.Status),
				deliverable: cvCrewPreview(h.Packet.Deliverable), result: cvCrewPreview(h.ResultSummary),
			})
		}
		for j := range m.Runs {
			r := &m.Runs[j]
			mv.items = append(mv.items, cvCrewItem{
				key: "r" + r.ID, kicker: strings.ToUpper(i18n.T("chat.crew.run", "Run")), run: r, jump: r, time: cvCrewTime(r.CreatedAt),
				status: cvCrewCap(r.Status), mode: cvCrewMode(r.ExecutionMode),
				input: cvCrewPreview(r.InputSummary), output: cvCrewPreview(r.OutputSummary),
			})
		}
		slices.SortStableFunc(mv.items, func(x, y cvCrewItem) int {
			return cvCrewParse(x.created()).Compare(cvCrewParse(y.created()))
		})
		if mv.harness {
			mv.h = cvHarnessPrepare(m)
		}
		d.missions = append(d.missions, mv)
	}
	d.runs = strconv.Itoa(runs)
	d.summary = i18n.T("chat.crew.summary", "{{missions}} missions, {{runs}} runs, {{active}} active",
		"missions", strconv.Itoa(len(tl.Missions)), "runs", d.runs, "active", strconv.Itoa(active))
	return d
}

func (it *cvCrewItem) created() string {
	if it.handoff != nil {
		return it.handoff.CreatedAt
	}
	return it.run.CreatedAt
}

// cvCrewRunForHandoff is runForHandoff: the run a handoff spawned.
func cvCrewRunForHandoff(m *api.CVCrewMission, h *api.CVCrewHandoff) *api.CVCrewRun {
	for i := range m.Runs {
		if h.ToRunID != "" && m.Runs[i].ID == h.ToRunID {
			return &m.Runs[i]
		}
	}
	for i := range m.Runs {
		if m.Runs[i].SpawnedByHandoffID == h.ID {
			return &m.Runs[i]
		}
	}
	return nil
}

// ---- width persistence (localStorage agent-crew-panel-width) ----

func cvCrewWidthPath() string {
	dir := sidecar.DataDir()
	if dir == "" {
		d, err := os.UserConfigDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(d, "alma")
	}
	return filepath.Join(dir, "native-crew-panel-width.json")
}

func (a *App) cvCrewLoadWidth() {
	s := &a.crew
	if s.widthLoaded {
		return
	}
	s.widthLoaded, s.width = true, cvCrewDefW
	if p := cvCrewWidthPath(); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			var w float64
			if json.Unmarshal(b, &w) == nil && w >= cvCrewMinW {
				s.width = float32(w)
			}
		}
	}
}

func (a *App) cvCrewSaveWidth() {
	w := a.crew.width
	go func() {
		p := cvCrewWidthPath()
		if p == "" {
			return
		}
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(strconv.FormatFloat(float64(w), 'f', -1, 32)), 0o644)
	}()
}

// ---- jump (crewJumpAtom + Chat.tsx's consumer) ----

// cvCrewJump lands in the mission's thread at the run's work: the message
// hosting its subagent card, else the mission root. The panel stays open.
// View-only: it moves the list, never the thread's messages.
func (a *App) cvCrewJump(m *api.CVCrewMission, run *api.CVCrewRun) {
	j := &cvCrewJumpReq{thread: m.ThreadID, root: m.RootMessageID, deadline: time.Now().Add(5 * time.Second)}
	if run != nil {
		j.task = run.TaskID
	}
	a.crew.jump = j
	if j.task == "" {
		j.resolved = true
	} else if cl := a.client; cl != nil {
		go func() {
			subs, _ := cl.CVCrewSubagents(a.ctx, j.thread)
			a.update(func() {
				for i := len(subs) - 1; i >= 0; i-- {
					if subs[i].Metadata.SubagentTaskID == j.task && subs[i].Metadata.SubagentParentMessageID != "" {
						j.parent = subs[i].Metadata.SubagentParentMessageID
						break
					}
				}
				j.resolved = true
			})
		}()
	} else {
		j.resolved = true
	}
	if a.current != m.ThreadID {
		a.navigate(m.ThreadID)
	}
}

// cvCrewJumpTick scrolls once the thread's messages hold a candidate,
// retrying while they load; with no candidate it drops the jump.
func (a *App) cvCrewJumpTick(c *ui.Context) {
	j := a.crew.jump
	if j == nil {
		return
	}
	if j.parent == "" && j.root == "" && j.resolved {
		a.crew.jump = nil
		return
	}
	if time.Now().After(j.deadline) || a.current != j.thread {
		a.crew.jump = nil
		return
	}
	ts := a.states[j.thread]
	if !j.resolved || ts == nil || ts.data == nil {
		c.After(50 * time.Millisecond)
		return
	}
	msgs := ts.data.Messages
	for _, want := range [2]string{j.parent, j.root} {
		if want == "" {
			continue
		}
		for i := range msgs {
			if msgs[i].ID == want {
				ts.list.ScrollTo(i, ui.Start)
				a.w6CardJumpStart(ts, j.task) // w6_cardjump.go: land on the Task card
				a.crew.jump = nil
				return
			}
		}
	}
	c.After(50 * time.Millisecond)
}

// ---- view ----

// cvCrewPillRight is the pill's right inset in the main pane's title row:
// right-14 beside a bare corner (macOS, or a tiling WM that hides the
// window controls: TitleBar.tsx's bareCorner), else right-[116px] clear of
// the window controls — both from the Electron pane's right edge, which
// sits cvCrewPaneInset in from the native title row's.
func cvCrewPillRight() float32 {
	if gwmBareCorner() {
		return 45.5 + cvCrewPaneInset
	}
	return 116 + cvCrewPaneInset
}

const cvCrewPaneInset = 7.5

// titleLineTop is the top that centres an h-high control on the title
// strip's line, where the strip's 26-high buttons sit (the top bar row's
// padding). The crew pill (8.1) and Outputs & Sources (chromeTop-.725) sat
// 3.3 and 2.35 over it, out of line with the buttons beside them
// (Discord: Luka).
func titleLineTop(h float32) float32 {
	return w3Num(chromeTop, 3.625) + (iconBtn-h)/2
}

// cvCrewReserve is the room the pill takes at the title row's end, 0 when
// it is hidden (the centered title can stop short of it).
func (a *App) cvCrewReserve() float32 {
	d := a.crew.cache[a.current]
	if a.current == "" || d == nil || len(d.missions) == 0 {
		return 0
	}
	return a.crew.pillW + cvCrewPillRight() + 8
}

func cvCrewGreen(p *theme.Palette) ui.Color {
	if p.Dark {
		return ui.Hex("#8fbca5")
	}
	return ui.Hex("#648c79")
}

func cvCrewRed(p *theme.Palette) ui.Color {
	if p.Dark {
		return ui.Hex("#c2918e")
	}
	return ui.Hex("#a16e67")
}

// cvCrewTone is missionStatusTone / runStatusTone.
func cvCrewTone(p *theme.Palette, status string) ui.Color {
	switch status {
	case "completed":
		return cvCrewGreen(p)
	case "failed", "cancelled":
		return cvCrewRed(p)
	}
	return p.MutedForeground
}

// cvCrewSpin turns a Loader2 as animate-spin does.
func cvCrewSpin(ic ui.Element) {
	if cvCrewSpinStill {
		return
	}
	ic.Rotate(spinDeg(ic, cvCrewSpinKey{}, time.Second))
}

// cvCrewFadeIn is FadeSlideIn: opacity 0 -> 1 over 500ms ease-out, delay
// after the panel's content mounted.
func (a *App) cvCrewFadeIn(c *ui.Context, e ui.Element, delay time.Duration) {
	el := c.Now().Sub(a.crew.openedAt) - delay
	if el >= cvCrewFade {
		return
	}
	if el < 0 {
		e.Opacity(0)
		c.After(-el)
		return
	}
	e.Opacity(twEaseOut(float32(el) / float32(cvCrewFade)))
	c.After(time.Second / 120)
}

// cvCrewPill is the title bar's AgentCrewPanel: the pill and its popover.
func (a *App) cvCrewPill(c *ui.Context, p *theme.Palette) {
	a.cvCrewSync(c)
	a.cvCrewJumpTick(c)
	s := &a.crew
	d := s.cache[a.current]
	if a.current == "" || d == nil || len(d.missions) == 0 {
		s.open = false
		s.pres = presence{}
		return
	}
	a.cvCrewLoadWidth()
	label := i18n.T("chat.crew.title", "Crew")
	b := ui.ButtonBase(c.Key("cv-crew-pill")).Absolute().Top(titleLineTop(cvCrewPillH)).Right(cvCrewPillRight()).Height(cvCrewPillH).
		Padding(0, 8.125).Gap(4.875).AlignItems(ui.Center).Radius(cvCrewPillH/2).Label(label).
		Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 1, 2, -1, ui.RGBA(0, 0, 0, 0.1))
	// Button variant="outline": in dark its dark:bg-input/30 and
	// dark:border-input win over the pill's own bg and border classes.
	hov := b.Hovered()
	switch {
	case p.Dark && hov:
		b.Border(1, p.Input).Background(p.Input.Alpha(0.5))
	case p.Dark:
		b.Border(1, p.Input).Background(p.Input.Alpha(0.3))
	case hov:
		b.Border(1, p.Border.Alpha(0.6)).Background(p.Muted.Alpha(0.6))
	default:
		b.Border(1, p.Border.Alpha(0.6)).Background(p.Background.Alpha(0.45))
	}
	b.Transition(colorFade(hoverDuration))
	b.BackdropBlur(8) // backdrop-blur
	b.Children(func() {
		ui.Icon(c, cvciUsers).Size(11.375, 11.375).TextColor(p.MutedForeground)
		ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.Foreground.Alpha(0.9))
		ui.Text(c, d.runs).FontSize(11).LineHeight(14.6667 / 11).FontWeight(600).FontFeatures("tnum").
			TextColor(p.Foreground.Alpha(0.9)).Opacity(0.7)
	})
	s.pillW = b.Bounds().W
	if b.Clicked() {
		s.open = !s.open
	}
	open := s.open
	shown := s.pres.shown(open)
	if !shown {
		return
	}
	if s.pres.entering {
		s.openedAt = c.Now()
		s.sprintOpen, s.attemptOpen = nil, nil
	}
	s.fresh = s.pres.entering
	ww, wh := c.Size()
	w := min(s.width, max(cvCrewMinW, ww-32), ww-26)
	ui.PopoverBase(c, b, &shown, func(panel ui.Element) {
		panel.AttachTo(b, ui.AnchorBottomEnd, ui.AnchorTopEnd).Margin(8, 0, 0, 0)
		// p2: Radix's transformOrigin middleware with no <Arrow> takes the
		// align edge (bottom-end → "100% 0"), not the trigger's centre;
		// Electron's open-50/100 frames put the panel 0.74 px further right.
		s.pres.radix(panel, open, 0, -slide, 1, 0)
		panel.Width(w).Radius(28).Background(p.Popover).Border(1, p.Border).Clip().
			FloatShadow(0, 16, 44, 0, popShade(p)).FloatShadow(0, 2, 8, 0, popShadeNear(p))
		panel.Children(func() {
			ui.Column(c).Padding(13, 16.25).BorderWidth(0, 0, 1, 0).BorderColor(p.Border.Alpha(0.6)).Children(func() {
				ui.Text(c, label).FontSize(textBody).LineHeight(1.5).FontWeight(600).TextColor(p.Foreground)
				ui.Text(c, d.summary).FontSize(textXs).LineHeight(cvCrewLh5/textXs).TextColor(p.MutedForeground).Margin(3.25, 0, 0, 0)
			})
			ui.Scroll(c.Key("cv-crew-body")).MaxHeight(0.7 * wh).Padding(13).Children(func() {
				for i := range d.missions {
					mv := &d.missions[i]
					sec := ui.Column(c.Key(mv.m.ID))
					top, bot := float32(13), float32(13)
					if i == 0 {
						top = 0
					} else {
						sec.BorderWidth(1, 0, 0, 0).BorderColor(p.Border.Alpha(0.5))
					}
					if i == len(d.missions)-1 {
						bot = 0
					}
					if mv.harness {
						// HarnessTimelineView is a bare <section>: no padding, no rule.
						top, bot = 0, 0
						sec.BorderWidth(0)
					}
					sec.Padding(top, 0, bot, 0).Children(func() {
						if mv.harness {
							a.cvHarnessView(c, p, mv)
						} else {
							a.cvCrewMission(c, p, mv)
						}
					})
				}
			})
			a.cvCrewHandle(c, p, ww)
		})
	})
	if open && !shown {
		s.open = false
	}
}

// cvCrewHandle is the left-edge resize handle: dragging left widens the
// right-anchored panel.
func (a *App) cvCrewHandle(c *ui.Context, p *theme.Palette, ww float32) {
	s := &a.crew
	h := ui.Box(c.Key(cvCrewHandleKey{})).Absolute().Left(0).Top(0).Bottom(0).Width(6.5).
		Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorResizeEW).
		Tooltip(i18n.T("common.dragToResize", "Drag to resize"))
	if dx, _, ok := h.Dragged(); ok {
		if !s.dragging {
			s.dragging, s.dragStart, s.dragAcc = true, s.width, 0
		}
		s.dragAcc += dx
		s.width = min(max(cvCrewMinW, ww-32), max(cvCrewMinW, s.dragStart-s.dragAcc))
	} else if s.dragging {
		s.dragging = false
		a.cvCrewSaveWidth()
	}
	col := p.Border.Alpha(0.7)
	if h.Hovered() || s.dragging {
		col = p.Primary.Alpha(0.6)
	}
	h.Children(func() {
		ui.Box(c).Size(3.25, 32.5).Radius(1.625).Background(col).Transition(colorFade(hoverDuration))
	})
}

// cvCrewIconBtn is the ghost size-icon jump button (rounded-xl), muted at
// alpha a, foreground on hover.
func cvCrewIconBtn(c *ui.Context, p *theme.Palette, size, icon, alpha float32, label string) ui.Element {
	b := ui.ButtonBase(c).Size(size, size).Radius(radiusXl).Justify(ui.Center).AlignItems(ui.Center).Shrink(0).Label(label).Tooltip(label)
	hov := b.Hovered()
	fg := p.MutedForeground.Alpha(alpha)
	if hov {
		fg = p.Foreground
		b.Background(p.Muted.Alpha(0.5))
	}
	b.Transition(colorFade(hoverDuration))
	b.Children(func() {
		ic := ui.Icon(c, cvciArrowUpRight).Size(icon, icon)
		ic.TextColor(fadeColor(ic, fgKey{}, fg, hoverDuration))
	})
	return b
}

// cvCrewMission is CrewMissionCard for a plain mission.
func (a *App) cvCrewMission(c *ui.Context, p *theme.Palette, mv *cvCrewMV) {
	m := mv.m
	jumpLabel := i18n.T("chat.crew.jumpToWork", "View in thread")
	ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Start).Gap(9.75).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, m.Title).FontSize(textSm).LineHeight(lhSm).FontWeight(600).TextColor(p.Foreground)
			if mv.objective != "" {
				ui.Text(c, mv.objective).FontSize(textXs).LineHeight(cvCrewLh5/textXs).TextColor(p.MutedForeground).
					MaxLines(2).Ellipsis("…").Margin(3.25, 0, 0, 0)
			}
		})
		ui.Row(c).Shrink(0).Gap(3.25).AlignItems(ui.Center).Children(func() {
			if cvCrewIconBtn(c, p, iconBtn, 11.375, 0.6, jumpLabel).Clicked() {
				a.cvCrewJump(m, nil)
			}
			ui.Text(c, mv.status).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(cvCrewTone(p, m.Status))
		})
	})
	ui.Row(c).Gap(13).Margin(6.5, 0, 0, 0).Children(func() {
		cvCrewCount(c, p, mv.nActive, i18n.T("chat.crew.running", "Running"))
		cvCrewCount(c, p, mv.nDone, i18n.T("chat.crew.completed", "Done"))
		cvCrewCount(c, p, mv.nHandoffs, i18n.T("chat.crew.handoffs", "Handoffs"))
	})
	ui.Column(c).Gap(6.5).Margin(9.75, 0, 0, 0).Children(func() {
		for i := range mv.items {
			it := &mv.items[i]
			last := i == len(mv.items)-1
			ui.Row(c.Key(it.key)).AlignItems(ui.Stretch).Gap(3.25).Children(func() {
				ui.Box(c).Width(14).Shrink(0).Children(func() {
					ui.Box(c).Size(8.125, 8.125).Radius(4.0625).Background(p.Foreground.Alpha(0.7)).Margin(4.875, 0, 0, 2.9375)
					if !last {
						ui.Box(c).Absolute().Left(6.5).Top(13).Bottom(-14).Width(1).Background(p.Border.Alpha(0.8))
					}
				})
				a.cvCrewCard(c, p, mv, it, jumpLabel)
			})
		}
	})
}

func cvCrewCount(c *ui.Context, p *theme.Palette, n, label string) {
	ui.Row(c).Gap(2.71).AlignItems(ui.Baseline).Children(func() {
		ui.Text(c, n).FontSize(textXs).LineHeight(lhXs).FontWeight(600).FontFeatures("tnum").TextColor(p.Foreground)
		ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
	})
}

// cvCrewCard is one timeline entry: flat, hover is the only fill, and a
// click anywhere jumps to the work.
func (a *App) cvCrewCard(c *ui.Context, p *theme.Palette, mv *cvCrewMV, it *cvCrewItem, jumpLabel string) {
	card := ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Padding(4.875, 6.5).Margin(0, -6.5, 0, 0).Radius(cvCrewRadiusLg).Label(jumpLabel).Cursor(ui.CursorPointer)
	if card.Hovered() {
		card.Background(rowHover(p))
	}
	card.Transition(colorFade(hoverDuration))
	jumped := false
	muted7 := p.MutedForeground.Alpha(0.7)
	card.Children(func() {
		ui.Row(c).Height(iconBtn).AlignItems(ui.Center).Gap(6.5).Children(func() {
			if it.handoff != nil {
				ui.Icon(c, cvciGitBranch).Size(11.375, 11.375).TextColor(muted7)
			} else {
				var icon = cvciClock3
				switch it.run.Status {
				case "completed":
					icon = cvciCheckCircle2
				case "failed", "cancelled":
					icon = cvciXCircle
				case "running":
					icon = cvciLoader2
				}
				ic := ui.Icon(c, icon).Size(11.375, 11.375).TextColor(muted7)
				if it.run.Status == "running" {
					cvCrewSpin(ic)
				}
			}
			ui.Text(c, it.kicker).FontSize(cvCrewText11).LineHeight(cvCrewLh11).FontWeight(500).LetterSpacing(cvCrewTrack).TextColor(muted7)
			ui.Box(c).Grow(1)
			ui.Text(c, it.time).FontSize(cvCrewText11).LineHeight(cvCrewLh11).FontWeight(500).TextColor(muted7)
			if cvCrewIconBtn(c, p, iconBtn, 9.75, 0.5, jumpLabel).Clicked() {
				jumped = true
			}
		})
		if it.handoff != nil {
			ui.Row(c).Gap(6.5).AlignItems(ui.Center).Margin(4.875, 0, 0, 0).Children(func() {
				ui.Text(c, it.verb).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(p.Foreground)
				ui.Icon(c, cvciArrowRight).Size(11.375, 11.375).TextColor(p.MutedForeground)
				ui.Text(c, it.handoff.ToAgentName).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(p.Foreground)
			})
			cvCrewClamp(c, it.goal, textXs, 2, p.MutedForeground, 4.875)
			ui.Row(c).Gap(4.875).AlignItems(ui.Center).Margin(3.25, 0, 0, 0).Children(func() {
				ui.Text(c, it.writeBack).FontSize(cvCrewText11).LineHeight(cvCrewLh11).TextColor(p.MutedForeground)
				ui.Text(c, "·").FontSize(cvCrewText11).LineHeight(cvCrewLh11).TextColor(p.MutedForeground)
				ui.Text(c, it.status).FontSize(cvCrewText11).LineHeight(cvCrewLh11).TextColor(p.MutedForeground)
			})
			cvCrewClamp(c, it.deliverable, cvCrewText11, 2, p.MutedForeground, 4.875)
			cvCrewClamp(c, it.result, cvCrewText11, 2, p.Foreground.Alpha(0.8), 4.875)
			return
		}
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(9.75).Margin(4.875, 0, 0, 0).Children(func() {
			ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, it.run.AgentName).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(p.Foreground).MaxLines(1).Ellipsis("…")
				ui.Text(c, it.mode).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…").Margin(1.625, 0, 0, 0)
			})
			ui.Text(c, it.status).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(cvCrewTone(p, it.run.Status)).Shrink(0)
		})
		cvCrewClamp(c, it.input, textXs, 2, p.MutedForeground, 4.875)
		cvCrewClamp(c, it.output, cvCrewText11, 3, p.Foreground.Alpha(0.8), 4.875)
	})
	if jumped || card.Clicked() {
		a.cvCrewJump(mv.m, it.jump)
	}
}

// cvCrewClamp is CrewRichText's clamped plain-text preview (leading-5).
func cvCrewClamp(c *ui.Context, s string, size float32, lines int, col ui.Color, mt float32) {
	if s == "" {
		return
	}
	ui.Text(c, s).FontSize(size).LineHeight(cvCrewLh5/size).TextColor(col).MaxLines(lines).Ellipsis("…").Margin(mt, 0, 0, 0)
}

// cvCrewTrim is a string's first n runes (grade.feedback.slice(0, 100)).
func cvCrewTrim(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}
