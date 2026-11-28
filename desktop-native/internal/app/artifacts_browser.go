package app

// The Browser tab's shell (preview/PreviewContainer.tsx): the tab strip,
// the control bar with the dev-server controls, and the idle, starting,
// installing and error bodies. The page view itself belongs to the
// browser area; artBrowserPage is its slot.

import (
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// artBrowserState is the tab's own state.
type artBrowserState struct {
	address   string   // the address bar's text
	url       string   // the page the tab shows ("" = no page)
	entry     string   // the HTML entry the server was started with
	static    bool     // entry is served as a file, not through the project's dev server
	files     []string // HTML entries offered by the picker
	picking   bool     // the entry picker is open
	requested bool     // a start is in flight (before the status says so)
	polling   bool
	seq       int
	w2pick    w2PickerState // the entry picker's search / highlight (w2)
}

func (st *artBrowserState) bind(a *App, s *artState) {
	*st = artBrowserState{seq: st.seq + 1}
}

func (st *artBrowserState) leave(a *App, s *artState) {
	*st = artBrowserState{seq: st.seq + 1}
}

func (st *artBrowserState) fileChanged(a *App, s *artState, path, event string) {}

// artPreviewStatus is the server's status, with a start in flight
// counting as starting.
func artPreviewStatus(s *artState) string {
	st := ""
	if s.preview != nil {
		st = s.preview.Status
	}
	if s.brw.requested && st != "running" && st != "installing" && st != "error" {
		return "starting"
	}
	return st
}

// artBrowserStart is handleStartPreview: one entry (or none) starts at
// once, several open the picker.
func (a *App) artBrowserStart(s *artState) {
	st := &s.brw
	c := s.cl(a)
	if c == nil || s.wsID == "" {
		return
	}
	if st.entry != "" {
		a.artBrowserStartWith(s, st.entry, st.static)
		return
	}
	ws, seq := s.wsID, st.seq
	go func() {
		files, err := c.ArtPreviewHTMLFiles(a.ctx, ws)
		a.update(func() {
			if st.seq != seq {
				return
			}
			if err != nil || len(files) <= 1 {
				entry := ""
				if len(files) == 1 {
					entry = files[0]
				}
				a.artBrowserStartEntry(s, entry)
				return
			}
			for _, f := range files {
				if f == "index.html" {
					a.artBrowserStartEntry(s, "")
					return
				}
			}
			st.files, st.picking = files, true
			st.w2pick = w2PickerState{}
		})
	}()
}

// artBrowserStartEntry is startPreview(entry).
func (a *App) artBrowserStartEntry(s *artState, entry string) { a.artBrowserStartWith(s, entry, false) }

// artBrowserOpenHTML is FilePreview's startPreview(path, {staticOnly:
// true}): an HTML file opened from a chat link, a reply's file card or the
// preview's globe shows that file, served as it is. Without staticOnly a
// Vite project started its dev server and showed the app instead — a Tauri
// app's page failing on invoke, red (Discord: Lifesign).
func (a *App) artBrowserOpenHTML(s *artState, entry string) { a.artBrowserStartWith(s, entry, true) }

func (a *App) artBrowserStartWith(s *artState, entry string, static bool) {
	st := &s.brw
	c := s.cl(a)
	if c == nil {
		return
	}
	st.picking, st.entry, st.static, st.requested = false, entry, static && entry != "", true
	ws, seq, static := s.wsID, st.seq, st.static
	tsPreviewStarting(s)
	ready := a.tsPreviewWatch(s)
	go func() {
		tsPreviewWait(ready)
		info, err := c.ArtPreviewStart(a.ctx, ws, entry, static)
		a.update(func() {
			if st.seq != seq {
				return
			}
			st.requested = false
			if err != nil {
				s.preview = artPreviewErr(s, tsPreviewErrMsg(err))
				return
			}
			s.preview = info
			a.artBrowserFollow(s)
		})
	}()
	a.artBrowserPoll(s)
}

// artBrowserPoll polls the status every second while the server comes
// up, as the TSX's preview_status socket events would.
func (a *App) artBrowserPoll(s *artState) {
	st := &s.brw
	c := s.cl(a)
	if st.polling || c == nil {
		return
	}
	st.polling = true
	ws, seq := s.wsID, st.seq
	go func() {
		deadline := time.Now().Add(3 * time.Minute)
		for time.Now().Before(deadline) {
			time.Sleep(time.Second)
			info, err := c.ArtPreviewStatus(a.ctx, ws)
			done := make(chan bool, 1)
			a.update(func() {
				if st.seq != seq {
					done <- true
					return
				}
				if err == nil && info != nil && !(st.requested && info.Status != "running" && info.Status != "error" && info.Status != "installing") && tsPreviewTakes(s.preview, info) {
					s.preview = info
				}
				a.artBrowserFollow(s)
				stat := artPreviewStatus(s)
				done <- stat != "starting" && stat != "installing"
			})
			if <-done {
				break
			}
		}
		a.update(func() {
			if st.seq == seq {
				st.polling = false
			}
		})
	}()
}

// artBrowserFollow points the tab at the server once it runs.
func (a *App) artBrowserFollow(s *artState) {
	st := &s.brw
	if s.preview != nil && s.preview.Status == "running" && s.preview.URL != "" && st.url == "" {
		st.url = s.preview.URL
		st.address = s.preview.URL
	}
}

// artBrowserStop is handleStop.
func (a *App) artBrowserStop(s *artState) {
	st := &s.brw
	c := s.cl(a)
	if c == nil || s.wsID == "" {
		return
	}
	if s.preview != nil && st.url == s.preview.URL {
		st.url, st.address = "", ""
	}
	ws, seq := s.wsID, st.seq
	go func() {
		_ = c.ArtPreviewStop(a.ctx, ws)
		info, err := c.ArtPreviewStatus(a.ctx, ws)
		a.update(func() {
			if st.seq != seq {
				return
			}
			if err == nil {
				s.preview = info
			} else if s.preview != nil {
				cp := *s.preview
				cp.Status = "stopped"
				s.preview = &cp
			}
		})
	}()
}

func artPreviewErr(s *artState, msg string) *api.ArtPreviewInfo {
	var cp api.ArtPreviewInfo
	if s.preview != nil {
		cp = *s.preview
	}
	cp.Status, cp.LastError = "error", msg
	return &cp
}

// artBrowserNavigate is the address bar's submit: a URL as is, a bare
// host with http or https as bpAddress gives it, anything else a search.
func artBrowserNavigate(text string) string {
	t := strings.TrimSpace(text)
	switch {
	case t == "":
		return ""
	case strings.Contains(t, "://") || strings.HasPrefix(t, "about:"):
		return t
	case strings.HasPrefix(t, "localhost") || strings.HasPrefix(t, "127.0.0.1"):
		return "http://" + t
	case !strings.Contains(t, " ") && (strings.Contains(t, ".") || artHostPortRe.MatchString(t)):
		return bpAddress(t)
	}
	return "https://www.google.com/search?q=" + strings.ReplaceAll(t, " ", "+")
}

// artHostPortRe is a single-label host with a port (nas:5000).
var artHostPortRe = regexp.MustCompile(`^[\w-]+:\d+(/|$)`)

var artAnsiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

func (a *App) artBrowserTab(c *ui.Context, p *theme.Palette, s *artState, visible bool) {
	if !visible {
		return
	}
	if a.bpBrowserTab(c, p, s) { // bp_view.go: tabs, environments, inspect, PiP
		return
	}
	st := &s.brw
	a.artBrowserFollow(s)
	ui.Column(c.Key("art-brw")).Grow(1).FillWidth().MinHeight(0).Background(p.Background).Children(func() {
		a.artBrowserTabs(c, p, s)
		a.artBrowserBar(c, p, s)
		ui.Column(c.Key("art-brw-body")).Grow(1).FillWidth().MinHeight(0).Clip().Children(func() {
			if st.url != "" {
				a.artBrowserPage(c, p, s)
				return
			}
			if st.picking {
				a.artBrowserPicker(c, p, s)
				return
			}
			switch artPreviewStatus(s) {
			case "error":
				a.artBrowserError(c, p, s)
			case "installing", "starting":
				a.artBrowserBooting(c, p, s)
			default:
				a.artBrowserIdle(c, p, s)
			}
		})
	})
}

// artBrowserPage is the page view's slot (the browser area's).
func (a *App) artBrowserPage(c *ui.Context, p *theme.Palette, s *artState) {
	ui.Box(c).Grow(1).FillWidth().Background(p.Background)
}

// artBrowserTabs is the h-8 strip of browser tabs: one tab here.
func (a *App) artBrowserTabs(c *ui.Context, p *theme.Palette, s *artState) {
	st := &s.brw
	title := i18n.T("artifactsUi.newTab", "New tab")
	if st.url != "" {
		title = st.url
	}
	ui.Row(c).FillWidth().Height(26).Shrink(0).Padding(0, 4.875).Gap(1.625).AlignItems(ui.Center).
		Background(p.Muted.Alpha(0.2)).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
		ui.Row(c.Key("brw-tab")).Height(19.5).MaxWidth(160).Shrink(1).MinWidth(0).Padding(0, 3.25, 0, 8.125).Gap(4.875).
			AlignItems(ui.Center).Radius(radiusMd).Background(p.Background).Border(1, p.Border).Children(func() {
			ui.Icon(c, artXIGlobe).Size(9.75, 9.75).Shrink(0).TextColor(p.Foreground.Alpha(0.7))
			ui.Text(c, title).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			x := ui.ButtonBase(c.Key("brw-tab-x")).Size(13, 13).Shrink(0).Radius(3.25).Justify(ui.Center).AlignItems(ui.Center).
				Label(i18n.T("artifactsUi.closeTab", "Close tab"))
			if x.Hovered() {
				x.Background(p.Muted)
			}
			if x.Clicked() {
				st.url, st.address = "", ""
			}
			x.Children(func() { ui.Icon(c, artXIX).Size(9.75, 9.75).TextColor(p.MutedForeground) })
		})
		plus := ui.ButtonBase(c.Key("brw-plus")).Size(19.5, 19.5).Shrink(0).Radius(radiusMd).Justify(ui.Center).AlignItems(ui.Center).
			Label(i18n.T("artifactsUi.newTab", "New tab"))
		if plus.Hovered() {
			plus.Background(p.Muted)
		}
		if plus.Clicked() {
			st.url, st.address = "", ""
		}
		plus.Children(func() { ui.Icon(c, artXIPlus).Size(11.375, 11.375).TextColor(p.MutedForeground) })
	})
}

