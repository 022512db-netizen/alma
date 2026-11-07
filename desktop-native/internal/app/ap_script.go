package app

// ScriptRenderer: a Bun script's source with Run / Stop, the run's status
// and its streamed output (bunApiClient.executeWithOutput).

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// apScriptRun is one artifact's execution state.
type apScriptRun struct {
	state  string // idle | running | completed | error
	execID string
	output strings.Builder
	outStr string
	result *api.ApBunResult
	err    string
	seq    int
	cancel context.CancelFunc
	out    ui.ScrollState
}

// stop cancels a running script's stream (not the run: Stop does that).
func (r *apScriptRun) stop(a *App) {
	r.seq++
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
}

func (a *App) apScriptRun(s *apState, art *apArtifact) {
	r := s.script[art.id]
	if r == nil {
		r = &apScriptRun{state: "idle"}
		s.script[art.id] = r
	}
	r.stop(a)
	r.state, r.execID, r.result, r.err, r.outStr = "running", "", nil, "", ""
	r.output.Reset()
	if a.client == nil {
		r.state, r.err = "error", i18n.T("artifactsUi.executionFailed", "Execution failed")
		return
	}
	lang := "typescript"
	if apDisplayLang(art) == "javascript" {
		lang = "javascript"
	}
	cl, code, seq := a.client, art.content, r.seq
	ctx, cancel := context.WithCancel(artCtx(a))
	r.cancel = cancel
	go func() {
		defer cancel()
		id, err := cl.ApBunExecute(ctx, code, lang)
		a.update(func() {
			if r.seq == seq {
				r.execID = id
			}
		})
		var res *api.ApBunResult
		if err == nil {
			res, err = cl.ApBunStream(ctx, id, func(_, data string) {
				a.update(func() {
					if r.seq == seq {
						r.output.WriteString(data)
						r.outStr = r.output.String()
						r.out.Y = 1 << 30
					}
				})
			})
		}
		a.update(func() {
			if r.seq != seq {
				return
			}
			r.cancel = nil
			if err != nil {
				r.state, r.err = "error", err.Error()
				return
			}
			r.result = res
			if res != nil && res.Success {
				r.state = "completed"
			} else {
				r.state = "error"
				if res != nil && res.Error != "" {
					r.err = res.Error
				}
			}
			r.out.Y = 1 << 30
		})
	}()
}

func (a *App) apScriptStop(r *apScriptRun) {
	if r.execID == "" || a.client == nil {
		return
	}
	cl, id := a.client, r.execID
	r.stop(a)
	r.state = "idle"
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = cl.ApBunCancel(ctx, id)
	}()
}

func (a *App) apScriptRenderer(c *ui.Context, p *theme.Palette, s *apState, art *apArtifact) {
	r := s.script[art.id]
	if r == nil {
		r = &apScriptRun{state: "idle"}
		s.script[art.id] = r
	}
	red := ui.Hex("#ef4444")
	ui.Column(c.Key("ap-script")).Grow(1).FillWidth().MinHeight(0).Children(func() {
		// flex items-center gap-2 p-2 border-b border-border bg-muted/30
		ui.Row(c.Key("bar")).Shrink(0).FillWidth().AlignItems(ui.Center).Gap(6.5).Padding(6.5).
			Background(p.Muted.Alpha(0.3)).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
			running := r.state == "running"
			icon, label := apIPlay, i18n.T("artifactsUi.run", "Run")
			bg, fg := p.Primary, p.PrimaryForeground
			if running {
				icon, label = apISquare, i18n.T("common.stop", "Stop")
				bg, fg = p.Destructive, ui.Hex("#ffffff")
			}
			b := ui.ButtonBase(c.Key("run")).Height(26).Padding(0, 9.75).Gap(3.25).Radius(radiusMd).AlignItems(ui.Center).
				Shrink(0).Label(label)
			polDenBtn(b, 26, false) // ui.density, size sm (cz)
			b.Background(fadeColor(b, "bg", apHoverMix(bg, b.Hovered()), hoverDuration))
			b.Children(func() {
				ui.Icon(c, icon).Size(13, 13).TextColor(fg)
				ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(fg)
			})
			if b.Clicked() {
				if running {
					a.apScriptStop(r)
				} else {
					a.apScriptRun(s, art)
				}
			}
			ui.Row(c.Key("st")).MarginStart(-1).Grow(1).Justify(ui.End).Gap(6.5).AlignItems(ui.Center).Children(func() {
				switch r.state {
				case "running":
					ic := ui.Icon(c, apILoader2).Size(13, 13).TextColor(p.MutedForeground)
					ic.TransformOrigin(0.5, 0.5).Rotate(ic.Loop("spin", time.Second, ui.Linear) * 360)
				case "completed":
					ui.Icon(c, apICheckCircle).Size(13, 13).TextColor(ui.Hex("#22c55e"))
				case "error":
					ui.Icon(c, apIAlertCircle).Size(13, 13).TextColor(red)
				}
				if res := r.result; res != nil {
					t := strconv.Itoa(int(res.Duration)) + "ms"
					if res.ExitCode != 0 {
						t += " (exit: " + strconv.Itoa(res.ExitCode) + ")"
					}
					ui.Text(c, t).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
				}
			})
		})
		ui.Column(c.Key("code")).Grow(1).FillWidth().MinHeight(0).Children(func() {
			a.apCodeRenderer(c.Key("ap-script-code:"+art.id), p, s, art)
		})
		if r.outStr != "" || r.err != "" || (r.result != nil && r.result.Stderr != "") {
			ui.Column(c.Key("out")).Shrink(0).FillWidth().BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
				ui.Text(c, i18n.T("toolBlock.output", "Output")).FontSize(textXs).FontWeight(500).LineHeight(lhXs).
					TextColor(p.MutedForeground).Padding(4.875, 9.75).FillWidth().Background(p.Muted.Alpha(0.3)).
					BorderWidth(0, 0, 1, 0).BorderColor(p.Border)
				ui.Scroll(c.Key("out-sc")).Height(104).FillWidth().TrackScroll(&r.out).Children(func() {
					ui.Column(c.Key("pre")).Padding(9.75).FillWidth().Children(func() {
						fg := p.Foreground
						if r.err != "" {
							fg = red
						}
						if r.outStr != "" {
							ui.Text(c.Key("o"), r.outStr).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(fg).Selectable()
						} else if r.err != "" {
							ui.Text(c.Key("e"), r.err).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(fg).Selectable()
						}
						if r.result != nil && r.result.Stderr != "" {
							ui.Text(c.Key("se"), r.result.Stderr).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(red).Selectable()
						}
					})
				})
			})
		}
	})
}

// apHoverMix is a solid button's hover:bg-*/90.
func apHoverMix(bg ui.Color, hov bool) ui.Color {
	if hov {
		return bg.Alpha(0.9)
	}
	return bg
}
