package app

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// WhisperSettings.tsx: the Speech card (enable checkbox), and while
// enabled the Model Selection card (model + language Selects) and the
// Available Models card, whose rows download, show progress and delete
// the local Whisper models. GET /api/whisper/models is polled every 1s.

func init() {
	settingsPages["whisper"] = (*App).settingsWhisper
	settingsDefaults["whisper.model"] = "base"
	settingsDefaults["whisper.language"] = "auto"
}

type whisperModel struct {
	id, name, size, desc string
	recommended          bool
}

// whisperModels is WHISPER_MODELS.
var whisperModels = []whisperModel{
	{"large-v3-turbo", "Large V3 Turbo", "1.6 GB", "Fast and accurate, best choice", true},
	{"tiny", "Tiny", "75 MB", "Fastest, lowest accuracy", false},
	{"tiny.en", "Tiny (English)", "75 MB", "English only, fastest", false},
	{"base", "Base", "142 MB", "Good balance for daily use", false},
	{"base.en", "Base (English)", "142 MB", "English only, balanced", false},
	{"small", "Small", "466 MB", "Good for most users", false},
	{"small.en", "Small (English)", "466 MB", "English only, good accuracy", false},
	{"medium", "Medium", "1.5 GB", "High accuracy", false},
	{"medium.en", "Medium (English)", "1.5 GB", "English only, high accuracy", false},
	{"large-v3", "Large V3", "3.1 GB", "Best accuracy, slowest", false},
}

// whisperLanguages is WHISPER_LANGUAGES.
var whisperLanguages = []selOpt{
	{"auto", "Auto Detect"}, {"en", "English"}, {"zh", "中文"}, {"ja", "日本語"}, {"ko", "한국어"},
	{"de", "Deutsch"}, {"fr", "Français"}, {"es", "Español"}, {"pt", "Português"}, {"ru", "Русский"},
	{"it", "Italiano"}, {"nl", "Nederlands"}, {"pl", "Polski"}, {"tr", "Türkçe"}, {"ar", "العربية"},
	{"hi", "हिन्दी"}, {"vi", "Tiếng Việt"}, {"th", "ไทย"},
}

type whisperStatus struct {
	downloaded, downloading bool
	progress, speed, eta    float64
	err                     string
}

type whisperState struct {
	poll     g5Poller
	statuses map[string]whisperStatus
}