// artBrowserIconBtn is a size="icon" h-7 w-7 ghost button.
func (a *App) artBrowserIconBtn(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, enabled bool) bool {
	b := ui.ButtonBase(c).Size(22.75, 22.75).Shrink(0).Radius(radiusMd).Justify(ui.Center).AlignItems(ui.Center).
		Label(label).Disabled(!enabled)
	if !enabled {
		b.Opacity(0.5)
	} else if b.Hovered() {
		b.Background(p.Muted)
	}
	b.Children(func() { ui.Icon(c, icon).Size(11.375, 11.375).TextColor(p.Foreground) })
	return enabled && b.Clicked()
}

// artBrowserBar is the control bar: server controls, navigation, the
// address bar and the page actions.
func (a *App) artBrowserBar(c *ui.Context, p *theme.Palette, s *artState) {
	st := &s.brw
	status := artPreviewStatus(s)
	hasPage := st.url != ""
	ui.Row(c.Key("brw-bar")).FillWidth().Shrink(0).Wrap().AlignItems(ui.Center).GapX(6.5).GapY(4.875).Padding(4.875, 6.5).
		Background(p.Muted.Alpha(0.3)).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(3.25).Children(func() {
			switch status {
			case "running":
				stop := ui.ButtonBase(c.Key("brw-stop")).Height(19.5).Padding(0, 4.875).Radius(radiusMd).AlignItems(ui.Center).
					Label(i18n.T("common.stop", "Stop"))
				if stop.Hovered() {
					stop.Background(p.Destructive.Alpha(0.1))
				}
				if stop.Clicked() {
					a.artBrowserStop(s)
				}
				stop.Children(func() {
					ui.Icon(c, artXISquare).Size(8.125, 8.125).Margin(0, 3.25, 0, 0).TextColor(p.Destructive)
					ui.Text(c, i18n.T("common.stop", "Stop")).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive).NoWrap()
				})
				if s.preview != nil && s.preview.ProjectType != "" {
					ui.Row(c).Padding(1.625, 4.875).Radius(radiusSm).Background(p.Muted).Children(func() {
						ui.Text(c, s.preview.ProjectType).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).NoWrap()
					})
				}
			case "installing", "starting":
				ui.Row(c).Padding(0, 6.5).Gap(3.25).AlignItems(ui.Center).Children(func() {
					if status == "installing" {
						ic := ui.Icon(c.Key("brw-inst"), artXIDownload).Size(9.75, 9.75).TextColor(p.MutedForeground)
						ic.Opacity(0.5 + 0.5*artPulse(ic))
						ui.Text(c, i18n.T("artifactsUi.installing", "Installing...")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).NoWrap()
					} else {
						ic := ui.Icon(c.Key("brw-spin"), artXILoader2).Size(9.75, 9.75).TextColor(p.MutedForeground)
						ic.TransformOrigin(0.5, 0.5).Rotate(spinDeg(ic, "spin", time.Second))
						ui.Text(c, i18n.T("artifactsUi.starting", "Starting...")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).NoWrap()
					}
				})
			default:
				run := ui.ButtonBase(c.Key("brw-run")).Height(19.5).Padding(0, 8.125).Radius(radiusXl).AlignItems(ui.Center).
					Label(i18n.T("artifactsUi.runDevServer", "Run dev server")).Disabled(s.wsID == "")
				if run.Hovered() {
					run.Background(p.Muted)
				}
				if run.Clicked() {
					a.artBrowserStart(s)
				}
				run.Children(func() {
					ui.Icon(c, artXIPlay).Size(9.75, 9.75).Margin(0, 3.25, 0, 0).TextColor(p.Foreground)
					ui.Text(c, i18n.T("artifactsUi.runDevServer", "Run dev server")).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.Foreground).NoWrap()
					if st.entry != "" {
						ui.Text(c, "·").FontSize(textXs).LineHeight(lhXs).Margin(0, 3.25).TextColor(p.MutedForeground)
						ui.Text(c, st.entry).FontSize(textXs).LineHeight(lhXs).MaxWidth(65).SingleLine().TextColor(p.MutedForeground)
					}
				})
			}
		})
		ui.Box(c).Size(1, 13).Shrink(0).Background(p.Border)
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(1.625).Children(func() {
			a.artBrowserIconBtn(c.Key("brw-back"), p, artXIArrowLeft, i18n.T("artifactsUi.goBack", "Go back"), false)
			a.artBrowserIconBtn(c.Key("brw-fwd"), p, artXIArrowRight, i18n.T("artifactsUi.goForward", "Go forward"), false)
			a.artBrowserIconBtn(c.Key("brw-reload"), p, artXIRefreshCw, i18n.T("common.refresh", "Refresh"), false)
			a.artBrowserIconBtn(c.Key("brw-inspect"), p, artXISquareDashedMousePointer, i18n.T("artifactsUi.inspectHint", "Select elements to edit with AI"), false)
			a.artBrowserIconBtn(c.Key("brw-cookies"), p, artXIKeyRound, i18n.T("artifactsUi.reuseBrowserLoginTitle", "Reuse a browser login (import cookies from Chrome, Edge, Brave…)"), false)
			a.artBrowserIconBtn(c.Key("brw-pip"), p, artXIPictureInPicture2, i18n.T("artifactsUi.openPip", "Picture in Picture — float this browser tab on top so you can watch it anywhere"), false)
		})
		ui.Row(c).Grow(1).MinWidth(130).AlignItems(ui.Center).Gap(1.625).Children(func() {
			ui.Box(c).Grow(1).MinWidth(0).Height(19.5).Children(func() {
				in := ui.TextInputBase(c.Key("brw-addr"), &st.address).Fill().Padding(0, 6.5, 0, 22.75).
					FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).Radius(radiusMd).
					Background(p.Muted.Alpha(0.5)).Border(1, ui.Color{}).
					Placeholder(i18n.T("artifactsUi.addressPlaceholder", "Search or enter a URL")).PlaceholderColor(p.MutedForeground.Alpha(0.5))
				if in.Focused() {
					in.Border(1, p.Border)
				}
				if in.Submitted() {
					st.url = artBrowserNavigate(st.address)
					st.address = st.url
				}
				ui.Icon(c, artXIGlobe).Size(9.75, 9.75).Absolute().Left(6.5).Top(4.875).IgnoreInput(true).TextColor(p.MutedForeground)
			})
			a.artBrowserIconBtn(c.Key("brw-max"), p, artXIMaximize2, i18n.T("artifactsUi.maximize", "Maximize"), true)
			a.artBrowserIconBtn(c.Key("brw-clip"), p, artXIPaperclip, i18n.T("references.scratch.addPage", "Add page"), hasPage)
			a.artBrowserIconBtn(c.Key("brw-ext"), p, artXIExternalLink, i18n.T("artifactsUi.openInBrowser", "Open in Browser"), hasPage)
		})
	})
}

