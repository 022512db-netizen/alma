package herdr

import (
	"errors"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestPtysToFree(t *testing.T) {
	for _, c := range []struct{ used, max, want int }{
		{466, 511, 57}, // macOS: 102 kept free
		{409, 511, 0},
		{410, 511, 1},
		{511, 511, 102},
		{3000, 4096, 0}, // Linux: 819 kept free
		{3400, 4096, 123},
		{100, 150, 25}, // a small limit keeps half
		{5, 0, 0},
	} {
		if got := PtysToFree(c.used, c.max); got != c.want {
			t.Errorf("PtysToFree(%d, %d) = %d, want %d", c.used, c.max, got, c.want)
		}
	}
}

func TestPtyUsageReads(t *testing.T) {
	used, max, ok := PtyUsage()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		if ok {
			t.Fatalf("PtyUsage on %s = %d, %d", runtime.GOOS, used, max)
		}
		return
	}
	if !ok || max <= 0 || used < 0 || used > max {
		t.Fatalf("PtyUsage = %d, %d, %v", used, max, ok)
	}
}

func TestIsPtyExhausted(t *testing.T) {
	yes := []error{
		&RPCError{Code: "spawn_failed", Message: `cannot start "/bin/zsh": Device not configured (os error 6)`},
		&RPCError{Code: "spawn_failed", Message: `cannot start "/bin/bash": No space left on device (os error 28)`},
		errors.New(`spawn_failed: cannot start "/bin/zsh": Device not configured (os error 6)`),
	}
	no := []error{
		nil,
		&RPCError{Code: "spawn_failed", Message: `cannot start "nope": No such file or directory (os error 2)`},
		&RPCError{Code: "herdr_unavailable", Message: "Device not configured"},
		&RPCError{Code: "spawn_failed", Message: `cannot start "x": Permission denied (os error 13)`},
	}
	for _, err := range yes {
		if !IsPtyExhausted(err) {
			t.Errorf("not taken for no pty: %v", err)
		}
	}
	for _, err := range no {
		if IsPtyExhausted(err) {
			t.Errorf("taken for no pty: %v", err)
		}
	}
}

// ptySweep is a sweep over sleeping chats t0…t(n-1) in workspace w1 (each
// its own tab), last used at i minutes, and one sleeping chat alone in w2.
func ptySweep(t *testing.T, n int) (w *SleepSweep, archived *[]string, ptys *[2]int) {
	dir := t.TempDir()
	clock := float64(100 * 60_000)
	now := func() float64 { return clock }
	asleep := NewHerdrSleep(filepath.Join(dir, "sleeping.json"), nil)
	asleep.Now = now
	panes, tabs := []any{}, []any{}
	lastActive := map[string]float64{}
	for i := 0; i < n; i++ {
		id := "hc:t" + strconv.Itoa(i)
		tab := "hc:tb" + strconv.Itoa(i)
		panes = append(panes, obj("pane_id", id, "tab_id", tab, "workspace_id", "hc:w1", "agent", "claude"))
		tabs = append(tabs, obj("tab_id", tab, "workspace_id", "hc:w1"))
		asleep.Add(obj("pane_id", id, "asleep", true, "slept_at", 0.0))
		lastActive[id] = float64(i * 60_000)
	}
	// The last tab of its workspace: archiving it opens a shell to keep
	// the workspace, so it frees nothing.
	panes = append(panes, obj("pane_id", "hc:alone", "tab_id", "hc:tbA", "workspace_id", "hc:w2", "agent", "claude"))
	tabs = append(tabs, obj("tab_id", "hc:tbA", "workspace_id", "hc:w2"))
	asleep.Add(obj("pane_id", "hc:alone", "asleep", true, "slept_at", 0.0))
	// Awake: never archived.
	panes = append(panes, obj("pane_id", "hc:awake", "tab_id", "hc:tbB", "workspace_id", "hc:w1", "agent", "claude"))
	tabs = append(tabs, obj("tab_id", "hc:tbB", "workspace_id", "hc:w1"))
	asleep.Add(obj("pane_id", "hc:awake", "asleep", false))
	snap := obj("workspaces", []any{}, "panes", panes, "tabs", tabs)
	r := NewCallRouter(dir, nil, nil, func() (bool, bool) { return true, false }, func() *jsonx.Object { return snap }, func() {})
	calls := &SleepCalls{Router: r, Asleep: asleep, Now: now, Pause: func(int) {}}
	archived = &[]string{}
	ptys = &[2]int{0, 511}
	w = &SleepSweep{
		Calls:    calls,
		Online:   func() bool { return true },
		MaySweep: func() bool { return true },
		Prefs:    func() SleepPrefs { return SleepPrefs{SleepEnabled: true, SleepMinutes: 30} },
		LastActive: func(p *jsonx.Object) (float64, bool) {
			id, _ := p.Val("pane_id").(string)
			at, ok := lastActive[id]
			return at, ok
		},
		Viewed:     func(id string) bool { return id == "hc:t0" },
		AtTerminal: func(id string) bool { return id == "hc:t1" },
		Archive: func(id string) error {
			if id == "hc:t3" {
				return errors.New("tab.close timed out")
			}
			*archived = append(*archived, id)
			ptys[0]--
			return nil
		},
		Ptys: func() (int, int, bool) { return ptys[0], ptys[1], true },
	}
	return w, archived, ptys
}

