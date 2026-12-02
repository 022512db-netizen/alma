package turns

import (
	"bytes"
	"encoding/json"
	"iter"
	"log"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/yetone/alma/server-go/ai/provider"
)

// runaway-tool-input.ts's: a tool call whose arguments degenerate into one
// short unit repeated without end (a run_script `code` that became "time"
// over and over, 106 KB in fifteen minutes — Discord: Been) is stopped once
// 16 KB of it is one unit: the stream ends there with the call left cut off,
// and AutoContinue asks for it again with the reason. Counted in UTF-16 code
// units where Node is; runes here (the same for anything but astral text).

// runawayWindow is RUNAWAY_WINDOW.
const runawayWindow = 16 * 1024

// runawayMaxPeriod is RUNAWAY_MAX_PERIOD.
const runawayMaxPeriod = 256

const runawayCheckEvery = 1024

// repeatingUnit is repeatingUnit: the unit the last runawayWindow characters
// of text repeat, "" when they are not one unit over and over.
func repeatingUnit(text []rune) string {
	if len(text) < runawayWindow {
		return ""
	}
	s := text[len(text)-runawayWindow:]
outer:
	for p := 1; p <= runawayMaxPeriod; p++ {
		for i := p; i < len(s); i++ {
			if s[i] != s[i-p] {
				continue outer
			}
		}
		return string(s[len(s)-p:])
	}
	return ""
}

// readableUnit is readableUnit: the turn of unit that starts after its
// space or punctuation ("time " for "e tim"), if it has one.
func readableUnit(unit string) string {
	// After whitespace first ("time.sleep(1)\n"), else after punctuation.
	punct := func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(".,;:!?()[]{}\"'`", r) }
	r := []rune(unit)
	for _, isBreak := range []func(rune) bool{unicode.IsSpace, punct} {
		for k := range r {
			turned := append(append([]rune(nil), r[k:]...), r[:k]...)
			if !isBreak(turned[0]) && isBreak(turned[len(turned)-1]) {
				return string(turned)
			}
		}
	}
	return unit
}

var (
	runawayMu      sync.Mutex
	runawayStopped = map[string]string{}
)

// takeRunawayToolInput is takeRunawayToolInput: the unit a call stopped as a
// runaway repeated, once; "" if it wasn't one.
func takeRunawayToolInput(toolCallID string) string {
	if toolCallID == "" {
		return ""
	}
	runawayMu.Lock()
	defer runawayMu.Unlock()
	unit := runawayStopped[toolCallID]
	delete(runawayStopped, toolCallID)
	return unit
}

// quoteUnit is quoteUnit: JSON.stringify of the unit, cut at 40 characters.
func quoteUnit(unit string) string {
	if r := []rune(unit); len(r) > 40 {
		unit = string(r[:40]) + "…"
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(unit)
	return strings.TrimSuffix(b.String(), "\n")
}

// runawayNudge is runawayNudge.
func runawayNudge(tool, unit string) string {
	return "Your previous " + tool + " tool call never ran: its arguments degenerated into " + quoteUnit(unit) + " repeated over and over, so Alma stopped it. Write the call again from the start, with the arguments the task actually needs."
}

// runawayStopMessage is runawayStopMessage.
func runawayStopMessage(tool, unit string, times int) string {
	return "The model's " + tool + " call ran away " + strconv.Itoa(times) + " times in a row: its arguments turned into " + quoteUnit(unit) + " repeated over and over, so Alma stopped the call before it ran. Try again, or try another model."
}

// stopRunawayToolInput is stopRunawayToolInput: src passed through until a
// tool call's arguments are one unit repeated for runawayWindow characters,
// then ended there (stopping src) with that call left open.
func stopRunawayToolInput(src iter.Seq[provider.StreamPart]) iter.Seq[provider.StreamPart] {
	return func(yield func(provider.StreamPart) bool) {
		type input struct {
			text      []rune
			unchecked int
		}
		inputs := map[string]*input{}
		for part := range src {
			switch {
			case part.Type == provider.StreamToolInputDelta && part.ID != "":
				in := inputs[part.ID]
				if in == nil {
					in = &input{}
					inputs[part.ID] = in
				}
				d := []rune(part.Delta)
				in.text = append(in.text, d...)
				if len(in.text) > 2*runawayWindow {
					in.text = append([]rune(nil), in.text[len(in.text)-runawayWindow:]...)
				}
				in.unchecked += len(d)
				if in.unchecked >= runawayCheckEvery {
					in.unchecked = 0
					if repeated := repeatingUnit(in.text); repeated != "" {
						unit := readableUnit(repeated)
						runawayMu.Lock()
						runawayStopped[part.ID] = unit
						runawayMu.Unlock()
						log.Printf("[RunawayToolInput] call %s: its arguments repeat %s for %d characters — stopping the stream", part.ID, quoteUnit(unit), runawayWindow)
						yield(part)
						return
					}
				}
			case part.Type == provider.StreamToolInputEnd && part.ID != "":
				delete(inputs, part.ID)
			}
			if !yield(part) {
				return
			}
		}
	}
}
