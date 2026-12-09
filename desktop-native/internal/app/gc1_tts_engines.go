package app

// gc1: Read Aloud's voice engines (origin 887d6ad0 + bcb55889,
// ReadAloudSettings.tsx EngineSection / EngineRow / ReferenceVoice,
// speechEngines.ts, TtsDownloadNotifications.tsx handleEngine). On Apple
// Silicon the server offers CosyVoice 2/3 (and Qwen3-TTS where the older
// local-voice setup left it) besides sherpa-onnx ("Standard"); a CosyVoice
// engine can clone a reference clip the user picks.

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// gc1EngineNames is speechEngines.ts' NAMES.
var gc1EngineNames = map[string]string{
	"cosyvoice2": "CosyVoice 2",
	"cosyvoice3": "CosyVoice 3",
	"qwen3":      "Qwen3-TTS",
}

// gc1EngineLabel is engineLabel(id).
func gc1EngineLabel(id string) string {
	if id == "sherpa" {
		return i18n.T("settings.readAloud.engineStandard", "Standard")
	}
	if n, ok := gc1EngineNames[id]; ok {
		return n
	}
	return id
}

// gc1EngineSample is ENGINE_SAMPLE.
const gc1EngineSample = "你好，我来为你朗读回复。今天的天气不错，适合出去走走。"

// gc1RefExtensions is REFERENCE_ACCEPT's file types.
var gc1RefExtensions = []string{"wav", "mp3", "flac", "ogg"}

// gc1TtsState is the page's engine state: useSWR(['tts-speech-engines'])
// plus EngineRow's busy and ReferenceVoice's local state.
type gc1TtsState struct {
	engines *api.TTSEngines
	poll    g5Poller
	drawn   time.Time // last frame drawn: a gap is an unmount, the next draw a mount
	busy    map[string]bool
	// errs is each engine's last failure (an engine-error event, or a
	// request that failed), shown under its row: the download toast is
	// the main window's, behind Settings.
	errs map[string]string

	uploading bool
	refErr    string
	text      string // the transcript field
	textSaved string // the savedText it was last synced from
	textInit  bool
	focused   bool
}

func (a *App) gc1Tts() *gc1TtsState { return pageState[gc1TtsState](&a.sw, "gc1-tts") }

// gc1EngineChoices is EngineSection's choices: the engines that can be
// installed, are installed, or are the chosen one, then sherpa.
func gc1EngineChoices(engine string, engines []api.TTSEngineInfo) []string {
	var out []string
	for _, e := range engines {
		if e.Installable || e.Installed || e.ID == engine {
			out = append(out, e.ID)
		}
	}
	return append(out, "sherpa")
}

// gc1InstallPercent is EngineRow's percent.
func gc1InstallPercent(in *api.TTSEngineInstall) int {
	if in == nil || in.Phase != "download" || in.Total <= 0 {
		return 0
	}
	return int(math.Min(100, math.Floor(in.Downloaded/in.Total*100)))
}

// gc1FormatGB is formatGB.
func gc1FormatGB(b float64) string { return fmt.Sprintf("%.1f GB", b/(1024*1024*1024)) }

// gc1IsCosyVoice: ReferenceVoice shows for these.
func gc1IsCosyVoice(engine string) bool { return engine == "cosyvoice2" || engine == "cosyvoice3" }

// gc1TtsRefresh is refreshEngines().
func (a *App) gc1TtsRefresh(st *gc1TtsState) {
	st.poll.kick()
	st.poll.poll(a, time.Hour, func() func() {
		e, err := a.client.TTSEngines(a.ctx)
		if err != nil {
			return nil
		}
		return func() { st.engines = &e }
	})
}

// gc1TtsSet is updateTts(updates): the whole tts object with updates
// spread in. A nil value clears the key: it is sent as null, since the
// server's deep merge keeps a key the tts object leaves out (a reference
// voice reset or a stash dropped by leaving it out stayed saved).
func gc1TtsSet(s *settingsWindow, updates map[string]any) {
	tts := map[string]any{"provider": "elevenlabs", "apiKey": "", "voiceId": ""}
	if cur, ok := s.get("tts").(map[string]any); ok {
		for k, x := range cur {
			tts[k] = x
		}
	}
	for k, v := range updates {
		if _, had := tts[k]; v == nil && !had {
			continue
		}
		tts[k] = v
	}
	s.set("tts", tts)
}

