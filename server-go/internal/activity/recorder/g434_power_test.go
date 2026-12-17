package recorder

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// fakePower stands in for pmset and /sys/class/power_supply.
type fakePower struct {
	mu     sync.Mutex
	state  PowerState
	probes int
}

func (f *fakePower) read(context.Context) PowerState {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probes++
	return f.state
}

func (f *fakePower) set(p PowerState) {
	f.mu.Lock()
	f.state = p
	f.mu.Unlock()
}

func TestG434ParsePmset(t *testing.T) {
	ac := "Now drawing from 'AC Power'\n -InternalBattery-0 (id=1)\t100%; charged;\n"
	batt := "Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1)\t80%; discharging;\n"
	for _, c := range []struct {
		batt, settings, therm string
		want                  PowerState
	}{
		{ac, " lowpowermode         0\n", "No thermal warning level has been recorded\n", PowerState{}},
		{batt, " lowpowermode         0\n", "", PowerState{OnBattery: true}},
		{ac, "System-wide power settings:\n lowpowermode         1\n", "", PowerState{LowPower: true}},
		{ac, " powermode            1\n", "", PowerState{LowPower: true}},
		{ac, " powermode            10\n", "", PowerState{}},
		{ac, "", "CPU Power notify\n\tCPU_Scheduler_Limit \t= 100\n\tCPU_Available_CPUs \t= 10\n\tCPU_Speed_Limit \t= 80\n", PowerState{Hot: true}},
		{ac, "", "\tCPU_Speed_Limit \t= 100\n", PowerState{}},
		{"", "", "", PowerState{}},
	} {
		if got := ParsePmset(c.batt, c.settings, c.therm); got != c.want {
			t.Errorf("ParsePmset(%q, %q, %q) = %+v, want %+v", c.batt, c.settings, c.therm, got, c.want)
		}
	}
}

func TestG434PaceFor(t *testing.T) {
	for _, c := range []struct {
		p    PowerState
		deep bool
		want capturePace
	}{
		{PowerState{}, false, capturePace{true, 1, 1}},
		{PowerState{OnBattery: true}, false, capturePace{true, 3, 2}},
		{PowerState{LowPower: true}, false, capturePace{false, 1, 3}},
		{PowerState{Hot: true, OnBattery: true}, false, capturePace{false, 1, 3}},
		{PowerState{}, true, capturePace{false, 1, 1}},
		{PowerState{OnBattery: true}, true, capturePace{false, 1, 1}},
		{PowerState{LowPower: true}, true, capturePace{false, 1, 3}},
	} {
		if got := paceFor(c.p, c.deep); got != c.want {
			t.Errorf("paceFor(%+v, %v) = %+v, want %+v", c.p, c.deep, got, c.want)
		}
	}
}

func TestG434LinuxPower(t *testing.T) {
	write := func(dir, name, typ, online string) {
		d := filepath.Join(dir, name)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(d, "type"), []byte(typ+"\n"), 0o644)
		if online != "" {
			os.WriteFile(filepath.Join(d, "online"), []byte(online+"\n"), 0o644)
		}
	}
	dir := t.TempDir()
	write(dir, "AC", "Mains", "0")
	write(dir, "BAT0", "Battery", "")
	if p := linuxPower(dir); p != (PowerState{OnBattery: true}) {
		t.Fatalf("unplugged: %+v", p)
	}
	write(dir, "AC", "Mains", "1")
	if p := linuxPower(dir); p != (PowerState{}) {
		t.Fatalf("plugged in: %+v", p)
	}
	// A desktop with no mains supply listed is never on battery.
	dir = t.TempDir()
	write(dir, "BAT0", "Battery", "")
	if p := linuxPower(dir); p != (PowerState{}) {
		t.Fatalf("no mains: %+v", p)
	}
	if p := linuxPower(filepath.Join(dir, "missing")); p != (PowerState{}) {
		t.Fatalf("missing dir: %+v", p)
	}
	if HostPower("windows") != nil {
		t.Fatal("windows has no power probe")
	}
}

// TestG434LowPowerPausesTimed: Low Power Mode stops the heartbeat until
// the next probe sees it off; the change is logged once.
func TestG434LowPowerPausesTimed(t *testing.T) {
	fp := &fakePower{state: PowerState{LowPower: true}}
	h := newHarness(t, nil, func(o *Options) { o.Power = fp.read })
	h.r.Start()
	h.settle()
	h.clock.advance(120 * time.Second)
	h.settle()
	if n := h.count(`SELECT COUNT(*) FROM activity_snapshots`); n != 0 || h.scr.shots() != 0 {
		t.Fatalf("heartbeat ran in Low Power Mode: %d rows, %d shots", n, h.scr.shots())
	}
	if !h.logged("[ActivityRecorder] power: battery=false lowPower=true throttled=false") {
		t.Fatal("power change not logged")
	}
	fp.set(PowerState{})
	h.clock.advance(60 * time.Second) // the next probe
	h.settle()
	h.clock.advance(120 * time.Second)
	h.settle()
	if n := h.count(`SELECT COUNT(*) FROM activity_snapshots WHERE trigger='heartbeat'`); n != 1 {
		t.Fatalf("heartbeat after Low Power Mode off: %d", n)
	}
	// Input-driven captures were never paused.
	fp.set(PowerState{LowPower: true})
	h.clock.advance(70 * time.Second) // the probe, and clear of the debounce
	h.settle()
	h.scr.set(color.RGBA{30, 30, 30, 255}, image.Rect(0, 0, 900, 500))
	h.input("app_focus", "bundleId", "com.apple.Safari", "appName", "Safari")
	if n := h.count(`SELECT COUNT(*) FROM activity_snapshots WHERE trigger='app_focus'`); n != 1 {
		t.Fatalf("app switch capture in Low Power Mode: %d", n)
	}
	h.r.Stop()
	fp.mu.Lock()
	probes := fp.probes
	fp.mu.Unlock()
	h.clock.advance(5 * time.Minute)
	h.settle()
	fp.mu.Lock()
	defer fp.mu.Unlock()
	if fp.probes != probes {
		t.Fatal("power probed after Stop")
	}
}

