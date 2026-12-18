//go:build darwin

package daemon

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// A bootstrap that races launchd's removal of the old job is tried again,
// not given up on (Discord: Daniel, 0.4.2802 → 0.4.2803).
func TestBootstrapRetriesWhileOldJobIsLeaving(t *testing.T) {
	oldRun, oldDelay, oldSleep := runLaunchctl, bootstrapDelay, sleepCtx
	t.Cleanup(func() { runLaunchctl, bootstrapDelay, sleepCtx = oldRun, oldDelay, oldSleep })
	bootstrapDelay = time.Millisecond
	sleepCtx = func(context.Context, time.Duration) {}

	var calls []string
	bootstraps := 0
	runLaunchctl = func(_ context.Context, args ...string) (string, error) {
		calls = append(calls, args[0])
		switch args[0] {
		case "bootstrap":
			bootstraps++
			if bootstraps < 3 {
				return "Bootstrap failed: 5: Input/output error", errors.New("exit status 5")
			}
			return "", nil
		case "print":
			return "", errors.New("exit status 113") // not loaded
		case "kickstart":
			return "", errors.New("exit status 37")
		}
		return "", nil
	}
	if err := bootstrapWithRetry(context.Background(), "gui/501", "gui/501/x", "/p.plist"); err != nil {
		t.Fatal(err)
	}
	if bootstraps != 3 {
		t.Fatalf("bootstraps = %d (%v)", bootstraps, calls)
	}
	for _, c := range calls {
		if c == "kickstart" {
			t.Fatalf("kickstarted a job that was not loaded: %v", calls)
		}
	}
}

func TestBootstrapRestartsALoadedJob(t *testing.T) {
	oldRun, oldSleep := runLaunchctl, sleepCtx
	t.Cleanup(func() { runLaunchctl, sleepCtx = oldRun, oldSleep })
	sleepCtx = func(context.Context, time.Duration) {}
	var kick []string
	runLaunchctl = func(_ context.Context, args ...string) (string, error) {
		switch args[0] {
		case "bootstrap":
			return "Bootstrap failed: 5: Input/output error", errors.New("exit status 5")
		case "kickstart":
			kick = args
		}
		return "", nil // print: loaded
	}
	if err := bootstrapWithRetry(context.Background(), "gui/501", "gui/501/x", "/p.plist"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(kick, " ") != "kickstart -k gui/501/x" {
		t.Fatalf("kickstart = %v", kick)
	}
}

func TestBootstrapGivesUpWhenTheContextEnds(t *testing.T) {
	oldRun, oldDelay := runLaunchctl, bootstrapDelay
	t.Cleanup(func() { runLaunchctl, bootstrapDelay = oldRun, oldDelay })
	bootstrapDelay = time.Millisecond
	runLaunchctl = func(_ context.Context, args ...string) (string, error) {
		if args[0] == "print" {
			return "", errors.New("exit status 113")
		}
		return "Bootstrap failed: 5: Input/output error", errors.New("exit status 5")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := bootstrapWithRetry(ctx, "gui/501", "gui/501/x", "/p.plist")
	if err == nil || !strings.Contains(err.Error(), "Input/output error") {
		t.Fatalf("err = %v", err)
	}
}

func TestWaitUnloadedStopsOnceTheJobIsGone(t *testing.T) {
	oldRun, oldSleep := runLaunchctl, sleepCtx
	t.Cleanup(func() { runLaunchctl, sleepCtx = oldRun, oldSleep })
	sleepCtx = func(context.Context, time.Duration) {}
	prints := 0
	runLaunchctl = func(_ context.Context, args ...string) (string, error) {
		prints++
		if prints < 4 {
			return "state = running", nil
		}
		return "", errors.New("exit status 113")
	}
	waitUnloaded(context.Background(), "gui/501/x", time.Minute)
	if prints != 4 {
		t.Fatalf("prints = %d", prints)
	}
}
