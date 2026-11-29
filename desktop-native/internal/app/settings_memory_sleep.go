package app

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// MemorySleepCard.tsx: the nightly consolidation settings, run / preview
// controls with live progress, the archive with restore, and snapshot
// export.

type memSleepProgress struct {
	stage                               string
	exact, expired, similarity, llmDone float64
}

type memSleep struct {
	status       *api.MemorySleepStatus
	runs         []api.MemorySleepRun
	archive      []api.MemoryArchiveEntry
	archiveTotal int
	archivePage  int
	chain        map[string]string
	advancedOpen bool
	archiveOpen  bool
	runsOpen     bool
	running      bool
	exporting    bool
	previewing   bool
	preview      *api.MemorySleepReport
	progress     *memSleepProgress
	errMsg       string
	notice       string

	timeText    string
	timeFocused bool
	ttl, keep   g3NumDraft
	batch       g3NumDraft
}

func memSleepDefaults() map[string]any {
	return map[string]any{
		"enabled": true, "dailyTime": "03:00", "temporaryTtlDays": float64(30), "archiveRetentionDays": float64(30),
		"similarityMergeThreshold": 0.95, "llmMergeLow": 0.75, "llmEnabled": true, "llmBatchSize": float64(20),
		"dedupAcrossUserIds": true,
	}
}

// memSleepGet is settings.memory.sleep ?? defaults.
func (a *App) memSleepGet() map[string]any {
	if m, ok := a.sw.get("memory.sleep").(map[string]any); ok {
		return m
	}
	return memSleepDefaults()
}

// memSleepSet is updateSleep: { ...sleep, ...patch }.
func (a *App) memSleepSet(key string, v any) {
	cur := a.memSleepGet()
	next := make(map[string]any, len(cur)+1)
	for k, x := range cur {
		next[k] = x
	}
	next[key] = v
	a.sw.set("memory.sleep", next)
}

func (a *App) memSleepFetchStatus(st *memState) {
	if client := a.client; client != nil {
		go func() {
			s, err := client.MemorySleepStatus(a.ctx)
			if err != nil {
				log.Printf("[MemorySleep] status fetch failed: %v", err)
				return
			}
			a.update(func() { st.sl.status = s })
		}()
	}
}

func (a *App) memSleepFetchRuns(st *memState) {
	if client := a.client; client != nil {
		go func() {
			r, err := client.MemorySleepRuns(a.ctx, 10)
			if err != nil {
				log.Printf("[MemorySleep] runs fetch failed: %v", err)
				return
			}
			a.update(func() { st.sl.runs = r })
		}()
	}
}

func (a *App) memSleepFetchArchive(st *memState, page int) {
	if client := a.client; client != nil {
		go func() {
			items, total, err := client.MemoryArchive(a.ctx, memArchivePage, page*memArchivePage)
			if err != nil {
				log.Printf("[MemorySleep] archive fetch failed: %v", err)
				return
			}
			a.update(func() { st.sl.archive, st.sl.archiveTotal, st.sl.archivePage = items, total, page })
		}()
	}
}

func (a *App) memSleepFetchChain(st *memState) {
	if client := a.client; client != nil {
		go func() {
			items, _, err := client.MemoryArchive(a.ctx, 100000, -1)
			if err != nil {
				log.Printf("[MemorySleep] chain map fetch failed: %v", err)
				return
			}
			m := map[string]string{}
			for _, e := range items {
				if e.MergedInto != "" {
					m[e.OriginalID] = e.MergedInto
				}
			}
			a.update(func() { st.sl.chain = m })
		}()
	}
}

func (a *App) memSleepMount(st *memState) {
	a.memSleepFetchStatus(st)
	a.memSleepFetchRuns(st)
}