func TestSweepKeepsPtysFree(t *testing.T) {
	w, archived, ptys := ptySweep(t, 40)
	ptys[0] = 409 // 102 free: nothing to do
	w.Sweep()
	if len(*archived) != 0 {
		t.Fatalf("archived with enough ptys free: %v", *archived)
	}
	ptys[0] = 415
	w.Sweep()
	// Oldest first; t0 is open, t1 typed into, t3 failed to archive.
	if got := strings.Join(*archived, ","); got != "hc:t2,hc:t4,hc:t5,hc:t6,hc:t7,hc:t8" {
		t.Fatalf("archived %s", got)
	}
	*archived = nil
	ptys[0] = 511
	w.Sweep()
	if len(*archived) != PtyFreeMax {
		t.Fatalf("archived %d at once, want at most %d", len(*archived), PtyFreeMax)
	}
	for _, id := range *archived {
		if id == "hc:alone" || id == "hc:awake" || id == "hc:t0" || id == "hc:t1" {
			t.Fatalf("archived %s", id)
		}
	}
}

// Windows: no pty limit and no resting shells, so sleeping chats over the
// limit are archived, oldest first, a batch a sweep (Discord: lwaay).
func TestSweepLimitsSleepingShells(t *testing.T) {
	if asleepMax("windows") != WindowsAsleepMax || asleepMax("darwin") != 0 || asleepMax("linux") != 0 {
		t.Fatal("the limit is for Windows only")
	}
	w, archived, _ := ptySweep(t, 60) // and one alone in its workspace: 61
	w.Ptys = func() (int, int, bool) { return 0, 0, false }
	w.Sweep()
	if len(*archived) != 0 {
		t.Fatalf("archived without a limit: %v", *archived)
	}
	w.AsleepMax = 55
	w.Sweep()
	if got := strings.Join(*archived, ","); got != "hc:t2,hc:t4,hc:t5,hc:t6,hc:t7,hc:t8" {
		t.Fatalf("archived %s", got)
	}
	*archived = nil
	w.AsleepMax = 10
	w.Sweep()
	if len(*archived) != PtyFreeMax {
		t.Fatalf("archived %d in one sweep, want %d", len(*archived), PtyFreeMax)
	}
	*archived = nil
	w.AsleepMax = 61
	w.Sweep()
	if len(*archived) != 0 {
		t.Fatalf("archived within the limit: %v", *archived)
	}
}

func TestFreePtysWithoutAnySleepingChat(t *testing.T) {
	w, archived, _ := ptySweep(t, 0)
	if n := w.FreePtys(8, "test"); n != 0 || len(*archived) != 0 {
		t.Fatalf("freed %d: %v", n, *archived)
	}
}

// ptyHC is a herdr-core whose terminal.run fails for want of a pty until
// `full` runs have failed.
type ptyHC struct {
	mu   sync.Mutex
	full int
	runs int
}

func (h *ptyHC) Call(method string, params any, timeout time.Duration) (any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch method {
	case "hello":
		return obj("features", []any{}), nil
	case "terminal.run":
		h.runs++
		if h.runs <= h.full {
			return nil, &RPCError{Code: "spawn_failed", Message: `cannot start "/bin/zsh": Device not configured (os error 6)`}
		}
		return obj("address", "t9", "state", "live"), nil
	}
	return nil, &RPCError{Code: "method_not_found", Message: method}
}

func (h *ptyHC) Observe(string, int, time.Duration) (CoreScreenRead, error) {
	return CoreScreenRead{}, nil
}

func (h *ptyHC) Type(string, string, int, int, time.Duration) error { return nil }

func ptySource(h *ptyHC) *CoreSource {
	return NewCoreSource(h, CoreSourceOptions{
		Home:       "/nonexistent-home",
		Sleep:      func(int) {},
		AppRunning: func() bool { return true },
		Processes:  func() (*Processes, error) { return &Processes{}, nil },
	})
}

func TestOpenShellFreesPtysAndTriesAgain(t *testing.T) {
	h := &ptyHC{full: 2}
	s := ptySource(h)
	freed := 0
	s.SetOutOfPtys(func() int { freed++; return 8 })
	addr, err := s.openShell("sp1", "/tmp", "")
	if err != nil || addr != "t9" {
		t.Fatalf("openShell = %q, %v", addr, err)
	}
	if freed != 1 || h.runs != 3 {
		t.Fatalf("freed %d times, ran %d", freed, h.runs)
	}
}

func TestOpenShellSaysWhatToDoWhenNoPtyFrees(t *testing.T) {
	h := &ptyHC{full: 100}
	s := ptySource(h)
	s.SetOutOfPtys(func() int { return 0 })
	_, err := s.openShell("sp1", "/tmp", "")
	var re *RPCError
	if !errors.As(err, &re) || !strings.Contains(re.Message, "Archive chats you no longer need") || !strings.Contains(re.Message, "os error 6") {
		t.Fatalf("error = %v", err)
	}
	if h.runs != 1 {
		t.Fatalf("ran %d times with nothing freed", h.runs)
	}
	// Freed, but still none: tried a few times, then the same advice.
	s.SetOutOfPtys(func() int { return 4 })
	h.runs = 0
	_, err = s.openShell("sp1", "/tmp", "")
	if !errors.As(err, &re) || !strings.Contains(re.Message, "Archive chats you no longer need") || h.runs != 6 {
		t.Fatalf("error = %v after %d runs", err, h.runs)
	}
	// Another failure is passed on as it is.
	s.SetOutOfPtys(nil)
	h.full, h.runs = 0, 0
	if _, err := s.openShell("sp1", "/tmp", ""); err != nil {
		t.Fatal(err)
	}
}
