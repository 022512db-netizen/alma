package app

import (
	"testing"
	"time"
)

// TestFxSysDates checks the system-locale formats against V8 (node 22 on
// mac1, full ICU) for 2026-11-02 15:04:05 and 09:04:05.
func TestFxSysDates(t *testing.T) {
	pm := time.Date(2026, 11, 2, 15, 4, 5, 0, time.Local)
	am := time.Date(2026, 11, 2, 9, 4, 5, 0, time.Local)
	type row struct{ dt, dtm, ts, tsm, hm2, hm2m, day, dayy, lw, sd, sdy string }
	for sys, w := range map[string]row{
		"en-US":      {"11/2/2026, 3:04:05 PM", "11/2/2026, 9:04:05 AM", "3:04:05 PM", "9:04:05 AM", "03:04 PM", "09:04 AM", "Nov 2, 03:04 PM", "Nov 2, 2026, 03:04 PM", "Monday, November 2", "Nov 2", "Nov 2, 2026"},
		"en-GB":      {"02/11/2026, 15:04:05", "02/11/2026, 09:04:05", "15:04:05", "09:04:05", "15:04", "09:04", "2 Nov, 15:04", "2 Nov 2026, 15:04", "Monday 2 November", "2 Nov", "2 Nov 2026"},
		"ja-JP":      {"2026/11/2 15:04:05", "2026/11/2 9:04:05", "15:04:05", "9:04:05", "15:04", "09:04", "11月2日 15:04", "2026年11月2日 15:04", "11月2日月曜日", "11月2日", "2026年11月2日"},
		"zh-Hans-CN": {"2026/11/2 15:04:05", "2026/11/2 09:04:05", "15:04:05", "09:04:05", "15:04", "09:04", "11月2日 15:04", "2026年11月2日 15:04", "11月2日星期一", "11月2日", "2026年11月2日"},
		"zh-Hant-TW": {"2026/11/2 下午3:04:05", "2026/11/2 上午9:04:05", "下午3:04:05", "上午9:04:05", "下午03:04", "上午09:04", "11月2日 下午03:04", "2026年11月2日 下午03:04", "11月2日 星期一", "11月2日", "2026年11月2日"},
	} {
		fxWithSys(t, sys)
		got := row{fxSysDateTime(pm), fxSysDateTime(am), fxSysTimeSec(pm), fxSysTimeSec(am), fxSysTimeHM2(pm), fxSysTimeHM2(am),
			fxSysDayHM(pm, false), fxSysDayHM(pm, true), fxSysLongWeekday(pm), fxSysShortDay(pm, false), fxSysShortDay(pm, true)}
		for _, p := range []*string{&got.dt, &got.dtm, &got.ts, &got.tsm, &got.hm2, &got.hm2m, &got.day, &got.dayy, &got.lw, &got.sd, &got.sdy} {
			*p = fxNorm(*p)
		}
		if got != w {
			t.Errorf("%s:\n got %+q\nwant %+q", sys, got, w)
		}
	}
}
