package screenlive

import (
	"context"
	"testing"
)

func TestScreenLockSetting(t *testing.T) {
	for out, want := range map[string]string{
		"2026-12-10 08:00:00.000 sysadminctl[123:456] screenLock is off":                "off",
		"2026-12-10 08:00:00.000 sysadminctl[123:456] screenLock delay is immediate":    "on",
		"2026-12-10 08:00:00.000 sysadminctl[123:456] ScreenLock delay is 5 seconds":    "on",
		"2026-12-10 08:00:00.000 sysadminctl[123:456] screenLock delay is 1 second":     "on",
		"2026-12-10 08:00:00.000 sysadminctl[123:456] screenLock is offline":            "unknown",
		"2026-12-10 08:00:00.000 sysadminctl[123:456] screenLock delay is a long while": "unknown",
		"": "unknown",
	} {
		if got := ParseScreenLockStatus(out); got != want {
			t.Fatalf("%q: %s", out, got)
		}
	}
	ran := false
	run := func(context.Context) string { ran = true; return "screenLock is off" }
	if got := ReadScreenLockSetting(context.Background(), "linux", run); got != "unknown" || ran {
		t.Fatal(got, ran)
	}
	if got := ReadScreenLockSetting(context.Background(), "darwin", run); got != "off" || !ran {
		t.Fatal(got, ran)
	}
}