func (a *App) settingsWhisper(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[whisperState](s, "whisper")
	T := i18n.T
	client := a.client
	st.poll.poll(a, time.Second, func() func() {
		m, err := client.WhisperModels(a.ctx)
		if err != nil {
			return nil
		}
		return func() {
			next := map[string]whisperStatus{}
			for _, w := range whisperModels {
				d, downloading := m.DownloadingModels[w.id]
				ws := whisperStatus{downloading: downloading, progress: d.Progress, speed: d.Speed, eta: d.ETA}
				for _, id := range m.DownloadedModels {
					ws.downloaded = ws.downloaded || id == w.id
				}
				next[w.id] = ws
			}
			st.statuses = next
		}
	})
	var downloaded []whisperModel
	for _, w := range whisperModels {
		if st.statuses[w.id].downloaded {
			downloaded = append(downloaded, w)
		}
	}
	model := s.str("whisper.model")
	if model == "" {
		model = "base"
	}
	ui.Column(c).Gap(19.5).Children(func() {
		sCard(c.Key("whisper"), p, func() {
			sH3(c, p, T("settings.whisper.title", "Speech"), 6.5)
			sDesc(c, p, T("settings.whisper.description", ""), 13)
			s.checkbox(c, p, "whisper.enabled", T("settings.whisper.enableWhisper", "Enable Speech Input"), false)
			sHint(c, p, T("settings.whisper.enableWhisperDesc", ""), 3.25)
		})
		if !s.on("whisper.enabled") {
			return
		}
		sCard(c.Key("whisper-model"), p, func() {
			sH3(c, p, T("settings.whisper.modelSelection", "Model Selection"), 13)
			sStack(c, 13, func() {
				ui.Column(c).Children(func() {
					sLabel(c, p, T("settings.whisper.selectedModel", "Selected Model")).Margin(0, 0, 6.5, 0)
					var opts []selOpt
					cur := ""
					for _, w := range downloaded {
						label := w.name + " (" + w.size + ")"
						if w.recommended {
							label += " · Recommended"
						}
						opts = append(opts, selOpt{w.id, label})
						if w.id == model {
							cur = model
						}
					}
					// disabled={downloadedModels.length === 0}: opacity-50,
					// and the trigger cannot open.
					box := ui.Column(c)
					if len(downloaded) == 0 {
						box.Opacity(0.5).IgnoreInput(true)
					}
					box.Children(func() {
						if v, ok := s.sSelect(c, p, "whisper-model", cur, opts); ok {
							s.set("whisper.model", v)
						}
					})
					if len(downloaded) == 0 {
						ui.Text(c, T("settings.whisper.downloadModelFirst", "")).FontSize(textXs).LineHeight(lhXs).
							TextColor(g5Amber600).Margin(6.5, 0, 0, 0)
					}
				})
				ui.Column(c).Children(func() {
					sLabel(c, p, T("settings.whisper.language", "Language")).Margin(0, 0, 6.5, 0)
					lang := s.str("whisper.language")
					if lang == "" {
						lang = "auto"
					}
					if v, ok := s.sSelect(c, p, "whisper-language", lang, whisperLanguages); ok {
						s.set("whisper.language", v)
					}
					sDesc(c, p, T("settings.whisper.languageDesc", ""), 0).Margin(3.25, 0, 0, 0)
				})
			})
		})
		sCard(c.Key("whisper-models"), p, func() {
			sH3(c, p, T("settings.whisper.availableModels", "Available Models"), 6.5)
			sDesc(c, p, T("settings.whisper.availableModelsDesc", ""), 13)
			if !st.poll.done {
				ui.Row(c).Justify(ui.Center).AlignItems(ui.Center).Padding(26, 0).Children(func() {
					g5Spinner(c, 19.5, g5Gray400)
				})
				return
			}
			sStack(c, 9.75, func() {
				for _, w := range whisperModels {
					a.whisperRow(c.Key(w.id), p, st, w, model)
				}
			})
		})
	})
}

func (a *App) whisperRow(c *ui.Context, p *theme.Palette, st *whisperState, w whisperModel, selected string) {
	T := i18n.T
	ws := st.statuses[w.id]
	bg := g5Gray50
	if p.Dark {
		bg = g5Gray800.Alpha(0.5)
	}
	ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(9.75).Radius(swCardRadius).Background(bg).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
				ui.Text(c, w.name).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
				ui.Text(c, "("+w.size+")").FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
				if w.recommended {
					whisperBadge(c, p)
				}
				if ws.downloaded {
					ui.Icon(c, siWhisperCheck).Size(13, 13).TextColor(g5Green500)
				}
			})
			sDesc(c, p, w.desc, 0).Margin(1.625, 0, 0, 0)
			if ws.downloading {
				ui.Column(c).Margin(6.5, 0, 0, 0).Children(func() {
					g5Progress(c, p, 4.875, float32(ws.progress), false)
					ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Margin(3.25, 0, 0, 0).Children(func() {
						xs := func(s string, col ui.Color) {
							ui.Text(c, s).FontSize(textXs).LineHeight(lhXs).TextColor(col)
						}
						xs(fmt.Sprintf("%d%%", int(math.Round(ws.progress))), p.MutedForeground)
						ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
							if ws.speed != 0 {
								xs(whisperBytes(ws.speed)+"/s", p.MutedForeground)
								xs("•", g5Gray400)
								xs(whisperETA(ws.eta)+" "+T("settings.whisper.remaining", "remaining"), p.MutedForeground)
							} else {
								xs(T("settings.whisper.calculating", "Calculating..."), p.MutedForeground)
							}
						})
					})
				})
			}
			if ws.err != "" {
				ui.Row(c).Gap(3.25).AlignItems(ui.Center).Margin(3.25, 0, 0, 0).Children(func() {
					ui.Icon(c, siWhisperCircleAlert).Size(9.75, 9.75).TextColor(g5Red500)
					ui.Text(c, ws.err).FontSize(textXs).LineHeight(lhXs).TextColor(g5Red500)
				})
			}
		})
		ui.Row(c).Gap(6.5).AlignItems(ui.Center).Margin(0, 0, 0, 13).Children(func() {
			switch {
			case ws.downloaded:
				// variant="ghost" size="sm" text-muted-foreground
				// hover:text-destructive
				b := ui.ButtonBase(c.Key("delete")).Height(26).Padding(0, 8.45).Radius(swCardRadius).AlignItems(ui.Center).
					Label(T("common.delete", "Delete"))
				fg := p.MutedForeground
				if b.Hovered() {
					fg = p.Destructive
					b.Background(p.Muted.Alpha(0.5))
				}
				fg = fadeColor(b, g5BtnFgKey{}, fg, hoverDuration)
				b.Transition(colorFade(hoverDuration)).Children(func() {
					ui.Icon(c, siWhisperTrash2).Size(13, 13).TextColor(fg)
				})
				if b.Clicked() {
					a.g5Confirm(T("settings.whisper.deleteConfirm", "Are you sure you want to delete this model?"), func() {
						a.whisperDelete(st, w.id, selected)
					})
				}
			case ws.downloading:
				g5Button(c.Key("busy"), p, g5Btn{v: g5Ghost, sm: true, icon: siWhisperLoaderCircle, spin: true, disabled: true}, "")
			default:
				if g5Button(c.Key("download"), p, g5Btn{v: g5Outline, sm: true, icon: siWhisperDownload, iconGap: 3.25},
					T("settings.whisper.download", "Download")).Clicked() {
					a.whisperDownload(st, w.id)
				}
			}
		})
	})
}

