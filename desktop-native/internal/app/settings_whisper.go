package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// WhisperSettings.tsx as grouped rows: the enable switch and, while on,
// the model and language, then the Available Models group, whose rows
// download, show progress and delete the local Whisper models.
// GET /api/whisper/models is polled every 1s.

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
	// pending are the Downloads clicked whose POST has not come back: a
	// poll from before it must not put the row back to Download (or an
	// old failure).
	pending map[string]bool
	// The cloud provider's Test connection: running, and what it answered.
	testBusy bool
	testOK   bool
	testMsg  string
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
				switch {
				case st.pending[w.id]:
					ws = st.statuses[w.id]
				case !ws.downloading && !ws.downloaded:
					// A download that failed in the background shows why,
					// instead of the row quietly going back to Download.
					ws.err = m.FailedModels[w.id]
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
	sgStack(c, func() {
		sGroup(c.Key("whisper"), p, T("settings.groups.recognition", "Speech Input"), func() {
			s.toggleRow(c, p, "settings-whisper-enabled", "whisper.enabled", T("settings.whisper.enableWhisper", "Enable Speech Input"),
				T("settings.whisper.enableWhisperDesc", ""), false)
			if !s.on("whisper.enabled") {
				return
			}
			// settings_speechprov.go: on-device Whisper or a cloud provider.
			provider := s.str("whisper.provider")
			if !speechCloudProvider(provider) {
				provider = "local"
			}
			a2Mark(c, p, "settings-whisper-provider", sRowOf(c.Key("provider"), p, sRowSpec{
				title: T("settings.speechProviders.provider", "Provider"),
				control: func() {
					if v, ok := s.rowSelect(c, p, "whisper-provider", provider, speechProviderOpts(selOpt{"local", T("settings.speechProviders.whisperLocal", "On-device Whisper")})); ok {
						s.set("whisper.provider", v)
					}
				}}))
			if sp, ok := speechProviderByID(provider); ok {
				s.speechKeyRows(c, p, sp, "settings-whisper-key")
				if s.speechKeyReady(sp.id) {
					a.speechInputTestRow(c, p, st, sp)
				}
			} else {
				s.whisperModelRow(c, p, downloaded, model)
			}
			lang := s.str("whisper.language")
			if lang == "" {
				lang = "auto"
			}
			a2Mark(c, p, "settings-whisper-language", sRowOf(c.Key("language"), p, sRowSpec{
				title: T("settings.whisper.language", "Recognition Language"), reset: s.resetFor("whisper.language"),
				control: func() {
					if v, ok := s.rowSelect(c, p, "whisper-language", lang, whisperLanguages); ok {
						s.set("whisper.language", v)
					}
				}}))
		})
		if !s.on("whisper.enabled") {
			return
		}
		if sp, ok := speechProviderByID(s.str("whisper.provider")); ok {
			if sp.sttModel != "" || sp.id == "dashscope" {
				s.speechAdvanced(c, p, "whisper", sp, false)
			}
			return
		}
		sGroup(c.Key("whisper-models"), p, T("settings.whisper.availableModels", "Available Models"), func() {
			if !st.poll.done {
				ui.Row(c).Justify(ui.Center).AlignItems(ui.Center).Padding(sgEmptyPadY, 0).Children(func() {
					g5Spinner(c, 19.5, g5Gray400)
				})
				return
			}
			for _, w := range whisperModels {
				a.whisperRow(c.Key(w.id), p, st, w, model)
			}
		})
	})
}

// whisperModelRow is the Active Model row: the downloaded models to pick
// from (disabled until one is downloaded).
func (s *settingsWindow) whisperModelRow(c *ui.Context, p *theme.Palette, downloaded []whisperModel, model string) {
	T := i18n.T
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
	desc := ""
	if len(downloaded) == 0 {
		desc = T("settings.whisper.downloadModelFirst", "")
	}
	a2Mark(c, p, "settings-whisper-model", sRowOf(c.Key("model"), p, sRowSpec{
		title: T("settings.whisper.selectedModel", "Active Model"), desc: desc, reset: s.resetFor("whisper.model"),
		control: func() {
			// disabled={downloadedModels.length === 0}: opacity-50,
			// and the trigger cannot open.
			box := ui.Column(c).MinWidth(200)
			if len(downloaded) == 0 {
				box.Opacity(0.5).IgnoreInput(true)
			}
			box.Children(func() {
				if v, ok := s.sSelect(c, p, "whisper-model", cur, opts); ok {
					s.set("whisper.model", v)
				}
			})
		}}))
}

