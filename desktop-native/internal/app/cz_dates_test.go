package app

import (
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// TestCzDates checks the formats against Chromium's ICU (node on mac1).
func TestCzDates(t *testing.T) {
	defer i18n.SetLanguage("en")
	pm := time.Date(2026, 11, 2, 15, 4, 5, 0, time.UTC)
	am := time.Date(2026, 11, 2, 9, 4, 5, 0, time.UTC)
	for _, c := range []struct {
		lang                            string
		hm, sec, dt, long, dayHM, dayYW string
		first                           int
	}{
		{"en", "09:04 AM", "3:04:05 PM", "11/2/2026, 9:04:05 AM", "Monday, November 2", "Nov 2, 03:04 PM", "Mon, Nov 2, 2026", 0},
		{"ja", "09:04", "9:04:05", "2026/11/2 9:04:05", "11月2日月曜日", "11月2日 15:04", "2026年11月2日(月)", 0},
		{"zh", "09:04", "09:04:05", "2026/11/2 09:04:05", "11月2日星期一", "11月2日 15:04", "2026年11月2日周一", 1},
		{"zh-TW", "上午09:04", "上午9:04:05", "2026/11/2 上午9:04:05", "11月2日 星期一", "11月2日 下午03:04", "2026年11月2日 週一", 0},
	} {
		i18n.SetLanguage(c.lang)
		got := []string{czTimeHM(am), czTimeSec(am), sxLocaleDateTime(am), czLongWeekday(pm), czDayHM(pm, false), sxFormatDay(pm, true, true)}
		if c.lang == "en" || c.lang == "zh-TW" {
			got[1] = czTimeSec(pm)
			if c.lang == "zh-TW" {
				got[1] = czTimeSec(am)
			}
		}
		want := []string{c.hm, c.sec, c.dt, c.long, c.dayHM, c.dayYW}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s #%d: %q, want %q", c.lang, i, got[i], want[i])
			}
		}
		if f := sxFirstWeekday(); f != c.first {
			t.Errorf("%s first weekday %d, want %d", c.lang, f, c.first)
		}
	}
}