// TestG434Away: with nobody at the computer for the idle threshold (60s
// here) the timed captures stop: the heartbeat neither opens a session nor
// takes a picture. Recent input (the recorder's own) keeps them going.
func TestG434Away(t *testing.T) {
	var mu sync.Mutex
	idle := 0.0
	h := newHarness(t, nil, func(o *Options) {
		o.SystemIdle = func() float64 { mu.Lock(); defer mu.Unlock(); return idle }
	})
	h.r.Start()
	h.settle()
	for _, away := range []float64{90, 600} {
		mu.Lock()
		idle = away
		mu.Unlock()
		h.clock.advance(120 * time.Second)
		h.settle()
		if h.scr.shots() != 0 || h.count(`SELECT COUNT(*) FROM activity_sessions`) != 0 {
			t.Fatalf("heartbeat while away %vs: %d shots, %d sessions", away, h.scr.shots(), h.count(`SELECT COUNT(*) FROM activity_sessions`))
		}
	}
	// Touched half a minute ago: present.
	mu.Lock()
	idle = 30
	mu.Unlock()
	h.clock.advance(120 * time.Second)
	h.settle()
	if n := h.count(`SELECT COUNT(*) FROM activity_snapshots WHERE trigger='heartbeat'`); n != 1 {
		t.Fatalf("heartbeat at 30s idle: %d", n)
	}
	// The system says away, but the recorder saw input 10s ago.
	mu.Lock()
	idle = 600
	mu.Unlock()
	h.clock.advance(110 * time.Second)
	h.r.mu.Lock()
	h.r.lastInputAt = float64(h.clock.Now().UnixMilli())
	h.r.mu.Unlock()
	h.clock.advance(10 * time.Second)
	h.settle()
	if n := h.count(`SELECT COUNT(*) FROM activity_snapshots WHERE trigger='heartbeat'`); n != 2 {
		t.Fatalf("heartbeat with recent input: %d", n)
	}
	// An idle threshold past deepIdleMs is capped there.
	h.r.mu.Lock()
	h.r.cfg.idleThreshold = 3_600_000
	now := float64(h.clock.Now().UnixMilli())
	h.r.lastInputAt = 0
	mu.Lock()
	idle = 301
	mu.Unlock()
	away := h.r.userAway(now)
	h.r.mu.Unlock()
	if !away {
		t.Fatal("5 minutes idle is away whatever the threshold")
	}
}

// TestG434BatteryStride: on battery the visual poll lets one tick in three
// through.
func TestG434BatteryStride(t *testing.T) {
	fp := &fakePower{state: PowerState{OnBattery: true}}
	h := newHarness(t, func(c *jsonx.Object) {
		c.Set("visualCheckIntervalMs", 10000.0)
		c.Set("heartbeatIntervalMs", 3600000.0)
	}, func(o *Options) { o.Power = fp.read })
	h.r.Start()
	h.settle()
	var at []int
	for tick := 1; tick <= 9; tick++ {
		before := h.scr.shots()
		h.clock.advance(10 * time.Second)
		h.settle()
		if h.scr.shots() != before {
			at = append(at, tick)
		}
	}
	if fmt.Sprint(at) != "[3 6 9]" {
		t.Fatalf("visual ticks on battery %v, want [3 6 9]", at)
	}
}

// TestG434OcrPace: an unchanged heartbeat frame is not read again, and on
// battery OCR runs on every second kept frame.
func TestG434OcrPace(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.r.Start()
	h.settle()
	h.clock.advance(120 * time.Second)
	h.settle()
	h.clock.advance(120 * time.Second)
	h.settle()
	if n := h.count(`SELECT COUNT(*) FROM activity_snapshots WHERE trigger='heartbeat'`); n != 2 {
		t.Fatalf("heartbeat rows: %d", n)
	}
	if n := h.count(`SELECT COUNT(*) FROM activity_ocr_frames`); n != 1 {
		t.Fatalf("unchanged heartbeat OCR'd again: %d", n)
	}

	fp := &fakePower{state: PowerState{OnBattery: true}}
	h = newHarness(t, func(c *jsonx.Object) { c.Set("snapshotDebounceMs", 0.0) }, func(o *Options) { o.Power = fp.read })
	h.r.Start()
	h.settle()
	for i := 0; i < 4; i++ {
		h.scr.set(color.RGBA{30, 30, 30, 255}, image.Rect(0, 0, 200*(i+1), 100*(i+1)))
		h.clock.advance(4 * time.Second)
		h.input("app_focus", "bundleId", fmt.Sprintf("app.%d", i), "appName", fmt.Sprintf("App %d", i))
		h.settle()
	}
	if n := h.count(`SELECT COUNT(*) FROM activity_snapshots`); n != 4 {
		t.Fatalf("snapshots: %d", n)
	}
	if n := h.count(`SELECT COUNT(*) FROM activity_ocr_frames`); n != 2 {
		t.Fatalf("OCR on battery: %d frames, want 2", n)
	}
}
