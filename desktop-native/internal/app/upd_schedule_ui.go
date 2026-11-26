package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Settings → About's update settings (upd_schedule.go): one card with when
// to check (and the time of day for Daily) and the automatic restart,
// then Download updates automatically under Advanced.

var aboutAdvancedAnchors = map[string]bool{"settings-about-auto-download": true}

// updTimeOpts are the times of day Daily offers, on the hour; a time set
// elsewhere (`alma settings`, 04:30) stays listed.
func updTimeOpts(cur string) []selOpt {
	opts := make([]selOpt, 0, 25)
	found := false
	for h := 0; h < 24; h++ {
		v := updFormatTime(h, 0)
		found = found || v == cur
		opts = append(opts, selOpt{v, v})
	}
	if !found {
		opts = append(opts, selOpt{cur, cur})
	}
	return opts
}

func (a *App) aboutUpdatePrefs(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	T := i18n.T
	g, _ := s.get("general").(map[string]any)
	pr := updPrefsOf(g)
	ui.Column(c.Key("about-updates")).Gap(8.125).Children(func() {
		sGroup(c.Key("updates"), p, "", func() {
			a2Mark(c, p, "settings-about-update-schedule", sRowOf(c.Key("schedule"), p, sRowSpec{
				title: T("settings.about.schedule.title", "Check for updates"),
				control: func() {
					opts := []selOpt{
						{updSchedAuto, T("settings.about.schedule.auto", "Every 30 minutes")},
						{updSchedDaily, T("settings.about.schedule.daily", "Daily")},
						{updSchedManual, T("settings.about.schedule.manual", "Manually")},
					}
					if v, ok := s.rowSelect(c, p, "update-schedule", pr.schedule, opts); ok {
						s.set("general.updateSchedule", v)
					}
					if pr.schedule == updSchedDaily {
						ui.Column(c.Key("update-time-col")).MinWidth(84).AlignItems(ui.Stretch).Children(func() {
							if v, ok := s.sSelect(c, p, "update-time", pr.at, updTimeOpts(pr.at)); ok {
								s.set("general.updateTime", v)
							}
						})
					}
				}}))
			if pr.schedule != updSchedManual {
				title := T("settings.about.autoRestart", "Restart automatically after updating")
				a2Mark(c, p, "settings-about-auto-restart", sRow(c.Key("auto-restart"), p, title, "", func() {
					if sSwitch(c.Key("auto-restart-switch"), p, title, pr.autoRestart) {
						s.set("general.autoRestartUpdates", !pr.autoRestart)
					}
				}))
			}
		})
		sAdvanced(c, p, "about", aboutAdvancedAnchors, func() {
			title := T("settings.about.autoDownload", "Download updates automatically")
			a2Mark(c, p, "settings-about-auto-download", sRow(c.Key("auto-download"), p, title, "", func() {
				if sSwitch(c.Key("auto-download-switch"), p, title, s.on("general.autoDownloadUpdates")) {
					s.set("general.autoDownloadUpdates", !s.on("general.autoDownloadUpdates"))
				}
			}))
		})
	})
}
