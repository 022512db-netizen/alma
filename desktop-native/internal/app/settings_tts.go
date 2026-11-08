package app

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TTSSettings.tsx + ReadAloudSettings.tsx: the on-device voice (sherpa-
// onnx). Two auto-speak switches, and a row per voice that downloads
// (progress from the /api/tts/speech/events SSE stream), tests (split +
// synthesize + play, like lib/ttsPlayer.ts) and removes it.

func init() { settingsPages["tts"] = (*App).settingsTTS }

type ttsVoice struct{ lang, labelKey, label, sample string }

var ttsVoices = []ttsVoice{
	{"zh", "settings.readAloud.voiceChinese", "Chinese", "你好，这是一个语音测试。"},
	{"en", "settings.readAloud.voiceEnglish", "English", "Hello, this is a voice test."},
}

type ttsDownload struct {
	downloaded, total, bytesPerSec float64
	loading                        bool
}

type ttsState struct {
	poll      g5Poller
	status    *api.TTSModelStatus
	progress  map[string]ttsDownload
	requested map[string]bool
	removing  map[string]bool

	// The SSE subscription and the test player live while the page is
	// drawn: drawn is the last frame's unix nanos, and a watchdog ends
	// both once the page has been gone for a second (the unmount).
	drawn     atomic.Int64
	sseCancel context.CancelFunc

	mu       sync.Mutex
	playID   string
	playStat string // "", "loading", "playing"
	playGen  int
	player   *audio.Player
	z2dec    *z2TtsDec // the pipeline's queue (z2_tts.go)
}

// ttsPlayers holds each App's one lib/ttsPlayer.ts: the message Read
// aloud buttons and the voice Test buttons share it, so starting one stops
// the other, as do the page's unmount and a voice removal.
var ttsPlayers sync.Map // *App → *ttsState

func (a *App) ttsPlayer() *ttsState {
	v, _ := ttsPlayers.LoadOrStore(a, &ttsState{})
	return v.(*ttsState)
}

func (a *App) settingsTTS(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[ttsState](s, "tts")
	T := i18n.T
	st.drawn.Store(time.Now().UnixNano())
	if st.sseCancel == nil {
		a.ttsSubscribe(st)
	}
	// refreshStatus on mount; afterwards only on events and actions.
	if !st.poll.done {
		a.ttsRefresh(st)
	}
	lang := "en"
	if strings.HasPrefix(s.str("general.language"), "zh") {
		lang = "zh"
	}
	available := st.status == nil || st.status.Available

	ui.Column(c).Gap(19.5).Children(func() {
		ui.Column(c).Children(func() {
			sH3(c, p, "Text-to-Speech (TTS)", 0)
			ui.Text(c, "A private, on-device voice — used for reading replies aloud in the app and for voice replies in your messaging channels.").
				FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
		})
		sCard(c.Key("tts-card"), p, func() {
			// Card gap-6 plus space-y-4.
			sStack(c, 32.5, func() {
				ui.Column(c).Children(func() {
					ui.Text(c, T("settings.readAloud.title", "")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
					sDesc(c, p, T("settings.readAloud.desc", ""), 0)
				})
				if !available {
					ui.Text(c, T("settings.readAloud.notAvailable", "")).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive)
				}
				a.gc1TtsEngines(c, p) // gc1_tts_engines.go: the voice engine and reference voice
				for _, k := range []string{"autoReadReplies", "readNotifications"} {
					ui.Row(c.Key(k)).Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(13).Children(func() {
						ui.Column(c).Gap(1.625).Children(func() {
							ui.Text(c, T("settings.readAloud."+k, "")).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground)
							sDesc(c, p, T("settings.readAloud."+k+"Desc", ""), 0)
						})
						box := ui.Box(c)
						if !available {
							box.Opacity(0.5).IgnoreInput(true)
						}
						box.Children(func() {
							on := s.on("tts." + k)
							if sSwitch(c, p, T("settings.readAloud."+k, ""), on) {
								a2TTSSet(s, k, !on) // a2_settings.go: the whole tts object
								if !on {
									a.ttsEnsure(st, lang, false)
								}
							}
						})
					})
				}
				ui.Column(c).Gap(6.5).Padding(3.25, 0, 0, 0).Children(func() {
					sDesc(c, p, T("settings.readAloud.voices", "Voices"), 0)
					for _, v := range ttsVoices {
						installed := st.status != nil && ((v.lang == "zh" && st.status.Zh) || (v.lang == "en" && st.status.En))
						a.ttsVoiceRow(c.Key(v.lang), p, st, v, installed, available)
					}
				})
			})
		})
	})
}

