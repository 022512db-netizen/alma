// Package agentcrew holds Node's agent-crew bookkeeping for a Task call in
// Go: the summaries and handoff packet of shared/lib/agentCrew.ts and
// registerTaskCrewContext (electron/tools/agentCrewService.ts) on the
// agent_missions, agent_runs and agent_handoffs rows, with the semantics of
// database-sqlite.ts (getOrCreateAgentMission, createAgentHandoff,
// createAgentRun, updateAgentRun, updateAgentHandoff, touchAgentMission,
// refreshAgentMissionStatus).
package agentcrew

import (
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

func isJSSpaceUnit(u uint16) bool { return jsonx.IsJSSpace(rune(u)) }

func trimEndUnits(u []uint16) []uint16 {
	for len(u) > 0 && isJSSpaceUnit(u[len(u)-1]) {
		u = u[:len(u)-1]
	}
	return u
}

// Truncate is truncateAgentCrewText, in UTF-16 units. ok is false when the
// cut would leave half a surrogate pair (Node's JSON would carry a lone
// surrogate escape).
func Truncate(value string, max int) (string, bool) {
	u := utf16.Encode([]rune(value))
	if len(u) <= max {
		return value, true
	}
	end := max - 1
	if end < 0 {
		end = 0
	}
	t := trimEndUnits(u[:end])
	last := -1
	for i := len(t) - 1; i >= 0; i-- {
		if t[i] == '\n' || t[i] == ' ' {
			last = i
			break
		}
	}
	cut := len(t)
	if last >= max*6/10 { // Math.floor(maxLength * 0.6)
		cut = last
	}
	out := trimEndUnits(t[:cut])
	if n := len(out); n > 0 && out[n-1] >= 0xD800 && out[n-1] <= 0xDBFF {
		return "", false
	}
	return string(utf16.Decode(out)) + "…", true
}

// SummarizeText is summarizeAgentCrewText: runs of \s become one space.
func SummarizeText(value string, max int) (string, bool) {
	var b strings.Builder
	space := false
	for _, c := range value {
		if jsonx.IsJSSpace(c) {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(c)
	}
	if space {
		b.WriteByte(' ')
	}
	return Truncate(jsonx.TrimJS(b.String()), max)
}

// SummarizeMarkdown is summarizeAgentCrewMarkdown.
func SummarizeMarkdown(value string, max int) (string, bool) {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	lines := strings.Split(value, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	value = strings.Join(lines, "\n")
	var b strings.Builder
	run := 0
	flush := func() {
		if run >= 3 {
			run = 2
		}
		b.WriteString(strings.Repeat("\n", run))
		run = 0
	}
	for _, c := range value {
		if c == '\n' {
			run++
			continue
		}
		flush()
		b.WriteRune(c)
	}
	flush()
	return Truncate(jsonx.TrimJS(b.String()), max)
}

func trimmedStrings(v any) []any {
	arr, _ := v.([]any)
	out := []any{}
	for _, item := range arr {
		if s, ok := item.(string); ok {
			if s = jsonx.TrimJS(s); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// NormalizePacket is normalizeAgentHandoffPacket(input, fallbackGoal,
// fallbackPrompt): the packet in its key order. ok is false when a summary
// would cut a surrogate pair.
func NormalizePacket(input *jsjson.Object, fallbackGoal, fallbackPrompt string) (*jsjson.Object, bool) {
	get := func(k string) any {
		if input == nil {
			return nil
		}
		v, _ := input.Get(k)
		return v
	}
	goal := jsonx.TrimJS(fallbackGoal)
	if goal == "" {
		goal = "Complete the delegated task."
	}
	if s, ok := get("goal").(string); ok && jsonx.TrimJS(s) != "" {
		goal = jsonx.TrimJS(s)
	}
	deliverable := "Return a concise summary of the work completed and the important outcomes."
	if s, ok := get("deliverable").(string); ok && jsonx.TrimJS(s) != "" {
		deliverable = jsonx.TrimJS(s)
	}
	writeBack := "summary"
	switch s, _ := get("writeBack").(string); s {
	case "artifact", "decision", "patch", "summary":
		writeBack = s
	}
	context := trimmedStrings(get("context"))
	if len(context) == 0 {
		s, ok := SummarizeText(fallbackPrompt, 320)
		if !ok {
			return nil, false
		}
		context = []any{s}
	}
	out := jsjson.NewObject()
	out.Set("goal", goal)
	out.Set("context", context)
	out.Set("constraints", trimmedStrings(get("constraints")))
	out.Set("deliverable", deliverable)
	out.Set("acceptanceCriteria", trimmedStrings(get("acceptanceCriteria")))
	out.Set("artifactRefs", trimmedStrings(get("artifactRefs")))
	out.Set("writeBack", writeBack)
	return out, true
}