// gc1TtsSettingsEvent is the settings page's subscribeEvents branch for
// engine events (settings_tts.go hook): progress patches the cached
// engine without a refetch, the rest revalidate.
func (a *App) gc1TtsSettingsEvent(ev api.TTSEvent) {
	st := a.gc1Tts()
	if ev.Type == "engine-error" {
		msg := ev.Message
		if msg == "" {
			msg = w4Tf("ttsDownload.failed", "{{label}} voice download failed", "label", gc1EngineLabel(ev.Engine))
		}
		st.setErr(ev.Engine, msg)
	} else {
		st.setErr(ev.Engine, "")
	}
	if ev.Type != "engine-progress" {
		a.gc1TtsRefresh(st)
		return
	}
	if st.engines == nil {
		return
	}
	for i := range st.engines.Engines {
		if st.engines.Engines[i].ID == ev.Engine {
			st.engines.Engines[i].Installing = &api.TTSEngineInstall{Phase: ev.Phase, Downloaded: ev.Downloaded, Total: ev.Total}
		}
	}
}

// setErr sets (or, with "", clears) engine id's failure.
func (st *gc1TtsState) setErr(id, msg string) {
	if msg == "" {
		delete(st.errs, id)
		return
	}
	if st.errs == nil {
		st.errs = map[string]string{}
	}
	st.errs[id] = msg
}

// gc1TtsEngines draws EngineSection and ReferenceVoice (settings_tts.go
// hook, between notAvailable and the switches). Nothing until the engines
// are in, or when this machine can't run them.
func (a *App) gc1TtsEngines(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := a.gc1Tts()
	now := time.Now()
	if st.drawn.IsZero() || now.Sub(st.drawn) > time.Second {
		// A mount: SWR revalidates (its 2s dedupe aside).
		st.poll = g5Poller{}
		st.busy = nil
	}
	st.drawn = now
	if !st.poll.done {
		a.gc1TtsRefresh(st)
	}
	e := st.engines
	if e == nil || !e.Supported {
		return
	}
	a.gc1EngineSection(c.Key("gc1-engine"), p, s, st, e)
	if gc1IsCosyVoice(e.Engine) {
		a.gc1ReferenceVoice(c.Key("gc1-ref"), p, s, st)
	}
}

func (a *App) gc1EngineSection(c *ui.Context, p *theme.Palette, s *settingsWindow, st *gc1TtsState, e *api.TTSEngines) {
	T := i18n.T
	locked := e.Override != nil && *e.Override != ""
	var opts []selOpt
	for _, id := range gc1EngineChoices(e.Engine, e.Engines) {
		opts = append(opts, selOpt{id, gc1EngineLabel(id)})
	}
	var selected *api.TTSEngineInfo
	for i := range e.Engines {
		if e.Engines[i].ID == e.Engine {
			selected = &e.Engines[i]
		}
	}
	ui.Column(c).Gap(sgFieldY).Children(func() {
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(sgRowGapX).Children(func() {
			ui.Text(c, T("settings.readAloud.engine", "Voice engine")).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground)
			// SelectTrigger w-40; disabled: opacity-50, no input.
			box := ui.Box(c).Width(130).Shrink(0)
			if locked {
				box.Opacity(0.5).IgnoreInput(true)
			}
			box.Children(func() {
				if v, ok := s.sSelect(c, p, "gc1-tts-engine", e.Engine, opts); ok && v != e.Engine {
					// updateTts({engine}) + refreshEngines(), as origin: the
					// select shows the server's engine, the saved one.
					gc1TtsSet(s, map[string]any{"engine": v})
					a.gc1TtsRefresh(st)
					a.ttsRefresh(pageState[ttsState](s, "tts")) // the engine decides which voices read
				}
			})
		})
		if selected != nil {
			a.gc1EngineRow(c.Key("row-"+selected.ID), p, st, *selected)
		}
	})
}