func (a *App) ttsVoiceRow(c *ui.Context, p *theme.Palette, st *ttsState, v ttsVoice, installed, available bool) {
	T := i18n.T
	dl, hasDL := st.progress[v.lang]
	downloading := hasDL || st.requested[v.lang]
	testID := "tts-test-" + v.lang
	pl := a.ttsPlayer()
	pl.mu.Lock()
	testStatus := ""
	if pl.playID == testID {
		testStatus = pl.playStat
	}
	pl.mu.Unlock()
	percent := float32(0)
	if hasDL && dl.total > 0 {
		percent = float32(math.Min(100, math.Floor(dl.downloaded/dl.total*100)))
	}

	ui.Column(c).Padding(6.5, 9.75).Radius(swCardRadius).Border(1, p.Border.Alpha(0.5)).Children(func() {
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(9.75).Children(func() {
			ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
				ui.Text(c, T(v.labelKey, v.label)).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground)
				pill := ui.Row(c).Gap(3.25).AlignItems(ui.Center).Padding(1.625, 6.5).Radius(9.5)
				if installed {
					fg := g5Green600
					if p.Dark {
						fg = g5Green400
					}
					pill.Background(g5Green500.Alpha(0.15)).Children(func() {
						ui.Icon(c, siTtsCheck).Size(9.75, 9.75).TextColor(fg)
						ui.Text(c, T("settings.readAloud.installed", "Installed")).FontSize(11).LineHeight(15.7143 / 11).TextColor(fg)
					})
				} else {
					pill.Background(p.Muted).Children(func() {
						ui.Text(c, T("settings.readAloud.notInstalled", "Not installed")).FontSize(11).LineHeight(15.7143 / 11).TextColor(p.MutedForeground)
					})
				}
			})
			ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
				switch {
				case downloading:
					label := T("settings.readAloud.starting", "Starting…")
					if hasDL {
						if dl.loading {
							label = T("settings.readAloud.loading", "Loading…")
						} else {
							label = fmt.Sprintf("%d%%", int(percent))
						}
					}
					ui.Row(c).Gap(4.875).AlignItems(ui.Center).Children(func() {
						g5Spinner(c, 9.75, p.MutedForeground)
						ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
					})
				case installed:
					icon, spin := siTtsPlay, false
					switch testStatus {
					case "loading":
						icon, spin = siTtsLoaderCircle, true
					case "playing":
						icon = siTtsSquare
					}
					label := T("settings.readAloud.test", "Test")
					if testStatus != "" {
						label = T("common.stop", "Stop")
					}
					if g5Button(c.Key("test"), p, g5Btn{v: g5Outline, sm: true, icon: icon, spin: spin, iconSize: 9.75, iconGap: 3.25, disabled: !available}, label).Clicked() {
						a.ttsToggleSpeak(a.ttsPlayer(), testID, v.sample)
					}
					icon, spin = siTtsTrash2, false
					if st.removing[v.lang] {
						icon, spin = siTtsLoaderCircle, true
					}
					if g5Button(c.Key("remove"), p, g5Btn{v: g5DestructiveOutline, sm: true, icon: icon, spin: spin, iconSize: 9.75,
						disabled: st.removing[v.lang], title: T("settings.readAloud.removeVoice", "Remove this voice")}, "").Clicked() {
						a.ttsRemove(st, v.lang)
					}
				default:
					if g5Button(c.Key("download"), p, g5Btn{v: g5Outline, sm: true, icon: siTtsDownload, iconSize: 9.75, iconGap: 3.25, disabled: !available},
						T("settings.readAloud.download", "Download")).Clicked() {
						a.ttsEnsure(st, v.lang, true)
					}
				}
			})
		})
		if downloading {
			detail := T("settings.readAloud.starting", "Starting…")
			switch {
			case hasDL && dl.loading:
				detail = T("settings.readAloud.preparingVoice", "")
			case hasDL && dl.total > 0:
				detail = T("settings.readAloud.downloadOf", "{{downloaded}} of {{total}}", "downloaded", ttsMB(dl.downloaded), "total", ttsMB(dl.total))
				if sp := ttsSpeed(dl.bytesPerSec); sp != "" {
					detail += " · " + sp
				}
			}
			ui.Column(c).Gap(3.25).Margin(6.5, 0, 0, 0).Children(func() {
				pct := percent
				if hasDL && dl.loading {
					pct = 100
				}
				g5Progress(c, p, 4.875, pct, hasDL && dl.loading)
				ui.Text(c, detail).FontSize(11).LineHeight(15.7143 / 11).TextColor(p.MutedForeground)
			})
		}
	})
}

