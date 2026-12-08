package app

// c4_haptics.go: trackpad haptics (electron/haptics.ts, src/lib/haptics.ts,
// haptictool/src/main.swift). A tick is a sequence of pulses and delays,
// "weak,30,strong"; generic/alignment/level are NSHapticFeedbackManager's
// patterns, weak/medium/strong the private MTActuator waveforms (falling
// back to alignment / levelChange). macOS plays them (c4_haptics_darwin.go);
// elsewhere every tick is a no-op, as in Electron.
//
// Two callers, as in origin: the settings card plays a preview whenever the
// style or strength changes, and the conversation timeline rail plays one
// detent per marker the pointer crosses (EDC: velocity-adaptive).

import (
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	c4EdcDropMs = 22  // below: the engine saturates, drop the detent
	c4EdcFastMs = 45  // faster: fine light teeth
	c4EdcSlowMs = 150 // slower: the full two-stage engage
)

var c4HapticLadder = []string{"weak", "medium", "strong"}

// c4HapticValid is isValidHapticSequence.
func c4HapticValid(seq string) bool {
	if seq == "" || len(seq) > 64 {
		return false
	}
	for _, tok := range strings.Split(seq, ",") {
		switch tok {
		case "generic", "alignment", "level", "weak", "medium", "strong":
			continue
		}
		if len(tok) < 1 || len(tok) > 3 {
			return false
		}
		for _, r := range tok {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

func c4StepDown(strength string) string {
	for i, s := range c4HapticLadder {
		if s == strength {
			return c4HapticLadder[max(0, i-1)]
		}
	}
	return c4HapticLadder[0]
}

func c4Strength(s string) string {
	switch s {
	case "weak", "medium", "strong":
		return s
	}
	return "strong"
}

// c4ComposeHaptic is composeHapticSequence.
func c4ComposeHaptic(style, strength string) string {
	strength = c4Strength(strength)
	down := c4StepDown(strength)
	switch style {
	case "edc":
		return down + ",25," + strength
	case "double":
		return strength + ",45," + down
	case "engage":
		return down + ",30," + strength
	case "triple":
		return down + ",35," + down + ",35," + strength
	case "soft":
		return "alignment"
	default:
		return strength
	}
}

// c4ComposeEdcCrossing is composeEdcCrossing; "" drops the detent.
func c4ComposeEdcCrossing(strength string, dtMs float64, endStop bool) string {
	strength = c4Strength(strength)
	down := c4StepDown(strength)
	switch {
	case endStop:
		return strength + ",40," + down
	case dtMs < c4EdcDropMs:
		return ""
	case dtMs < c4EdcFastMs:
		return down
	case dtMs < c4EdcSlowMs:
		return strength
	}
	return down + ",25," + strength
}

// c4HapticStep is one pulse of a sequence at its offset.
type c4HapticStep struct {
	at    time.Duration
	pulse string
}

// c4HapticPlan is performSequence's schedule: delays accumulate (each
// clamped to 0…500ms), pulses fire at the running offset.
func c4HapticPlan(seq string) []c4HapticStep {
	var out []c4HapticStep
	off := 0
	for _, tok := range strings.Split(seq, ",") {
		tok = strings.TrimSpace(tok)
		if n, err := strconv.Atoi(tok); err == nil {
			off += min(max(n, 0), 500)
			continue
		}
		if tok != "" {
			out = append(out, c4HapticStep{time.Duration(off) * time.Millisecond, tok})
		}
	}
	return out
}

// c4HapticTestHook, when set (tests), receives each tick instead of the
// engine.
var c4HapticTestHook func(seq string)

// c4HapticTick plays a sequence (hapticTick): an invalid one plays
// "generic", as the IPC handler does.
func c4HapticTick(seq string) {
	if h := c4HapticTestHook; h != nil {
		h(seq)
		return
	}
	if !c4HapticSupported {
		return
	}
	if !c4HapticValid(seq) {
		seq = "generic"
	}
	for _, st := range c4HapticPlan(seq) {
		p := st.pulse
		if st.at == 0 {
			c4HapticPulse(p)
			continue
		}
		time.AfterFunc(st.at, func() { c4HapticPulse(p) })
	}
}

// c4HapticPrefs are the ui.haptics settings with their defaults.
func (a *App) c4HapticPrefs() (enabled bool, style, strength string) {
	enabled, style, strength = true, "edc", "strong"
	if v, ok := a.settingAt("ui.haptics.enabled").(bool); ok {
		enabled = v
	}
	if v, ok := a.settingAt("ui.haptics.style").(string); ok && v != "" {
		style = v
	}
	if v, ok := a.settingAt("ui.haptics.strength").(string); ok && v != "" {
		strength = v
	}
	return
}

// c4HapticPreview is the settings card's preview: each change of the
// style or strength (while enabled) plays the new feel once.
func (a *App) c4HapticPreview(enabled bool, style, strength string) {
	if enabled {
		c4HapticTick(c4ComposeHaptic(style, strength))
	}
}

// c4Ratchet is ConversationTimeline's crossing tracker: one detent per
// marker the pointer moves onto (lastHapticIndexRef, reset when the rail's
// card closes), its speed from the previous crossing (lastCrossAtRef, kept
// for the rail's life).
type c4Ratchet struct {
	last   int // the marker last crossed onto; -1 none
	lastAt time.Time
	y      float32 // the pointer's y on the previous frame over the track
	hasY   bool
}

// c4RatchetFor returns the timeline rail's tracker.
func (a *App) c4RatchetFor() *c4Ratchet {
	s := a.c4S()
	if s.ratchet == nil {
		s.ratchet = &c4Ratchet{last: -1}
	}
	return s.ratchet
}

// cross notes the pointer on marker idx of n at now (idx < 0: the rail
// closed, which forgets the marker) and returns the sequence to play, ""
// for none.
func (r *c4Ratchet) cross(idx, n int, now time.Time, style, strength string) string {
	if idx < 0 || n <= 0 {
		r.last = -1
		return ""
	}
	if idx == r.last {
		return ""
	}
	r.last = idx
	if style != "edc" {
		return c4ComposeHaptic(style, strength)
	}
	dt := math.Inf(1)
	if !r.lastAt.IsZero() {
		dt = float64(now.Sub(r.lastAt)) / float64(time.Millisecond)
	}
	r.lastAt = now
	return c4ComposeEdcCrossing(strength, dt, idx == 0 || idx == n-1)
}

// c4TimelineHaptic is the rail hook (chatview_list.go), every frame:
// pointer is the marker under the pointer on the track (-1 off it) and y
// where the pointer is, open whether the rail's card is still up; its
// closing forgets the marker. Only the pointer's own movement plays a
// detent: when the markers slide under a still pointer (a reply streams
// in, older turns page in) the new marker is taken silently — otherwise a
// pointer resting on a live thread's rail buzzed on every new turn
// (Discord: Blues).
func (a *App) c4TimelineHaptic(pointer int, y float32, open bool, n int, now time.Time) {
	r := a.c4RatchetFor()
	if pointer < 0 {
		r.hasY = false
		if !open && r.last >= 0 {
			r.cross(-1, n, now, "", "")
		}
		return
	}
	still := r.hasY && math.Abs(float64(y-r.y)) < 0.5
	r.y, r.hasY = y, true
	if pointer == r.last {
		return
	}
	if still {
		r.last = pointer
		return
	}
	enabled, style, strength := a.c4HapticPrefs()
	if seq := r.cross(pointer, n, now, style, strength); enabled && seq != "" {
		c4HapticTick(seq)
	}
}