func (a *App) memSleepEvent(st *memState, ev api.Event) {
	sl := &st.sl
	switch ev.Type {
	case "memory-sleep-started":
		sl.running, sl.progress, sl.errMsg = true, &memSleepProgress{stage: "exact"}, ""
	case "memory-sleep-progress":
		var d struct {
			Stage              string   `json:"stage"`
			Archived           *float64 `json:"archived"`
			ArchivedSimilarity *float64 `json:"archivedSimilarity"`
			ArchivedLlm        *float64 `json:"archivedLlm"`
		}
		if json.Unmarshal(ev.Data, &d) != nil {
			return
		}
		next := memSleepProgress{}
		if sl.progress != nil {
			next = *sl.progress
		}
		next.stage = d.Stage
		if d.Archived != nil && d.Stage == "exact" {
			next.exact = *d.Archived
		}
		if d.Archived != nil && d.Stage == "expired" {
			next.expired = *d.Archived
		}
		if d.ArchivedSimilarity != nil {
			next.similarity = *d.ArchivedSimilarity
		}
		if d.ArchivedLlm != nil {
			next.llmDone = *d.ArchivedLlm
		}
		sl.progress = &next
	case "memory-sleep-completed":
		sl.running, sl.progress = false, nil
		a.memSleepFetchStatus(st)
		a.memSleepFetchRuns(st)
		if sl.archiveOpen {
			a.memSleepFetchArchive(st, 0)
			a.memSleepFetchChain(st)
		}
	}
}

func (a *App) memSleepRunNow(st *memState) {
	T := i18n.T
	client := a.client
	if client == nil {
		return
	}
	st.sl.running, st.sl.errMsg = true, ""
	go func() {
		fail, err := client.MemorySleepRun(a.ctx)
		a.update(func() {
			switch {
			case err != nil:
				st.sl.errMsg = memErr(err)
			case fail == "\x00":
				st.sl.errMsg = T("settings.memory.sleep.genericFailure", "Sleep cycle failed")
			case fail != "":
				st.sl.errMsg = fail
			}
			st.sl.running = false
			a.memSleepFetchStatus(st)
			a.memSleepFetchRuns(st)
		})
	}()
}

func (a *App) memSleepPreview(st *memState) {
	T := i18n.T
	client := a.client
	if client == nil {
		return
	}
	st.sl.previewing, st.sl.errMsg = true, ""
	go func() {
		rep, fail, err := client.MemorySleepPreview(a.ctx)
		a.update(func() {
			st.sl.previewing = false
			switch {
			case err != nil:
				st.sl.errMsg = memErr(err)
			case fail == "\x00" || (fail == "" && rep == nil):
				st.sl.errMsg = T("settings.memory.sleep.genericFailure", "Sleep cycle failed")
			case fail != "":
				st.sl.errMsg = fail
			default:
				st.sl.preview = rep
			}
		})
	}()
}

func (a *App) memSleepRestore(st *memState, id string) {
	T := i18n.T
	client := a.client
	if client == nil {
		return
	}
	go func() {
		merged, fail, err := client.MemoryRestore(a.ctx, id)
		a.update(func() {
			switch {
			case err != nil:
				st.sl.errMsg = memErr(err)
				return
			case fail == "\x00":
				st.sl.errMsg = T("settings.memory.sleep.failedToRestore", "Restore failed")
				return
			case fail != "":
				st.sl.errMsg = fail
				return
			}
			if merged != "" {
				st.sl.notice = T("settings.memory.sleep.restoreMergedNotice", "", "content", merged)
			} else {
				st.sl.notice = ""
			}
			a.memSleepFetchArchive(st, st.sl.archivePage)
			a.memSleepFetchStatus(st)
		})
	}()
}