func (a *App) ttsRefresh(st *ttsState) {
	st.poll.kick()
	st.poll.poll(a, time.Hour, func() func() {
		s, err := a.client.TTSModelStatus(a.ctx)
		if err != nil {
			return nil
		}
		return func() { st.status = &s }
	})
}

// ttsEnsure downloads a voice. From a row it shows "Starting…" until the
// first progress event (requested); from a switch it is a silent prefetch.
func (a *App) ttsEnsure(st *ttsState, lang string, fromRow bool) {
	if fromRow {
		if st.requested == nil {
			st.requested = map[string]bool{}
		}
		st.requested[lang] = true
	}
	go func() {
		_ = a.client.TTSEnsureModel(a.ctx, lang)
		a.update(func() {
			if fromRow {
				delete(st.requested, lang)
			}
			a.ttsRefresh(st)
		})
	}()
}

func (a *App) ttsRemove(st *ttsState, lang string) {
	if st.removing == nil {
		st.removing = map[string]bool{}
	}
	st.removing[lang] = true
	a.ttsStop(a.ttsPlayer())
	go func() {
		_ = a.client.TTSDeleteModel(a.ctx, lang)
		a.update(func() {
			delete(st.removing, lang)
			a.ttsRefresh(st)
		})
	}()
}

// ttsSubscribe opens the events stream and the unmount watchdog.
func (a *App) ttsSubscribe(st *ttsState) {
	ctx, cancel := context.WithCancel(a.ctx)
	st.sseCancel = cancel
	go a2Reconnect(ctx, func() { // EventSource reconnects on a drop
		_ = a.client.TTSEvents(ctx, func(ev api.TTSEvent) {
			a.update(func() {
				if ev.Engine != "" { // gc1_tts_engines.go: an engine-* event
					a.gc1TtsSettingsEvent(ev)
					if ev.Type != "engine-progress" {
						// An engine installed/removed/failed changes which voices can read.
						a.ttsRefresh(st)
					}
					return
				}
				switch ev.Type {
				case "download-progress":
					if st.progress == nil {
						st.progress = map[string]ttsDownload{}
					}
					st.progress[ev.Lang] = ttsDownload{ev.Downloaded, ev.Total, ev.BytesPerSec, ev.Total > 0 && ev.Downloaded >= ev.Total}
				case "model-ready", "model-error", "model-cancelled":
					delete(st.progress, ev.Lang)
					a.ttsRefresh(st)
				}
			})
		})
	})
	go func() {
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for range t.C {
			if time.Since(time.Unix(0, st.drawn.Load())) > time.Second {
				a.update(func() {
					cancel()
					st.sseCancel = nil
					st.poll = g5Poller{}
					a.ttsStop(a.ttsPlayer())
				})
				return
			}
		}
	}()
}

func (a *App) ttsStop(st *ttsState) {
	st.mu.Lock()
	st.playGen++
	z2TtsFadeOut(st.player, st.z2dec)
	st.playID, st.playStat, st.player, st.z2dec = "", "", nil, nil
	st.mu.Unlock()
}

func ttsMB(b float64) string { return fmt.Sprintf("%.1f MB", b/(1024*1024)) }

func ttsSpeed(bps float64) string {
	switch {
	case bps <= 0:
		return ""
	case bps < 1024*1024:
		return fmt.Sprintf("%.0f KB/s", bps/1024)
	}
	return fmt.Sprintf("%.1f MB/s", bps/(1024*1024))
}