// artPulse is animate-pulse's opacity curve, 0..1.
func artPulse(e ui.Element) float32 {
	v := e.Loop("pulse", 2*time.Second, ui.Linear)
	if v < 0.5 {
		return 1 - v*2
	}
	return (v - 0.5) * 2
}

// artBrowserOutline is a size="sm" outline button.
func (a *App) artBrowserOutline(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, h float32) ui.Element {
	b := ui.ButtonBase(c).Height(h).Padding(0, 8.45).Radius(radiusXl).Border(1, p.Border).
		Background(p.Background).AlignItems(ui.Center).Justify(ui.Center).Label(label)
	if b.Hovered() {
		b.Background(p.Muted)
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(9.75, 9.75).Margin(0, 3.25, 0, 0).TextColor(p.Foreground)
		ui.Text(c, label).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(p.Foreground).NoWrap()
	})
	return b
}

// artBrowserIdle is "Ready to browse".
func (a *App) artBrowserIdle(c *ui.Context, p *theme.Palette, s *artState) {
	ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Background(p.Background).Children(func() {
		ui.Row(c).Size(65, 65).Radius(16.25).Gradient(p.Muted.Alpha(0.8), p.Muted.Alpha(0.4), 135).
			Border(1, p.Border.Alpha(0.5)).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05)).
			Margin(0, 0, 13, 0).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(c, artXIGlobe).Size(26, 26).Opacity(0.4).TextColor(p.MutedForeground)
		})
		ui.Text(c, i18n.T("artifactsUi.readyToBrowse", "Ready to browse")).FontSize(textSm).LineHeight(lhSm).FontWeight(500).
			TextColor(p.MutedForeground).Margin(0, 0, 3.25, 0)
		ui.Text(c, i18n.T("artifactsUi.readyToBrowseHint", "Type a URL in the address bar to browse, or run this project's dev server")).
			FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground.Alpha(0.6)).MaxWidth(260).TextAlign(ui.Center).Margin(0, 0, 13, 0)
		b := a.artBrowserOutline(c.Key("brw-idle-run"), p, artXIPlay, i18n.T("artifactsUi.runDevServer", "Run dev server"), 26)
		b.Disabled(s.wsID == "")
		if b.Clicked() {
			a.artBrowserStart(s)
		}
	})
}