// memSleepExport writes the live + archived memories as JSON, through
// the native save dialog in place of the renderer's download link.
func (a *App) memSleepExport(st *memState) {
	T := i18n.T
	client := a.client
	if client == nil {
		return
	}
	st.sl.exporting, st.sl.errMsg = true, ""
	now := time.Now().UTC()
	win := a.sw.win
	go func() {
		fail := func(err error) {
			a.update(func() {
				st.sl.exporting = false
				msg := T("settings.memory.sleep.exportFailed", "Export failed")
				if err != nil {
					msg = err.Error()
				}
				st.sl.errMsg = msg
			})
		}
		mems, err := client.MemoryExportList(a.ctx)
		if err != nil {
			fail(err)
			return
		}
		arch, total, err := client.MemoryArchiveRaw(a.ctx)
		if err != nil {
			fail(err)
			return
		}
		if mems == nil {
			mems = []json.RawMessage{}
		}
		if arch == nil {
			arch = []json.RawMessage{}
		}
		data, err := json.MarshalIndent(map[string]any{
			"exportedAt":    now.Format("2006-01-02T15:04:05.000Z"),
			"schemaVersion": 1,
			"memories":      mems,
			"archive":       arch,
			"archiveTotal":  total,
		}, "", "  ")
		if err != nil {
			fail(err)
			return
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			DefaultPath: "alma-memory-snapshot-" + now.Format("2006-01-02") + ".json",
			Filters:     []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
		})
		if err == nil && path != "" {
			err = os.WriteFile(path, data, 0o644)
		}
		a.update(func() {
			st.sl.exporting = false
			if err != nil {
				st.sl.errMsg = err.Error()
			}
		})
	}()
}

// memFollowChain walks originalId → mergedInto up to 10 hops.
func memFollowChain(chain map[string]string, start string) (string, int) {
	cur, depth := start, 0
	seen := map[string]bool{}
	for depth < 10 && !seen[cur] {
		next, ok := chain[cur]
		if !ok {
			break
		}
		seen[cur] = true
		cur = next
		depth++
	}
	return cur, depth
}

// memTimeLabel is the time input's "03:00 AM" rendering of HH:MM.
func memTimeLabel(v string) string {
	if s, ok := fxMemTimeLabel(v); ok { // fx_locale.go: in the system locale
		return s
	}
	t, err := time.Parse("15:04", v)
	if err != nil {
		return v
	}
	return t.Format("03:04 PM")
}

// memParseTime reads HH:MM, H:MM AM/PM, or HHMM back into HH:MM.
func memParseTime(s string) (string, bool) {
	if v, ok := fxMemParseTime(s); ok { // fx_locale.go: the label as shown
		return v, true
	}
	s = strings.ToUpper(strings.TrimSpace(s))
	for _, f := range []string{"15:04", "3:04 PM", "03:04 PM", "3:04PM", "03:04PM", "3 PM", "3PM", "1504"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.Format("15:04"), true
		}
	}
	return "", false
}