func (a *App) gc1EngineRow(c *ui.Context, p *theme.Palette, st *gc1TtsState, info api.TTSEngineInfo) {
	T := i18n.T
	id := info.ID
	busy := st.busy[id]
	testID := "tts-test-engine-" + id
	pl := a.ttsPlayer()
	pl.mu.Lock()
	testStatus := ""
	if pl.playID == testID {
		testStatus = pl.playStat
	}
	pl.mu.Unlock()
	installing := info.Installing
	percent := gc1InstallPercent(installing)
	act := func(fn func() error) {
		if st.busy == nil {
			st.busy = map[string]bool{}
		}
		st.busy[id] = true
		st.setErr(id, "")
		go func() {
			// A failed install reports itself as an engine-error event; a
			// request that fails (the server gone, a 4xx) only here.
			err := fn()
			a.update(func() {
				if err != nil {
					st.setErr(id, gc1ErrText(err))
				}
				delete(st.busy, id)
				a.gc1TtsRefresh(st)
				a.ttsRefresh(pageState[ttsState](&a.sw, "tts"))
			})
		}()
	}

	ui.Column(c).Padding(sgRowPadY, sgListItemPad).Radius(swCardRadius).Border(1, p.Border.Alpha(0.5)).Children(func() {
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(sgRowGapX).Children(func() {
			ui.Row(c).Gap(sgBadgeX).AlignItems(ui.Center).Children(func() {
				ui.Text(c, gc1EngineLabel(id)).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground)
				pill := ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Padding(sgChipPadY, sgChipPadX).Radius(9.5)
				if info.Installed {
					fg := g5Green600
					if p.Dark {
						fg = g5Green400
					}
					pill.Background(g5Green500.Alpha(0.15)).Children(func() {
						ui.Icon(c, siTtsCheck).Size(9.75, 9.75).TextColor(fg)
						ui.Text(c, T("settings.readAloud.installed", "Installed")).FontSize(11).LineHeight(15.7143 / 11).TextColor(fg)
					})
				} else {
					label := "~" + gc1FormatGB(info.ApproxBytes)
					if installing != nil {
						label = T("settings.readAloud.notInstalled", "Not installed")
					}
					pill.Background(p.Muted).Children(func() {
						ui.Text(c, label).FontSize(11).LineHeight(15.7143 / 11).TextColor(p.MutedForeground)
					})
				}
			})
			ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Children(func() {
				switch {
				case installing != nil:
					label := fmt.Sprintf("%d%%", percent)
					if installing.Phase == "runtime" {
						label = T("settings.readAloud.starting", "Starting…")
					}
					ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
						g5Spinner(c, 9.75, p.MutedForeground)
						ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
					})
					if g5Button(c.Key("cancel"), p, g5Btn{v: g5Outline, sm: true, disabled: busy}, T("common.cancel", "Cancel")).Clicked() {
						act(func() error { return a.client.TTSCancelEngineInstall(a.ctx, id) })
					}
				case info.Installed:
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
					if g5Button(c.Key("test"), p, g5Btn{v: g5Outline, sm: true, icon: icon, spin: spin, iconSize: 9.75, iconGap: 3.25}, label).Clicked() {
						a.ttsToggleSpeak(a.ttsPlayer(), testID, gc1EngineSample)
					}
					if info.Installable {
						icon, spin := siTtsTrash2, false
						if busy {
							icon, spin = siTtsLoaderCircle, true
						}
						if g5Button(c.Key("remove"), p, g5Btn{v: g5DestructiveOutline, sm: true, icon: icon, spin: spin, iconSize: 9.75,
							disabled: busy, title: T("settings.readAloud.removeVoice", "Remove this voice")}, "").Clicked() {
							a.ttsStop(a.ttsPlayer())
							act(func() error { return a.client.TTSRemoveEngine(a.ctx, id) })
						}
					}
				case info.Installable:
					if g5Button(c.Key("download"), p, g5Btn{v: g5Outline, sm: true, icon: siTtsDownload, iconSize: 9.75, iconGap: 3.25, disabled: busy},
						T("settings.readAloud.download", "Download")).Clicked() {
						act(func() error { return a.client.TTSInstallEngine(a.ctx, id) })
					}
				}
			})
		})
		if installing != nil {
			ui.Column(c).Gap(sgTextY).Margin(sgFieldY, 0, 0, 0).Children(func() {
				runtime := installing.Phase == "runtime"
				pct := float32(percent)
				if runtime {
					pct = 100
				}
				g5Progress(c, p, 4.875, pct, runtime)
				if installing.Phase == "download" && installing.Total > 0 {
					ui.Text(c, T("settings.readAloud.downloadOf", "{{downloaded}} of {{total}}", "downloaded", ttsMB(installing.Downloaded), "total", ttsMB(installing.Total))).
						FontSize(11).LineHeight(15.7143 / 11).TextColor(p.MutedForeground)
				}
			})
		} else if msg := st.errs[id]; msg != "" {
			ui.Text(c, msg).FontSize(11).LineHeight(15.7143/11).TextColor(p.Destructive).TextAlign(ui.Start).
				MaxLines(3).Ellipsis("…").Margin(sgFieldY, 0, 0, 0)
		}
	})
}