// artBrowserBooting is the installing / starting log.
func (a *App) artBrowserBooting(c *ui.Context, p *theme.Palette, s *artState) {
	installing := artPreviewStatus(s) == "installing"
	log := ""
	if s.preview != nil {
		log = strings.TrimSpace(artAnsiRe.ReplaceAllString(s.preview.LogOutput, ""))
	}
	if log == "" {
		log = i18n.T("artifactsUi.initializing", "Initializing...")
		if installing {
			log = i18n.T("artifactsUi.preparingInstall", "Preparing to install...")
		}
	}
	ui.Row(c).FillWidth().Shrink(0).Gap(6.5).Padding(6.5, 9.75).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
		if installing {
			ic := ui.Icon(c.Key("boot-inst"), artXIDownload).Size(13, 13).TextColor(p.Primary)
			ic.Opacity(0.5 + 0.5*artPulse(ic))
			ui.Text(c, i18n.T("artifactsUi.installingDeps", "Installing dependencies...")).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(p.Foreground)
		} else {
			ic := ui.Icon(c.Key("boot-spin"), artXILoader2).Size(13, 13).TextColor(p.Primary)
			ic.TransformOrigin(0.5, 0.5).Rotate(spinDeg(ic, "spin", time.Second))
			ui.Text(c, i18n.T("artifactsUi.startingServer", "Starting server...")).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(p.Foreground)
		}
	})
	ui.Scroll(c.Key("boot-log")).Grow(1).FillWidth().MinHeight(0).Background(p.Muted.Alpha(0.3)).Children(func() {
		ui.Text(c, log).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).FillWidth().Padding(9.75).Selectable()
	})
}