func (a *App) memSleepCard(c *ui.Context, p *theme.Palette, st *memState) {
	T := i18n.T
	sl := &st.sl
	sleep := a.memSleepGet()
	muted := p.MutedForeground
	on := func(k string) bool { return truthy(sleep[k]) }
	xs := func(s string, col ui.Color) ui.Element {
		return ui.Text(c, s).FontSize(textXs).LineHeight(lhXs).TextColor(col)
	}
	daily, _ := sleep["dailyTime"].(string)

	sCard(c, p, func() {
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, siMemMoon).Size(13, 13).TextColor(p.Foreground)
				sH3(c, p, T("settings.memory.sleep.title", "Memory Sleep"), 0)
			})
			if sl.status != nil {
				xs(T("settings.memory.sleep.summary", "", "archived", g3FormatNum(sl.status.ArchiveCount), "date", sl.status.NextRunDate, "time", daily), muted)
			}
		})
		ui.Column(c).Gap(sgStackY).Children(func() {
			if sCheckbox(c, p, T("settings.memory.sleep.enable", "Enable nightly memory consolidation"), on("enabled"), false) {
				a.memSleepSet("enabled", !on("enabled"))
			}
			sHint(c, p, T("settings.memory.sleep.enableDesc", ""), 0)
		})
		if !on("enabled") {
			return
		}
		ui.Column(c.Key("sleep-body")).Gap(sgCardGap).Children(func() {
			if sl.errMsg != "" {
				memErrorBox(c, p, sl.errMsg)
			}
			if lr := sl.status; lr != nil && lr.LastRun != nil {
				a.memSleepLastRun(c, p, st, lr.LastRun)
			}
			if sl.running && sl.progress != nil {
				pr := sl.progress
				ui.Column(c).Padding(sgListItemPad).Radius(swCardRadius).Border(1, p.Primary.Alpha(0.2)).Background(p.Primary.Alpha(0.05)).Gap(sgTight).Children(func() {
					ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
						memSpinner(c, 9.75, p.Primary.Alpha(0.8))
						ui.Text(c, T("settings.memory.sleep.progressTitle", "Running sleep cycle")).FontSize(textXs).FontWeight(500).LineHeight(lhXs).TextColor(p.Primary.Alpha(0.8))
					})
					xs(T("settings.memory.sleep.stage."+pr.stage, pr.stage), muted)
					xs(T("settings.memory.sleep.progressArchived", "", "exact", g3FormatNum(pr.exact), "expired", g3FormatNum(pr.expired),
						"similarity", g3FormatNum(pr.similarity), "llm", g3FormatNum(pr.llmDone)), muted)
				})
			}
			ui.Row(c).Gap(sgIconX).Wrap().AlignItems(ui.Center).Children(func() {
				busy := sl.running || sl.previewing
				icon, label := siMemPlay, T("settings.memory.sleep.runNow", "Run sleep cycle now")
				if sl.running {
					icon, label = siMemLoader2, T("settings.memory.sleep.running", "Running…")
				}
				if memButton(c.Key("run"), p, memBtnOutline, memBtnSm, icon, sgIconX, sl.running, label, busy).Clicked() {
					a.memSleepRunNow(st)
				}
				icon, label = siMemEye, T("settings.memory.sleep.previewCycle", "Preview next cycle")
				if sl.previewing {
					icon, label = siMemLoader2, T("settings.memory.sleep.previewing", "Previewing…")
				}
				if memButton(c.Key("preview"), p, memBtnGhost, memBtnSm, icon, sgIconX, sl.previewing, label, busy).Clicked() {
					a.memSleepPreview(st)
				}
				if sl.running {
					if memButton(c.Key("cancel"), p, memBtnGhost, memBtnSm, nil, 0, false, T("settings.memory.sleep.cancel", "Cancel"), false).Clicked() {
						if client := a.client; client != nil {
							go func() { _ = client.MemorySleepCancel(a.ctx) }()
						}
					}
				}
			})
			if sl.notice != "" {
				ui.Row(c).Padding(sgListItemPad).Radius(swCardRadius).Border(1, memAmber.c500.Alpha(0.3)).Background(memAmber.c500.Alpha(0.1)).
					Gap(sgIconX).Justify(ui.SpaceBetween).AlignItems(ui.Start).Children(func() {
					xs(sl.notice, memAmber.text700(p)).Grow(1).Basis(0).MinWidth(0)
					x := ui.ButtonBase(c.Key("notice-x")).Label("Dismiss")
					col := memAmber.text700(p).Alpha(0.7)
					if x.Hovered() {
						col = memAmber.c700
					}
					x.Children(func() { ui.Icon(c, siMemX).Size(13, 13).TextColor(col) })
					if x.Clicked() {
						sl.notice = ""
					}
				})
			}
			if rep := sl.preview; rep != nil {
				a.memSleepPreviewBox(c, p, st, rep)
			}
			// Daily time.
			ui.Row(c).Gap(sgStackY).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
					ui.Row(c).Gap(sgTight).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, siMemClock).Size(11.375, 11.375).TextColor(p.Foreground)
						sLabel(c, p, T("settings.memory.sleep.time", "Sleep time"))
					})
					sDesc(c, p, T("settings.memory.sleep.timeDesc", ""), 0).Margin(sgChipPadY, 0, 0, 0)
				})
				a.memTimeInput(c, p, sl, daily)
			})
			// Retention.
			ui.Column(c).Gap(sgStackY).Children(func() {
				ui.Text(c, T("settings.memory.sleep.retention", "Retention")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
				a.memNumberRow(c, p, "ttl", &sl.ttl, sleep, "temporaryTtlDays", 30, 1, 365,
					T("settings.memory.sleep.temporaryTtl", "Temporary memory TTL (days)"), T("settings.memory.sleep.temporaryTtlDesc", ""))
				a.memNumberRow(c, p, "keep", &sl.keep, sleep, "archiveRetentionDays", 30, 1, 365,
					T("settings.memory.sleep.archiveRetention", "Archive retention (days)"), T("settings.memory.sleep.archiveRetentionDesc", ""))
			})
			adv := siMemChevronDown
			if sl.advancedOpen {
				adv = siMemChevronUp
			}
			if memToggle(c, p, "adv", []*ui.SVG{adv}, T("settings.memory.sleep.advancedToggle", "Similarity & LLM merge tuning")) {
				sl.advancedOpen = !sl.advancedOpen
			}
			if sl.advancedOpen {
				a.memSleepAdvanced(c, p, st, sleep)
			}
			ui.Row(c).Justify(ui.End).Padding(sgTextY, 0, 0, 0).Children(func() {
				icon, label := siMemDownload, T("settings.memory.sleep.exportSnapshot", "Export memory snapshot")
				if sl.exporting {
					icon, label = siMemLoader2, T("settings.memory.sleep.exporting", "Exporting…")
				}
				if memButton(c.Key("export"), p, memBtnOutline, memBtnSm, icon, sgIconX, sl.exporting, label, sl.exporting).Clicked() {
					a.memSleepExport(st)
				}
			})
			arch := siMemChevronDown
			if sl.archiveOpen {
				arch = siMemChevronUp
			}
			if memToggle(c, p, "arch", []*ui.SVG{arch, siMemArchive}, T("settings.memory.sleep.archiveSection", "", "total", strconv.Itoa(sl.archiveTotal))) {
				sl.archiveOpen = !sl.archiveOpen
				if sl.archiveOpen {
					a.memSleepFetchArchive(st, 0)
					a.memSleepFetchChain(st)
				}
			}
			if sl.archiveOpen {
				a.memSleepArchive(c, p, st)
			}
			if len(sl.runs) > 0 {
				ui.Column(c).Children(func() {
					if memToggle(c, p, "runs", []*ui.SVG{siMemTrash2}, T("settings.memory.sleep.recentRuns", "", "count", strconv.Itoa(len(sl.runs)))) {
						sl.runsOpen = !sl.runsOpen
					}
					if sl.runsOpen {
						ui.Column(c).Gap(sgTextY).Margin(sgIconX, 0, 0, 0).Children(func() {
							for _, r := range sl.runs {
								n := r.ArchivedExact + r.ArchivedExpired + r.ArchivedSimilarity + r.ArchivedLlm
								ui.Text(c.Key(r.ID), fmt.Sprintf("%s · %s · %s · %s archived", memDate(r.StartedAt), r.Status, r.Trigger, g3FormatNum(n))).
									Font(theme.FontMono).FontSize(8.9375).LineHeight(czDenLH()).TextColor(muted)
							}
						})
					}
				})
			}
		})
	})
}