// whisperRow is one model's row: its name, size and badges, the line
// under it, its action on the right, and the download's progress below.
func (a *App) whisperRow(c *ui.Context, p *theme.Palette, st *whisperState, w whisperModel, selected string) {
	T := i18n.T
	ws := st.statuses[w.id]
	sRowOf(c, p, sRowSpec{
		title: w.name, desc: w.desc,
		badge: func() {
			ui.Text(c, w.size).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
			if w.recommended {
				whisperBadge(c, p)
			}
			if ws.downloaded {
				ui.Icon(c, siWhisperCheck).Size(13, 13).TextColor(g5Green500)
			}
		},
		control: func() {
			switch {
			case ws.downloaded:
				// variant="ghost" icon-only, text-muted-foreground
				// hover:text-destructive
				label := T("common.delete", "Delete")
				b := ui.ButtonBase(c.Key("delete")).Size(26, 26).Radius(radiusMd).Justify(ui.Center).AlignItems(ui.Center).
					Label(label).Tooltip(label)
				fg := p.MutedForeground
				if b.Hovered() {
					fg = p.Destructive
					b.Background(rowHover(p))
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
		},
		below: func() {
			if ws.downloading {
				ui.Column(c).Children(func() {
					g5Progress(c, p, 4.875, float32(ws.progress), false)
					ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Margin(sgTextY, 0, 0, 0).Children(func() {
						xs := func(s string, col ui.Color) {
							ui.Text(c, s).FontSize(textXs).LineHeight(lhXs).TextColor(col)
						}
						xs(fmt.Sprintf("%d%%", int(math.Round(ws.progress))), p.MutedForeground)
						ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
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
				ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, siWhisperCircleAlert).Size(9.75, 9.75).TextColor(g5Red500)
					ui.Text(c, T("settings.whisper.downloadFailed", "Download failed")+": "+ws.err).FontSize(textXs).LineHeight(lhXs).TextColor(g5Red500)
				})
			}
		},
	})
}

// whisperBadge is the px-1.5 py-0.5 text-[10px] font-medium bg-primary/10
// text-primary rounded "Recommended" badge.
func whisperBadge(c *ui.Context, p *theme.Palette) {
	ui.Box(c).Padding(sgChipPadY, sgChipPadX).Radius(3.25).Background(p.Primary.Alpha(0.1)).Children(func() {
		ui.Text(c, "Recommended").FontSize(10).FontWeight(500).LineHeight(1.5).TextColor(p.Primary)
	})
}

func (a *App) whisperDownload(st *whisperState, id string) {
	ws := st.statuses[id]
	ws.downloading, ws.progress, ws.err = true, 0, ""
	whisperPut(st, id, ws)
	if st.pending == nil {
		st.pending = map[string]bool{}
	}
	st.pending[id] = true
	client := a.client
	go func() {
		err := client.WhisperDownloadModel(a.ctx, id)
		a.update(func() {
			delete(st.pending, id)
			if err == nil {
				return
			}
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

// speechInputTestRow sends half a second of silence through the cloud
// provider with the keys as typed (POST /api/speech/test) and shows what
// it answered: a key that only fails at the first dictation is found here
// (Discord: Kong).
func (a *App) speechInputTestRow(c *ui.Context, p *theme.Palette, st *whisperState, sp speechProvider) {
	T := i18n.T
	s := &a.sw
	a2Mark(c, p, "settings-whisper-test", sRowOf(c.Key("speech-test"), p, sRowSpec{
		title: T("settings.speechProviders.testConnection", "Test Connection"),
		control: func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				switch {
				case st.testBusy:
				case st.testOK:
					ui.Text(c, T("settings.speechProviders.connected", "Connected")).FontSize(12).TextColor(chEmerald)
				case st.testMsg != "":
					ui.Column(c).MaxWidth(320).Children(func() {
						ui.Text(c, st.testMsg).FontSize(12).TextColor(p.Destructive)
					})
				}
				if g5Button(c.Key("test"), p, g5Btn{v: g5Outline, sm: true, spin: st.testBusy}, T("settings.readAloud.test", "Test")).Clicked() && !st.testBusy {
					client := a.client
					if client == nil {
						return
					}
					prefix := "speechProviders." + sp.id + "."
					config := map[string]any{}
					for _, k := range []string{"apiKey", "appId", "region", "sttModel"} {
						if v := strings.TrimSpace(s.str(prefix + k)); v != "" {
							config[k] = v
						}
					}
					st.testBusy, st.testOK, st.testMsg = true, false, ""
					go func() {
						ok, msg, err := client.SpeechTest(a.ctx, sp.id, config)
						a.update(func() {
							st.testBusy, st.testOK, st.testMsg = false, ok, msg
							if err != nil {
								st.testMsg = err.Error()
							}
						})
					}()
				}
			})
		}}))
}
