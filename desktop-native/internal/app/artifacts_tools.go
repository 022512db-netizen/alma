package app

// The Tools tab: ToolRunsPanel (tools/ToolRunsPanel.tsx). It reads the
// thread's tool parts straight from the live message list, so streaming
// state changes show without a refetch.

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// artToolsState is the tab's own state.
type artToolsState struct{}

func (st *artToolsState) bind(a *App, s *artState)                            {}
func (st *artToolsState) leave(a *App, s *artState)                           {}
func (st *artToolsState) fileChanged(a *App, s *artState, path, event string) {}

// artToolRun is one tool call, as the panel lists it.
type artToolRun struct {
	callID    string
	name      string
	state     string
	errorText string
	startedAt int64 // unix ms, 0 when unknown
	hasStart  bool
	duration  float64
	hasDur    bool
	input     string
}

var (
	artToolNamePath   = regexp.MustCompile(`^(\w+)\s+(/\S.*)$`)
	artToolNameArtDir = regexp.MustCompile(`(?:/artifacts/|/workspaces/)[^/]+/(.+)$`)
)

// artToolNameRel is formatToolNameWithRelativePath.
func artToolNameRel(name string) string {
	m := artToolNamePath.FindStringSubmatch(name)
	if m == nil {
		return name
	}
	action, abs := m[1], m[2]
	if am := artToolNameArtDir.FindStringSubmatch(abs); am != nil {
		return action + " " + am[1]
	}
	var parts []string
	for _, p := range strings.Split(abs, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) > 3 {
		return action + " .../" + strings.Join(parts[len(parts)-3:], "/")
	}
	return name
}

// artToolActive is isActiveState: a call that has not settled yet.
func artToolActive(state string) bool {
	return state == "input-streaming" || state == "input-available"
}

// artToolRuns collects the thread's tool calls: newest first, unsettled
// calls ahead of finished ones.
func artToolRuns(msgs []api.Message) []artToolRun {
	var runs []artToolRun
	for i := range msgs {
		for _, part := range msgs[i].Message.Parts {
			dynamic := part.Type == "dynamic-tool"
			if !dynamic && !strings.HasPrefix(part.Type, "tool-") {
				continue
			}
			if part.ToolCallID == "" {
				continue
			}
			r := artToolRun{callID: part.ToolCallID, state: part.State, errorText: part.ErrorText}
			var extra struct {
				ToolName  json.RawMessage `json:"toolName"`
				StartedAt *float64        `json:"startedAt"`
				Duration  *float64        `json:"durationMs"`
			}
			_ = json.Unmarshal(part.Raw, &extra)
			if dynamic {
				r.name = artDynamicToolName(extra.ToolName)
			} else {
				r.name = strings.TrimPrefix(part.Type, "tool-")
			}
			if extra.StartedAt != nil {
				r.startedAt, r.hasStart = int64(*extra.StartedAt), true
			}
			if extra.Duration != nil {
				r.duration, r.hasDur = *extra.Duration, true
			}
			r.input = artToolInputText(part.Input)
			runs = append(runs, r)
		}
	}
	out := make([]artToolRun, 0, len(runs))
	for i := len(runs) - 1; i >= 0; i-- {
		if artToolActive(runs[i].state) {
			out = append(out, runs[i])
		}
	}
	for i := len(runs) - 1; i >= 0; i-- {
		if !artToolActive(runs[i].state) {
			out = append(out, runs[i])
		}
	}
	return out
}

// artDynamicToolName is extractToolName for a dynamic-tool part.
func artDynamicToolName(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return artToolNameRel(s)
	}
	var o struct {
		Name any `json:"name"`
		ID   any `json:"id"`
	}
	if json.Unmarshal(raw, &o) == nil {
		if n, ok := o.Name.(string); ok && n != "" {
			return artToolNameRel(n)
		}
		if n, ok := o.ID.(string); ok && n != "" {
			return artToolNameRel(n)
		}
	}
	return "dynamic-tool"
}

// artToolInputText is the input as the panel prints it: a string as is,
// anything else as compact JSON.
func artToolInputText(raw json.RawMessage) string {
	t := strings.TrimSpace(string(raw))
	if t == "" || t == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return t
	}
	switch x := v.(type) {
	case bool:
		if !x {
			return ""
		}
	case float64:
		if x == 0 {
			return ""
		}
	}
	// JSON.stringify keeps the keys in order: compact the raw text instead
	// of re-encoding the decoded map.
	var b bytes.Buffer
	if json.Compact(&b, raw) == nil {
		return b.String()
	}
	return artJSONCompact(v)
}

// artJSONCompact is JSON.stringify: compact and without HTML escaping.
func artJSONCompact(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return ""
	}
	return strings.TrimRight(b.String(), "\n")
}

// artToolDuration is formatDuration.
func artToolDuration(ms float64) string {
	if ms < 0 {
		return ""
	}
	if ms < 1000 {
		return itoa(int(ms + 0.5))
	}
	sec := int(ms / 1000)
	if m := sec / 60; m > 0 {
		return itoa(m) + "m " + itoa(sec%60) + "s"
	}
	return itoa(sec) + "s"
}