func (a *App) memSleepLastRun(c *ui.Context, p *theme.Palette, st *memState, lr *api.MemorySleepRun) {
	T := i18n.T
	muted := p.MutedForeground
	xs := func(s string, col ui.Color) ui.Element {
		return ui.Text(c, s).FontSize(textXs).LineHeight(lhXs).TextColor(col)
	}
	ui.Column(c).Padding(sgListItemPad).Radius(swCardRadius).Border(1, p.Border.Alpha(0.6)).Background(p.Muted.Alpha(0.3)).Gap(sgTextY).Children(func() {
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
			xs(T("settings.memory.sleep.lastCycle", "", "status", lr.Status, "trigger", lr.Trigger), p.Foreground).FontWeight(500)
			xs(memDate(lr.StartedAt), muted)
		})
		xs(T("settings.memory.sleep.examined", "", "examined", g3FormatNum(lr.Examined), "exact", g3FormatNum(lr.ArchivedExact),
			"expired", g3FormatNum(lr.ArchivedExpired), "similarity", g3FormatNum(lr.ArchivedSimilarity), "llm", g3FormatNum(lr.ArchivedLlm)), muted)
		if lr.InputTokens > 0 || lr.OutputTokens > 0 {
			xs(T("settings.memory.sleep.tokensUsed", "", "input", g3FormatNum(lr.InputTokens), "output", g3FormatNum(lr.OutputTokens)), muted)
		}
		if lr.Error != "" {
			ui.Row(c).Gap(sgIconX).Justify(ui.SpaceBetween).AlignItems(ui.Start).Children(func() {
				xs(T("settings.memory.sleep.errorPrefix", "", "message", lr.Error), memRed.text600(p)).Grow(1).Basis(0).MinWidth(0)
				if lr.Status == "failed" {
					label := T("settings.memory.sleep.retry", "Retry")
					b := ui.ButtonBase(c.Key("retry")).Height(19.5).Padding(0, sgIconX).Radius(swCardRadius).AlignItems(ui.Center).Label(label).Disabled(st.sl.running)
					if b.Hovered() && !st.sl.running {
						b.Background(p.Muted.Alpha(0.5))
					}
					b.Transition(colorFade(hoverDuration)).Children(func() {
						ui.Icon(c, siMemRotateCcw).Size(9.75, 9.75).Margin(0, sgTextY+sgTight, 0, 0).TextColor(p.Foreground)
						ui.Text(c, label).FontSize(textXs).FontWeight(500).LineHeight(lhXs).TextColor(p.Foreground)
					})
					if b.Clicked() && !st.sl.running {
						a.memSleepRunNow(st)
					}
				}
			})
		}
	})
}