// whisperBadge is the px-1.5 py-0.5 text-[10px] font-medium bg-primary/10
// text-primary rounded "Recommended" badge.
func whisperBadge(c *ui.Context, p *theme.Palette) {
	ui.Box(c).Padding(1.625, 4.875).Radius(3.25).Background(p.Primary.Alpha(0.1)).Children(func() {
		ui.Text(c, "Recommended").FontSize(10).FontWeight(500).LineHeight(1.5).TextColor(p.Primary)
	})
}

func (a *App) whisperDownload(st *whisperState, id string) {
	ws := st.statuses[id]
	ws.downloading, ws.progress, ws.err = true, 0, ""
	whisperPut(st, id, ws)
	client := a.client
	go func() {
		err := client.WhisperDownloadModel(a.ctx, id)
		if err == nil {
			return
		}
		a.update(func() {
			ws := st.statuses[id]
			ws.downloading, ws.err = false, err.Error()
			whisperPut(st, id, ws)
		})
	}()
}

func (a *App) whisperDelete(st *whisperState, id, selected string) {
	client := a.client
	go func() {
		if client.WhisperDeleteModel(a.ctx, id) != nil {
			return
		}
		a.update(func() {
			if selected == id {
				next := "base"
				for _, w := range whisperModels {
					if st.statuses[w.id].downloaded && w.id != id {
						next = w.id
						break
					}
				}
				a.sw.set("whisper.model", next)
			}
			whisperPut(st, id, whisperStatus{})
		})
	}()
}

func whisperPut(st *whisperState, id string, ws whisperStatus) {
	if st.statuses == nil {
		st.statuses = map[string]whisperStatus{}
	}
	st.statuses[id] = ws
}

// whisperBytes is formatBytes.
func whisperBytes(b float64) string {
	if b == 0 {
		return "0 B"
	}
	sizes := []string{"B", "KB", "MB", "GB"}
	i := int(math.Floor(math.Log(b) / math.Log(1024)))
	i = max(0, min(i, len(sizes)-1))
	return fmt.Sprintf("%.1f %s", b/math.Pow(1024, float64(i)), sizes[i])
}

// whisperETA is formatEta.
func whisperETA(sec float64) string {
	switch {
	case sec <= 0 || math.IsInf(sec, 0) || math.IsNaN(sec):
		return "--"
	case sec < 60:
		return fmt.Sprintf("%ds", int(math.Round(sec)))
	case sec < 3600:
		return fmt.Sprintf("%dm %ds", int(sec/60), int(math.Round(math.Mod(sec, 60))))
	}
	return fmt.Sprintf("%dh %dm", int(sec/3600), int(math.Round(math.Mod(sec, 3600)/60)))
}
