package recorder

// Power and attention pacing (activityRecorderPolicy.ts, 16efcabd5): the
// recorder grabbed the screen every 12s and OCR'd every third kept frame
// whatever the computer was doing: on battery, in Low Power Mode,
// throttled, or with nobody at it for an hour (Discord: Xmegz, ~27% CPU on
// an M1 Pro).

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// PowerState is the power state the timed captures pace by.
type PowerState struct {
	OnBattery, LowPower bool
	// Hot: the OS is throttling the CPU for heat.
	Hot bool
}

// deepIdleMs is DEEP_IDLE_MS: after this long with no input anywhere, the
// timed captures stop until input comes back.
const deepIdleMs = 5 * 60_000

var (
	pmsetBatteryRe  = regexp.MustCompile(`(?i)drawing from 'Battery Power'`)
	pmsetLowPowerRe = regexp.MustCompile(`(?im)^\s*(lowpowermode|powermode)\s+1\b`)
	pmsetSpeedRe    = regexp.MustCompile(`(?i)CPU_Speed_Limit\s*=\s*(\d+)`)
)

// ParsePmset reads `pmset -g batt`, `pmset -g` and `pmset -g therm`.
func ParsePmset(batt, settings, therm string) PowerState {
	hot := false
	if m := pmsetSpeedRe.FindStringSubmatch(therm); m != nil {
		n, err := strconv.ParseFloat(m[1], 64)
		hot = err == nil && n < 100
	}
	return PowerState{
		OnBattery: pmsetBatteryRe.MatchString(batt),
		LowPower:  pmsetLowPowerRe.MatchString(settings),
		Hot:       hot,
	}
}

// capturePace is how hard the recorder may work. Input-driven captures (a
// click, a typing pause, an app switch) always stay: they are what the
// user is doing.
type capturePace struct {
	// timed: run the timed visual-change poll and heartbeat at all.
	timed bool
	// visualStride lets 1 in this many visual-poll ticks through.
	visualStride int
	// ocrStride multiplies ocrEveryN.
	ocrStride int
}

func paceFor(p PowerState, deepIdle bool) capturePace {
	switch {
	case p.LowPower || p.Hot:
		return capturePace{timed: false, visualStride: 1, ocrStride: 3}
	case deepIdle:
		return capturePace{timed: false, visualStride: 1, ocrStride: 1}
	case p.OnBattery:
		return capturePace{timed: true, visualStride: 3, ocrStride: 2}
	}
	return capturePace{timed: true, visualStride: 1, ocrStride: 1}
}

// pace is how hard the timed captures may work now.
func (r *Recorder) pace(now float64) capturePace {
	return paceFor(r.power, r.deepIdle(now))
}

// deepIdle: nobody has touched the computer for deepIdleMs (the display
// has usually slept by then). Needs the system's idle time: with none
// reported (0) it never counts as away.
func (r *Recorder) deepIdle(now float64) bool {
	sysMs := 0.0
	if r.opt.SystemIdle != nil {
		sysMs = r.opt.SystemIdle() * 1000
	}
	if sysMs < deepIdleMs {
		return false
	}
	return !(r.lastInputAt > 0 && now-r.lastInputAt < deepIdleMs)
}

// probePower reads the power state (once a minute while recording).
func (r *Recorder) probePower() {
	probe := r.opt.Power
	if probe == nil {
		return
	}
	r.async(func() {
		ctx, cancel := context.WithTimeout(r.ctx, 20*time.Second)
		defer cancel()
		next := probe(ctx)
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.closed {
			return
		}
		if next != r.power {
			r.logf("[ActivityRecorder] power: battery=%v lowPower=%v throttled=%v", next.OnBattery, next.LowPower, next.Hot)
		}
		r.power = next
	})
}

// HostPower is probePower's reading on goos: pmset on macOS, the
// power_supply class on Linux; nil elsewhere (no limits).
func HostPower(goos string) func(ctx context.Context) PowerState {
	switch goos {
	case "darwin":
		return func(ctx context.Context) PowerState {
			run := func(args ...string) string {
				c, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				out, _ := exec.CommandContext(c, "/usr/bin/pmset", args...).Output()
				return string(out)
			}
			return ParsePmset(run("-g", "batt"), run("-g"), run("-g", "therm"))
		}
	case "linux":
		return func(context.Context) PowerState { return linuxPower("/sys/class/power_supply") }
	}
	return nil
}

// linuxPower: on battery when there is a mains supply and none is online.
func linuxPower(dir string) PowerState {
	read := func(f string) string {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	mains, online := false, false
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if read(e.Name()+"/type") != "Mains" {
			continue
		}
		mains = true
		if read(e.Name()+"/online") == "1" {
			online = true
		}
	}
	return PowerState{OnBattery: mains && !online}
}