func (a *App) memSleepPreviewBox(c *ui.Context, p *theme.Palette, st *memState, rep *api.MemorySleepReport) {
	T := i18n.T
	muted := p.MutedForeground
	xs := func(s string, col ui.Color) ui.Element {
		return ui.Text(c, s).FontSize(textXs).LineHeight(lhXs).TextColor(col)
	}
	ui.Column(c).Padding(sgListItemPad).Radius(swCardRadius).Border(1, p.Primary.Alpha(0.2)).Background(p.Primary.Alpha(0.05)).Gap(sgIconX).Children(func() {
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
			xs(T("settings.memory.sleep.previewCycle", "Preview next cycle"), p.Primary.Alpha(0.8)).FontWeight(500)
			x := ui.ButtonBase(c.Key("preview-x")).Label(T("settings.memory.sleep.previewClose", "Dismiss preview"))
			col := muted
			if x.Hovered() {
				col = p.Foreground
			}
			x.Children(func() { ui.Icon(c, siMemX).Size(11.375, 11.375).TextColor(col) })
			if x.Clicked() {
				st.sl.preview = nil
			}
		})
		if rep.Skipped != "" {
			xs(T("settings.memory.sleep.previewSkipped", "", "reason", rep.Skipped), muted)
			return
		}
		xs(T("settings.memory.sleep.previewArchive", "", "count", strconv.Itoa(len(rep.ArchiveProposed)))+" · "+
			T("settings.memory.sleep.previewSynthesize", "", "count", strconv.Itoa(len(rep.SynthesisProposed))), muted)
		if rep.InputTokens > 0 || rep.OutputTokens > 0 {
			xs(T("settings.memory.sleep.tokensUsed", "", "input", g3FormatNum(rep.InputTokens), "output", g3FormatNum(rep.OutputTokens)), muted)
		}
		if len(rep.SynthesisProposed) > 0 {
			ui.Column(c).Gap(sgTextY).Padding(0, 0, 0, sgIconX).BorderWidth(0, 0, 0, 1).BorderColor(p.Primary.Alpha(0.3)).Children(func() {
				for i, s := range rep.SynthesisProposed {
					ui.Text(c.Key(fmt.Sprint("syn", i)), "+ "+s.Content).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground.Alpha(0.8))
				}
			})
		}
	})
}

