package app

import (
	"runtime"
	"testing"
)

func qwNtEnv(v string) func(string) string {
	return func(k string) string {
		if k == "ALMA_NATIVE_NOTIFICATIONS" {
			return v
		}
		return ""
	}
}

func TestQwNtMaxVisibleFor(t *testing.T) {
	for _, c := range []struct {
		goos, env string
		want      int
	}{
		{"darwin", "", 5},
		{"darwin", "1", 5},
		{"darwin", "0", 1},
		{"windows", "", 1},
		{"windows", "1", 1},
		{"linux", "", 1},
		{"linux", "0", 1},
	} {
		if got := qwNtMaxVisibleFor(c.goos, qwNtEnv(c.env)); got != c.want {
			t.Errorf("%s ALMA_NATIVE_NOTIFICATIONS=%q: %d cards, want %d", c.goos, c.env, got, c.want)
		}
	}
}

// The host this build picks for itself: Linux hands notifications to the
// daemon, the others draw the panel.
func TestQwNtHostForThisOS(t *testing.T) {
	t.Setenv("ALMA_NATIVE_NOTIFICATIONS", "")
	if got := hdnUseSystem(); got != (runtime.GOOS == "linux") {
		t.Fatalf("%s: system notifications %v", runtime.GOOS, got)
	}
	t.Setenv("ALMA_NATIVE_NOTIFICATIONS", "0")
	if hdnUseSystem() {
		t.Fatalf("%s: ALMA_NATIVE_NOTIFICATIONS=0 still goes to the system", runtime.GOOS)
	}
}

// The panel's queue at each platform's size: with one card (Windows, the
// Linux fallback) the next shows only once the first has gone, "Clear all"
// drops the queue with it; with five (macOS) they stack.
func TestQwNtStackAndQueue(t *testing.T) {
	oldUse, oldMax, oldChime := hdnUseSystem, qwNtMaxVisible, qwNtChime
	reset := func() {
		qwNt.owner, qwNt.seq = nil, 0
		qwNt.visible, qwNt.leaving, qwNt.queue = nil, nil, nil
	}
	t.Cleanup(func() {
		hdnUseSystem, qwNtMaxVisible, qwNtChime = oldUse, oldMax, oldChime
		reset()
	})
	hdnUseSystem = func() bool { return false }
	qwNtChime = func() {}
	for _, max := range []int{1, 5} {
		reset()
		qwNtMaxVisible = max
		a := &App{}
		dismissed := 0
		for i := 0; i < 7; i++ {
			if id := a.qwNtNotify(qwNtNotification{Title: "t", OnDismiss: func() { dismissed++ }}); id == "" {
				t.Fatalf("max %d: notification %d not taken", max, i)
			}
		}
		if len(qwNt.visible) != max || len(qwNt.queue) != 7-max {
			t.Fatalf("max %d: %d visible, %d queued", max, len(qwNt.visible), len(qwNt.queue))
		}
		for i, it := range qwNt.visible {
			if it.index != i {
				t.Fatalf("max %d: card %d at index %d", max, i, it.index)
			}
		}
		// The top card leaves: the next queued one takes its place once
		// its exit ends.
		top := qwNt.visible[0]
		a.qwNtDismiss(top, 0)
		if len(qwNt.visible) != max-1 {
			t.Fatalf("max %d: %d visible while one leaves", max, len(qwNt.visible))
		}
		a.qwNtFinish(top)
		if len(qwNt.visible) != max || len(qwNt.queue) != 6-max || dismissed != 1 {
			t.Fatalf("max %d after a dismiss: %d visible, %d queued, %d dismissed", max, len(qwNt.visible), len(qwNt.queue), dismissed)
		}
		a.qwNtClearAll()
		if len(qwNt.visible) != 0 || len(qwNt.queue) != 0 || dismissed != 7 {
			t.Fatalf("max %d after Clear all: %d visible, %d queued, %d dismissed", max, len(qwNt.visible), len(qwNt.queue), dismissed)
		}
	}
}