// artToolStateLabel is getToolStateLabel.
func artToolStateLabel(state string) string {
	switch state {
	case "input-streaming":
		return "Running (streaming input)"
	case "input-available":
		return "Running"
	case "output-available":
		return "Success"
	case "output-error":
		return "Error"
	}
	return state
}

// Tailwind v4's emerald / red / blue.
var (
	artTwEmerald400 = ui.Hex("#00d492")
	artTwEmerald500 = ui.Hex("#00bc7d")
	artTwEmerald600 = ui.Hex("#009966")
	artTwRed400     = ui.Hex("#ff6467")
	artTwRed500     = ui.Hex("#fb2c36")
	artTwRed600     = ui.Hex("#e7000b")
	artTwBlue400    = ui.Hex("#51a2ff")
	artTwBlue500    = ui.Hex("#2b7fff")
	artTwBlue600    = ui.Hex("#155dfc")
)

// artToolStateColors is getToolStateClass: background, text, border.
func artToolStateColors(p *theme.Palette, state string) (bg, fg, border ui.Color) {
	pick := func(base, light, dark ui.Color) (ui.Color, ui.Color, ui.Color) {
		fg := light
		if p.Dark {
			fg = dark
		}
		return base.Alpha(0.1), fg, base.Alpha(0.2)
	}
	switch state {
	case "output-available":
		return pick(artTwEmerald500, artTwEmerald600, artTwEmerald400)
	case "output-error":
		return pick(artTwRed500, artTwRed600, artTwRed400)
	case "input-streaming", "input-available":
		return pick(artTwBlue500, artTwBlue600, artTwBlue400)
	}
	return p.Muted, p.MutedForeground, p.Border
}

// artToolTime is toLocaleTimeString in the app's locale.
func artToolTime(c *ui.Context, ms int64) string {
	return fxSysTimeSec(time.UnixMilli(ms).Local()) // toLocaleTimeString() (fx_sysdates.go)
}

const (
	artText11 = 11 // text-[11px] is not scaled with the rem
	artLh11   = 15.4 / artText11
)

func (a *App) artToolsTab(c *ui.Context, p *theme.Palette, s *artState) {
	var runs []artToolRun
	if ts := a.states[s.threadID]; ts != nil && ts.data != nil {
		runs = artToolRuns(ts.data.Messages)
	}
	ui.Column(c.Key("art-tools")).Grow(1).FillWidth().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(6.5, 9.75).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
			ui.Text(c, i18n.T("toolRuns.title", "Tool Runs")).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(p.Foreground)
			ui.Text(c, "Per-call status from message parts (state/error/duration).").FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
		})
		ui.Scroll(c.Key("art-tools-scroll")).Grow(1).FillWidth().MinHeight(0).Padding(9.75).Children(func() {
			if len(runs) == 0 {
				ui.Text(c, "No tool calls in this thread yet.").FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
				return
			}
			ui.Column(c).FillWidth().Gap(6.5).Children(func() {
				for _, r := range runs {
					a.artToolRunCard(c.Key("run-"+r.callID), p, r)
				}
			})
		})
	})
}

// artToolRunCard is one run: name and call id beside the state pill, then
// timing, input and error.
func (a *App) artToolRunCard(c *ui.Context, p *theme.Palette, r artToolRun) {
	muted := func(s string) ui.Element {
		return ui.Text(c, s).FontSize(artText11).LineHeight(artLh11).TextColor(p.MutedForeground)
	}
	ui.Column(c).FillWidth().Radius(8.125).Border(1, p.Border).Background(p.Background.Alpha(0.5)).Padding(6.5).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6.5).Children(func() {
			ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, r.name).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(p.Foreground).SingleLine()
				muted(r.callID).SingleLine()
			})
			bg, fg, bd := artToolStateColors(p, r.state)
			ui.Row(c).Shrink(0).Padding(1.625, 6.5).Radius(999).Border(1, bd).Background(bg).Children(func() {
				ui.Text(c, artToolStateLabel(r.state)).FontSize(artText11).LineHeight(artLh11).TextColor(fg).NoWrap()
			})
		})
		if r.hasStart || r.hasDur {
			ui.Row(c).FillWidth().Wrap().GapX(9.75).GapY(3.25).Margin(6.5, 0, 0, 0).Children(func() {
				if r.hasStart {
					muted("Start: " + artToolTime(c, r.startedAt)).NoWrap()
				}
				if r.hasDur {
					d := artToolDuration(r.duration)
					if r.duration < 1000 && r.duration >= 0 {
						d += "ms"
					}
					muted("Duration: " + d).NoWrap()
				}
			})
		}
		if r.input != "" {
			ui.Text(c, artNoSlashBreak(r.input)).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(6).FillWidth().Margin(6.5, 0, 0, 0)
		}
		if r.state == "output-error" && r.errorText != "" {
			fg := artTwRed600
			if p.Dark {
				fg = artTwRed400
			}
			ui.Text(c, r.errorText).FontSize(textXs).LineHeight(lhXs).TextColor(fg).FillWidth().Margin(6.5, 0, 0, 0)
		}
	})
}