// memTimeInput is <Input type="time" className="w-32">: shown as
// "03:00 AM" with the picker's clock glyph; typing HH:MM or h:mm AM/PM
// and pressing Enter (or leaving) applies it.
func (a *App) memTimeInput(c *ui.Context, p *theme.Palette, sl *memSleep, daily string) {
	a.x2MemTimeInput(c, p, sl, daily) // x2_timeinput.go: Chromium's segmented time field + picker
}

// memNumberRow is NumberRow: label + description beside a w-24
// text-right NumberField.
func (a *App) memNumberRow(c *ui.Context, p *theme.Palette, key string, d *g3NumDraft, sleep map[string]any, field string, def, lo, hi float64, label, desc string) {
	ui.Row(c.Key(key)).Gap(sgStackY).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
			sLabel(c, p, label)
			if desc != "" {
				sDesc(c, p, desc, 0).Margin(sgChipPadY, 0, 0, 0)
			}
		})
		v := memNum(sleep[field], def)
		if nv, ok := g3NumberInputStyled(c, p, d, v, lo, hi, false, false, func(e ui.Element) { e.Width(78).Shrink(0).TextAlign(ui.End) }); ok {
			a.memSleepSet(field, nv)
		}
	})
}

func (a *App) memSleepAdvanced(c *ui.Context, p *theme.Palette, st *memState, sleep map[string]any) {
	T := i18n.T
	s := &st.sl
	slider := func(key, label, desc string, def, lo, hi float64) {
		ui.Column(c.Key(key)).Children(func() {
			v := memNum(sleep[key], def)
			sLabel(c, p, T(label, "", "percent", strconv.Itoa(int(v*100+0.5)))).Margin(0, 0, sgTextY, 0)
			sDesc(c, p, T(desc, ""), sgFieldY)
			if nv, ok := memSlider(c, p, v, lo, hi, 0.01); ok {
				a.memSleepSet(key, nv)
			}
		})
	}
	ui.Column(c).Gap(sgCardGap).Margin(0, 0, 0, sgTextY).Padding(0, 0, 0, sgStackY).BorderWidth(0, 0, 0, 1).BorderColor(p.Border.Alpha(0.4)).Children(func() {
		slider("similarityMergeThreshold", "settings.memory.sleep.similarityLabel", "settings.memory.sleep.similarityDesc", 0.95, 0.8, 1)
		llm := truthy(sleep["llmEnabled"])
		if sCheckbox(c, p, T("settings.memory.sleep.useLlm", "Use LLM to merge borderline near-duplicates"), llm, false) {
			a.memSleepSet("llmEnabled", !llm)
		}
		if llm {
			slider("llmMergeLow", "settings.memory.sleep.llmLowLabel", "settings.memory.sleep.llmLowDesc", 0.75, 0.7, 0.95)
			a.memNumberRow(c, p, "batch", &s.batch, sleep, "llmBatchSize", 20, 2, 50,
				T("settings.memory.sleep.llmBatchSize", "LLM batch size (memories per call)"), T("settings.memory.sleep.llmBatchSizeDesc", ""))
		}
		ui.Column(c).Gap(sgIconX).Children(func() {
			dedup := true
			if v, ok := sleep["dedupAcrossUserIds"]; ok && v != nil {
				dedup = truthy(v)
			}
			if sCheckbox(c, p, T("settings.memory.sleep.dedupAcrossUserIds", "Dedup across user namespaces"), dedup, false) {
				a.memSleepSet("dedupAcrossUserIds", !dedup)
			}
			sHint(c, p, T("settings.memory.sleep.dedupAcrossUserIdsDesc", ""), 0)
		})
	})
}