// artBrowserError is the failed-start view.
func (a *App) artBrowserError(c *ui.Context, p *theme.Palette, s *artState) {
	lastErr, log := "", ""
	if s.preview != nil {
		lastErr = s.preview.LastError
		log = strings.TrimSpace(artAnsiRe.ReplaceAllString(s.preview.LogOutput, ""))
	}
	body := log
	if body == "" {
		body = lastErr
	}
	if body == "" {
		body = i18n.T("artifactsUi.noErrorOutput", "No error output was captured.")
	}
	sub := lastErr
	if sub == "" {
		sub = i18n.T("artifactsUi.unknownError", "An unknown error occurred")
	}
	ui.Row(c).FillWidth().Shrink(0).Gap(6.5).Padding(8.125, 9.75).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
		ui.Icon(c, artXIAlertCircle).Size(13, 13).Shrink(0).Margin(1.625, 0, 0, 0).TextColor(p.Destructive)
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, i18n.T("artifactsUi.previewStartFailed", "Failed to start preview server")).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(p.Destructive)
			ui.Text(c, sub).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).SingleLine()
		})
		ui.Row(c).Shrink(0).Gap(4.875).AlignItems(ui.Center).Children(func() {
			if a.artBrowserSmall(c.Key("err-retry"), p, artXIRefreshCw, i18n.T("artifactsUi.retry", "Retry")).Clicked() {
				a.artBrowserStart(s)
			}
			if log != "" || lastErr != "" {
				fix := a.artBrowserSmall(c.Key("err-fix"), p, artXIWand2, i18n.T("artifactsUi.fixWithAI", "Fix with AI"))
				fix.Description(i18n.T("artifactsUi.sendErrorToAI", "Send the error to the AI to diagnose and fix"))
				if fix.Clicked() {
					a.artBrowserFixWithAI(s, body)
				}
			}
		})
	})
	ui.Scroll(c.Key("err-log")).Grow(1).FillWidth().MinHeight(0).Background(p.Muted.Alpha(0.3)).Children(func() {
		ui.Text(c, body).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive.Alpha(0.9)).FillWidth().Padding(9.75).Selectable()
	})
}