// gc1ReferenceVoice is ReferenceVoice: the clip CosyVoice clones. With its
// transcript it reads zero-shot (closest to the clip); without one,
// cross-lingual (timbre only).
func (a *App) gc1ReferenceVoice(c *ui.Context, p *theme.Palette, s *settingsWindow, st *gc1TtsState) {
	T := i18n.T
	refAudioPath := s.str("tts.cosyvoice.refAudioPath")
	savedText := s.str("tts.cosyvoice.refText")
	if !st.textInit || savedText != st.textSaved { // useEffect(() => setText(savedText), [savedText])
		st.textInit, st.textSaved, st.text = true, savedText, savedText
	}
	fileName := T("settings.readAloud.referenceDefault", "Default")
	if refAudioPath != "" {
		fileName = filepath.Base(strings.ReplaceAll(refAudioPath, `\`, "/"))
	}
	commit := func() {
		if st.textSaved == strings.TrimSpace(st.text) {
			return
		}
		cv := map[string]any{}
		if cur, ok := s.get("tts.cosyvoice").(map[string]any); ok {
			for k, v := range cur {
				cv[k] = v
			}
		}
		cv["refText"] = strings.TrimSpace(st.text)
		gc1TtsSet(s, map[string]any{"cosyvoice": cv})
	}

	ui.Column(c).Gap(sgFieldY).Padding(sgRowPadY, sgListItemPad).Radius(swCardRadius).Border(1, p.Border.Alpha(0.5)).Children(func() {
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(sgRowGapX).Children(func() {
			ui.Row(c).Gap(sgBadgeX).AlignItems(ui.Center).MinWidth(0).Shrink(1).Children(func() {
				ui.Text(c, T("settings.readAloud.referenceVoice", "Reference voice")).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).Shrink(0)
				ui.Text(c, fileName).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).TextAlign(ui.Start).
					MaxLines(1).Ellipsis("…").Shrink(1).MinWidth(0)
			})
			ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Shrink(0).Children(func() {
				icon, spin := gc1IconUpload, false
				if st.uploading {
					icon, spin = siTtsLoaderCircle, true
				}
				if g5Button(c.Key("choose"), p, g5Btn{v: g5Outline, sm: true, icon: icon, spin: spin, iconSize: 9.75, iconGap: 3.25, disabled: st.uploading},
					T("settings.readAloud.referenceChoose", "Choose…")).Clicked() {
					a.gc1PickReference()
				}
				if refAudioPath != "" {
					if gc1IconXs(c.Key("reset"), p, gc1IconRotateCcw, T("settings.readAloud.referenceReset", "Use the default voice")).Clicked() {
						gc1TtsSet(s, map[string]any{"cosyvoice": nil})
					}
				}
			})
		})
		if refAudioPath != "" {
			in := g5Input(c.Key("ref-text"), p, &st.text, T("settings.readAloud.referenceTextPlaceholder", "What the clip says (optional, sounds closer)")).
				Height(26).OnTextKey(e2ImeEnter) // e2_ime.go: Enter while composing stays in the IME
			if in.Submitted() {
				commit()
			}
			f := in.Focused()
			if st.focused && !f { // onBlur
				commit()
			}
			st.focused = f
		} else {
			st.focused = false
		}
		if st.refErr != "" {
			ui.Text(c, st.refErr).FontSize(11).LineHeight(15.7143 / 11).TextColor(p.Destructive).TextAlign(ui.Start)
		}
	})
}

// gc1IconXs is Button size="icon-xs" variant="outline": a 19.5 square
// (size-6, rounded-md) holding a size-3 icon.
func gc1IconXs(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase(c).Size(19.5, 19.5).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).Label(label).Tooltip(label).Shrink(0)
	if p.Dark {
		bg := p.Input.Alpha(0.3)
		if b.Hovered() {
			bg = p.Input.Alpha(0.5)
		}
		b.Background(bg).Border(1, p.Input)
	} else {
		b.Border(1, p.Border).Background(p.Background)
		if b.Hovered() {
			b.Background(hoverFill(p))
		}
	}
	b.Transition(colorFade(hoverDuration))
	return b.Children(func() { ui.Icon(c, icon).Size(9.75, 9.75).TextColor(p.Foreground) })
}

// gc1PickReference is the hidden <input type=file accept=REFERENCE_ACCEPT>.
func (a *App) gc1PickReference() {
	win := a.sw.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Filters: []mygo.FileFilter{{Name: "Audio", Extensions: gc1RefExtensions}}})
		if err != nil || len(paths) == 0 {
			return
		}
		a.update(func() { a.gc1UploadReference(paths[0]) })
	}()
}

// gc1UploadReference is handleFile: upload the clip, then save its stored
// path with an empty transcript (a new clip invalidates the old one).
func (a *App) gc1UploadReference(path string) {
	st := a.gc1Tts()
	if st.uploading || a.client == nil {
		return
	}
	st.uploading, st.refErr = true, ""
	client, s := a.client, &a.sw
	go func() {
		stored, err := "", error(nil)
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			err = rerr
		} else {
			stored, err = client.TTSUploadReferenceVoice(a.ctx, filepath.Base(path), data)
		}
		a.update(func() {
			st.uploading = false
			if err != nil {
				st.refErr = gc1ErrText(err)
				return
			}
			gc1TtsSet(s, map[string]any{"cosyvoice": map[string]any{"refAudioPath": stored, "refText": ""}})
		})
	}()
}

// gc1ErrText is err.message: the server's error text without the client's
// "alma api N:" prefix.
func gc1ErrText(err error) string {
	if e, ok := err.(*api.Error); ok && e.Message != "" {
		return e.Message
	}
	return err.Error()
}

// gc1TtsEngineToast is TtsDownloadNotifications' handleEngine (w4_tts.go
// hook): an engine installing, often in the background.
func (a *App) gc1TtsEngineToast(ev api.TTSEvent) {
	key := "tts-engine-" + ev.Engine
	label := gc1EngineLabel(ev.Engine)
	switch ev.Type {
	case "engine-progress":
		d := &w4TtsDl{label: label}
		if ev.Total > 0 {
			d.percent = min(100, int(math.Floor(ev.Downloaded/ev.Total*100)))
		}
		if ev.Phase == "runtime" {
			d.detail = i18n.T("ttsDownload.starting", "Starting…")
		} else {
			d.detail = w4Tf("ttsDownload.progress", "{{downloaded}} of {{total}}", "downloaded", w4TtsBytes(ev.Downloaded), "total", w4TtsBytes(ev.Total))
		}
		it := a.c2PushKeyedMainToast(key, toastPlain, "", "")
		it.left, it.w4Body, it.z2W = w4TtsForever, d, z2TtsToastWidth
	case "engine-ready":
		it := a.c2PushKeyedMainToast(key, toastSuccess, w4Tf("ttsDownload.ready", "{{label}} voice is ready", "label", label), "")
		it.left, it.w4Body = 3000*time.Millisecond, nil
	case "engine-error":
		it := a.c2PushKeyedMainToast(key, toastError, w4Tf("ttsDownload.failed", "{{label}} voice download failed", "label", label), ev.Message)
		it.left, it.w4Body = 6000*time.Millisecond, nil
	case "engine-cancelled":
		for _, it := range a.toasts {
			if it.c2Key == key && it.removed.IsZero() {
				it.removed = time.Now()
			}
		}
	}
}
