package turns

import (
	"strings"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// A model can loop inside its reasoning (Gemini, X: Xezn_w): the same
// passage over and over, collapsed out of sight, until the output limit.
// The guard stops the turn when the end of a reasoning part has become one
// passage repeated verbatim. It only reads exact repetition, and only a
// long run of it, so thinking that circles back in its own words is left
// alone. Mirrored by electron/reasoningLoop.ts.
const (
	loopWindow     = 32 << 10 // the tail of the reasoning that is read
	loopNeedle     = 200      // the last bytes, looked for further back
	loopMinSpan    = 4000     // bytes of exact repetition that count as a loop
	loopMinRepeats = 4        // and at least this many copies of the passage
	loopCheckEvery = 512      // bytes of new reasoning between checks
)

// ReasoningLoopMessage is the error the turn fails with: no digits or
// network words, so the retry shell never takes it for a transient error.
const ReasoningLoopMessage = "The model kept repeating the same passage while thinking, so the reply was stopped. Try again, or pick another model."

// reasoningLooping reports whether s ends in one passage repeated
// verbatim: at least loopMinRepeats copies covering loopMinSpan bytes.
func reasoningLooping(s string) bool {
	if len(s) > loopWindow {
		s = s[len(s)-loopWindow:]
	}
	n := len(s)
	if n < loopMinSpan {
		return false
	}
	// The smallest shift at which the last loopNeedle bytes occur again is
	// the passage's length, when there is one.
	needle := s[n-loopNeedle:]
	i := strings.LastIndex(s[:n-1], needle)
	if i < 0 {
		return false
	}
	period := n - loopNeedle - i
	// How far back s keeps that period.
	j := n - period - 1
	for j >= 0 && s[j] == s[j+period] {
		j--
	}
	span := n - (j + 1)
	return span >= loopMinSpan && span >= loopMinRepeats*period
}

// loopGuard watches one stream call's reasoning parts.
type loopGuard struct {
	checked map[int]int // part index → reasoning length at its last check
}

// check returns the turn's error once a streaming reasoning part loops.
func (g *loopGuard) check(parts []ai.UIMessagePart) *nodebridge.TurnError {
	for i := range parts {
		p := &parts[i]
		if p.Type != "reasoning" || p.State != "streaming" || len(p.Text) < loopMinSpan {
			continue
		}
		if g.checked == nil {
			g.checked = map[int]int{}
		}
		if last, ok := g.checked[i]; ok && len(p.Text)-last < loopCheckEvery {
			continue
		}
		g.checked[i] = len(p.Text)
		if reasoningLooping(p.Text) {
			return &nodebridge.TurnError{Message: ReasoningLoopMessage, Name: "ReasoningLoopError"}
		}
	}
	return nil
}
