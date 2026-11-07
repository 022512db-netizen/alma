package app

import (
	"strings"
	"time"

	mi18n "github.com/egoist/mygo/i18n"
)

// Where origin formats with `undefined` (Chromium's locale, fxSysLocale)
// rather than the app language, the native sites format through these:
// team messages and search, the invite expiry, execution history, RTK
// savings, memory cards, About's last check, Feishu/Weixin status, the
// MCP OAuth expiry, crew times, the task tool, Tool Runs and the
// lightbox. Skeletons are V8's for the options: hour '2-digit' is "jj".

// fxSysSpaces folds the narrow, thin and no-break spaces CLDR writes to
// the plain space V8 (ICU 77) shows.
var fxSysSpaces = strings.NewReplacer("\u202f", " ", "\u2009", " ", "\u00a0", " ")

// fxSysFmt formats t in the system locale by a CLDR skeleton.
func fxSysFmt(t time.Time, skel string) string {
	return fxSysSpaces.Replace(mi18n.FormatDate(fxSysLocale(), t, mi18n.DateOptions{Skeleton: skel}))
}

// fxSysDateTime is toLocaleString().
func fxSysDateTime(t time.Time) string { return fxSysFmt(t, "yMdjms") }

// fxSysTimeSec is toLocaleTimeString().
func fxSysTimeSec(t time.Time) string { return fxSysFmt(t, "jms") }

// fxSysTimeHM2 is toLocaleTimeString(undefined, {hour: '2-digit', minute: '2-digit'}).
func fxSysTimeHM2(t time.Time) string { return fxSysFmt(t, "jjmm") }

// fxSysDayHM is toLocaleString(undefined, {[year: 'numeric'], month:
// 'short', day: 'numeric', hour: '2-digit', minute: '2-digit'}).
func fxSysDayHM(t time.Time, withYear bool) string {
	if withYear {
		return fxSysFmt(t, "yMMMdjjmm")
	}
	return fxSysFmt(t, "MMMdjjmm")
}

// fxSysLongWeekday is toLocaleDateString(undefined, {weekday: 'long',
// month: 'long', day: 'numeric'}).
// zh-Hant's pattern ("M月d日 EEEE") is missing from mygo's tables.
func fxSysLongWeekday(t time.Time) string {
	s := fxSysFmt(t, "MMMMEEEEd")
	if fxSysLocale() == "zh-TW" {
		s = strings.Replace(s, "日星期", "日 星期", 1)
	}
	return s
}

// fxSysShortDay is toLocaleDateString(undefined, {month: 'short', day:
// 'numeric', [year: 'numeric']}).
func fxSysShortDay(t time.Time, withYear bool) string {
	if withYear {
		return fxSysFmt(t, "yMMMd")
	}
	return fxSysFmt(t, "MMMd")
}