func (a *App) memSleepArchive(c *ui.Context, p *theme.Palette, st *memState) {
	T := i18n.T
	sl := &st.sl
	muted := p.MutedForeground
	ui.Column(c).Gap(sgIconX).Children(func() {
		if len(sl.archive) == 0 {
			ui.Text(c, T("settings.memory.sleep.noArchive", "No archived memories.")).Italic().FontSize(textXs).LineHeight(lhXs).TextColor(muted)
			return
		}
		meta := func(s string) ui.Element {
			return ui.Text(c, s).FontSize(8.9375).LineHeight(czDenLH()).TextColor(muted) // text-[11px], no leading-*: body density line-height
		}
		for _, e := range sl.archive {
			ui.Column(c.Key("a"+e.ID)).Padding(sgListItemPad).Radius(swCardRadius).Border(1, p.Border.Alpha(0.4)).Background(p.Muted.Alpha(0.2)).Children(func() {
				ui.Row(c).Gap(sgCardListGap).Justify(ui.SpaceBetween).AlignItems(ui.Start).Children(func() {
					ui.Text(c, e.Content).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).Grow(1).Basis(0).MinWidth(0)
					label := T("settings.memory.sleep.restore", "Restore")
					b := memButton(c.Key("restore"), p, memBtnGhost, memBtnSize{22.75, 4.875}, siMemRotateCcw, sgTextY-sgTight, false, label, false).Tooltip(label)
					if b.Clicked() {
						a.memSleepRestore(st, e.ID)
					}
				})
				ui.Row(c).Wrap().Gap(sgIconX).AlignItems(ui.Center).Margin(sgIconX, 0, 0, 0).Children(func() {
					reason := T("settings.memory.sleep.reason."+e.ArchivedReason, e.ArchivedReason)
					ui.Box(c).Padding(sgChipPadY, sgTight).Radius(4).Border(1, p.Border.Alpha(0.6)).Children(func() { meta(reason) })
					meta(memDate(e.ArchivedAt))
					if e.MergedInto != "" {
						final, depth := memFollowChain(sl.chain, e.MergedInto)
						label := "#" + memLast(final, 6)
						if depth <= 1 {
							meta("→ " + label).Font(theme.FontMono).Opacity(0.7)
						} else {
							t := T("settings.memory.sleep.archiveChain", "", "visible", label, "depth", strconv.Itoa(depth))
							meta(t).Font(theme.FontMono).Opacity(0.7).Tooltip(t)
						}
					}
				})
			})
		}
		if sl.archiveTotal > memArchivePage {
			ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Padding(sgIconX, sgTextY, 0, sgTextY).Children(func() {
				ui.Text(c, T("settings.memory.sleep.archivePage", "", "start", strconv.Itoa(sl.archivePage*memArchivePage+1),
					"end", strconv.Itoa(min((sl.archivePage+1)*memArchivePage, sl.archiveTotal)), "total", strconv.Itoa(sl.archiveTotal))).
					FontSize(textXs).LineHeight(lhXs).TextColor(muted)
				ui.Row(c).Gap(sgTextY).Children(func() {
					if memButton(c.Key("prev"), p, memBtnOutline, memBtnSm, nil, 0, false, "←", sl.archivePage == 0).Clicked() {
						a.memSleepFetchArchive(st, sl.archivePage-1)
					}
					if memButton(c.Key("next"), p, memBtnOutline, memBtnSm, nil, 0, false, "→", (sl.archivePage+1)*memArchivePage >= sl.archiveTotal).Clicked() {
						a.memSleepFetchArchive(st, sl.archivePage+1)
					}
				})
			})
		}
	})
}