// artBrowserSmall is a size="sm" h-7 outline button with an icon.
func (a *App) artBrowserSmall(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase(c).Height(22.75).Padding(0, 8.45).Radius(radiusXl).Border(1, p.Border).
		Background(p.Background).AlignItems(ui.Center).Label(label)
	if b.Hovered() {
		b.Background(p.Muted)
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(9.75, 9.75).Margin(0, 3.25, 0, 0).TextColor(p.Foreground)
		ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.Foreground).NoWrap()
	})
	return b
}

// artBrowserFixHook lets the composer take "Fix with AI" (the TSX fills
// the chat input with the error). Nil leaves the button inert.
var artBrowserFixHook func(a *App, text string)

func (a *App) artBrowserFixWithAI(s *artState, log string) {
	if artBrowserFixHook == nil {
		return
	}
	if len(log) > 4000 {
		log = log[len(log)-4000:]
	}
	artBrowserFixHook(a, "The preview server failed to start. Please diagnose and fix it.\n\n```\n"+log+"\n```")
}

// artBrowserPicker is the entry picker (the TSX's popover, inline here).
func (a *App) artBrowserPicker(c *ui.Context, p *theme.Palette, s *artState) {
	a.w2BrowserPicker(c, p, s) // w2_browser_picker.go: the searchable Command list
}
