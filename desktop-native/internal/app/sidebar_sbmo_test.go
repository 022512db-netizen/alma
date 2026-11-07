package app

import (
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// The expectations are date-fns 4.1's formatDistance(date, now,
// {addSuffix: false}) in enUS, zhCN and ja.
func TestSbmoFormatDistance(t *testing.T) {
	loc := time.Local
	defer func() { time.Local = loc; i18n.SetLanguage("en") }()
	time.Local = time.UTC
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	day := 24 * time.Hour
	cases := []struct {
		from       time.Time
		en, zh, ja string
	}{
		{ago(29 * time.Second), "less than a minute", "不到 1 分钟", "1分未満"},
		{ago(30 * time.Second), "1 minute", "1 分钟", "1分"}, // Math.round(0.5)
		{ago(90 * time.Second), "2 minutes", "2 分钟", "2分"},
		{ago(44 * time.Minute), "44 minutes", "44 分钟", "44分"},
		{ago(45 * time.Minute), "about 1 hour", "大约 1 小时", "約1時間"},
		{ago(90 * time.Minute), "about 2 hours", "大约 2 小时", "約2時間"},
		{ago(23 * time.Hour), "about 23 hours", "大约 23 小时", "約23時間"},
		{ago(day), "1 day", "1 天", "1日"},
		{ago(42 * time.Hour), "2 days", "2 天", "2日"},
		{ago(29 * day), "29 days", "29 天", "29日"},
		{ago(30 * day), "about 1 month", "大约 1 个月", "約1か月"},
		{ago(45 * day), "about 2 months", "大约 2 个月", "約2か月"},
		{ago(60 * day), "2 months", "2 个月", "2か月"},
		{ago(200 * day), "7 months", "7 个月", "7か月"},
		{time.Date(2025, 10, 1, 12, 0, 0, 0, time.UTC), "about 1 year", "大约 1 年", "約1年"},
		{time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC), "over 2 years", "超过 2 年", "2年以上"},
		{time.Date(2024, 11, 20, 12, 0, 0, 0, time.UTC), "almost 2 years", "将近 2 年", "2年近く"},
		{now.Add(5 * time.Minute), "5 minutes", "5 分钟", "5分"},
		{time.Time{}, "", "", ""},
	}
	for _, lang := range []string{"en", "zh-CN", "ja"} {
		i18n.SetLanguage(lang)
		for _, k := range cases {
			want := map[string]string{"en": k.en, "zh-CN": k.zh, "ja": k.ja}[lang]
			if got := sbmoFormatDistance(k.from, now); got != want {
				t.Errorf("%s %v: got %q, want %q", lang, now.Sub(k.from), got, want)
			}
		}
	}
	i18n.SetLanguage("en")

	// 23 hours across the spring DST change are a calendar day for
	// date-fns, which takes the offset change back out.
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip(err)
	}
	time.Local = ny
	a := time.Date(2026, 3, 7, 12, 0, 0, 0, ny)
	b := time.Date(2026, 3, 8, 12, 0, 0, 0, ny)
	if got := sbmoFormatDistance(a, b); got != "1 day" {
		t.Errorf("DST: got %q, want 1 day", got)
	}

	// differenceInMonths' month ends.
	time.Local = time.UTC
	for _, k := range []struct {
		hi, lo time.Time
		want   int
	}{
		{time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC), time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC), 1},
		{time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), 1},
		{time.Date(2026, 3, 30, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), 1},
		{time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC), 30},
	} {
		if got := sbmoDiffMonths(k.hi, k.lo); got != k.want {
			t.Errorf("differenceInMonths(%v, %v) = %d, want %d", k.hi, k.lo, got, k.want)
		}
	}
}
