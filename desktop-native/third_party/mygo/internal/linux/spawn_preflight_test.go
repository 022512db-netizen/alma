//go:build linux && (amd64 || arm64)

package linux

import (
	"strings"
	"testing"
)

func TestSpawnCheck(t *testing.T) {
	n := func(v int) func() (int, bool) { return func() (int, bool) { return v, true } }
	u := func(v uint64) func() (uint64, bool) { return func() (uint64, bool) { return v, true } }
	none := func() (uint64, bool) { return 0, false }
	if err := spawnCheck(n(100), u(1024), u(1<<30)); err != nil {
		t.Errorf("roomy: %v", err)
	}
	if err := spawnCheck(n(1000), u(1024), u(1<<30)); err == nil || !strings.Contains(err.Error(), "open files") {
		t.Errorf("near the fd limit: %v", err)
	}
	if err := spawnCheck(n(10), u(1024), u(50<<20)); err == nil || !strings.Contains(err.Error(), "memory") {
		t.Errorf("low memory: %v", err)
	}
	if err := spawnCheck(n(10), none, none); err != nil {
		t.Errorf("unknown limits pass: %v", err)
	}
}

func TestParseMeminfo(t *testing.T) {
	got, ok := parseMeminfo(strings.NewReader("MemTotal: 1000 kB\nMemAvailable:   2048 kB\nSwapFree: 1024 kB\n"))
	if !ok || got != 3072<<10 {
		t.Errorf("got %d %v", got, ok)
	}
	if _, ok := parseMeminfo(strings.NewReader("MemTotal: 1 kB\n")); ok {
		t.Error("no MemAvailable should be unknown")
	}
}

func TestSpawnPreflightHere(t *testing.T) {
	if err := spawnPreflight(); err != nil {
		t.Errorf("this machine: %v", err)
	}
}
