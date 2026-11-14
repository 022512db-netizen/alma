package acpsession

import (
	"bytes"
	"encoding/json"
	"strconv"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/provider"
)

// acp-replay-budget.ts: a fresh ACP session gets the whole thread flattened
// into one prompt, so the replay is kept within a token budget — the latest
// user message is never touched, older oversized parts are clipped, and if
// that is still too much the oldest turns are left out at a user boundary.

const (
	ReplayWindowShare   = 0.5
	ReplayDefaultWindow = 200_000
	ReplayPartCharCap   = 8_000
)

// ReplayResult is AcpReplayResult; Changed is false when Messages is the
// input itself.
type ReplayResult struct {
	Messages        []ai.ModelMessage
	OmittedMessages int
	ClippedParts    int
	Changed         bool
}

// ReplayBudgetTokens is acpReplayBudgetTokens (0 = unknown window).
func ReplayBudgetTokens(contextWindow int) int {
	w := contextWindow
	if w <= 0 {
		w = ReplayDefaultWindow
	}
	return int(float64(w) * ReplayWindowShare)
}

func isCJK(r rune) bool {
	return r >= 0x4e00 && r <= 0x9fff || r >= 0x3400 && r <= 0x4dbf || r >= 0x3040 && r <= 0x309f || r >= 0x30a0 && r <= 0x30ff || r >= 0xac00 && r <= 0xd7af
}

// EstimateTokens is token-counter's estimateTokensFromText.
func EstimateTokens(s string) int {
	cjk, units := 0, 0
	for _, r := range s {
		if isCJK(r) {
			cjk++
		}
		units += utf16.RuneLen(r)
	}
	return (cjk+1)/2 + (units-cjk+3)/4
}

// jsStringify is JSON.stringify for these values (no HTML escaping).
func jsStringify(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return "null"
	}
	return string(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
}

// jsLen is a JS string's length (UTF-16 units).
func jsLen(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func messageTokens(m ai.ModelMessage) int {
	if !m.HasParts() {
		return EstimateTokens(m.Content) + 4
	}
	return EstimateTokens(jsStringify(m.Parts)) + 4
}

// clipText keeps 70% from the head and the rest from the tail, counted in
// UTF-16 units as JS slices.
func clipText(text string, capChars int) string {
	n := jsLen(text)
	if n <= capChars {
		return text
	}
	u := utf16.Encode([]rune(text))
	head := capChars * 7 / 10
	tail := capChars - head
	return string(utf16.Decode(u[:head])) + "\n…[" + strconv.Itoa(n-capChars) + " characters left out]…\n" + string(utf16.Decode(u[n-tail:]))
}

func clipPart(p ai.ModelPart, capChars int, role string) (ai.ModelPart, bool) {
	switch p.Type {
	case "text", "reasoning":
		if jsLen(p.Text) > capChars {
			p.Text = clipText(p.Text, capChars)
			return p, true
		}
	case "tool-call":
		in := jsStringify(p.Input)
		if jsLen(in) > capChars {
			p.Input = map[string]any{"truncated": clipText(in, capChars)}
			return p, true
		}
	case "tool-result":
		var out any
		if p.Output != nil {
			out = p.Output
		}
		s := jsStringify(out)
		if jsLen(s) > capChars {
			p.Output = &provider.ToolResultOutput{Type: "text", Value: clipText(s, capChars)}
			return p, true
		}
	case "file", "image":
		if role == "tool" {
			return p, false
		}
		mt := p.MediaType
		if mt == "" {
			mt = "file"
		}
		return ai.ModelPart{Type: "text", Text: "[" + mt + " attachment left out of this replay]"}, true
	}
	return p, false
}

func clipMessage(m ai.ModelMessage, capChars int) (ai.ModelMessage, int) {
	if !m.HasParts() {
		if jsLen(m.Content) <= capChars {
			return m, 0
		}
		m.Content = clipText(m.Content, capChars)
		return m, 1
	}
	clipped := 0
	next := make([]ai.ModelPart, len(m.Parts))
	for i, p := range m.Parts {
		out, changed := clipPart(p, capChars, m.Role)
		if changed {
			clipped++
		}
		next[i] = out
	}
	if clipped == 0 {
		return m, 0
	}
	m.Parts = next
	return m, clipped
}

func omittedNote(count int) ai.ModelMessage {
	return ai.UserMessage("[The " + strconv.Itoa(count) + " earliest messages of this conversation were left out to fit the context window.]")
}

// BoundReplayMessages is boundAcpReplayMessages; partCharCap 0 = default.
func BoundReplayMessages(messages []ai.ModelMessage, maxTokens, partCharCap int) ReplayResult {
	unchanged := ReplayResult{Messages: messages}
	lastUser := -1
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			lastUser = i
			break
		}
	}
	if lastUser < 0 {
		return unchanged
	}
	total := 0
	for _, m := range messages {
		total += messageTokens(m)
	}
	if total <= maxTokens {
		return unchanged
	}
	capChars := partCharCap
	if capChars <= 0 {
		capChars = ReplayPartCharCap
	}
	clippedParts := 0
	clipped := make([]ai.ModelMessage, len(messages))
	for i, m := range messages {
		if i == lastUser {
			clipped[i] = m
			continue
		}
		out, n := clipMessage(m, capChars)
		clippedParts += n
		clipped[i] = out
	}
	sizes := make([]int, len(clipped))
	clippedTotal := 0
	for i, m := range clipped {
		sizes[i] = messageTokens(m)
		clippedTotal += sizes[i]
	}
	if clippedTotal <= maxTokens {
		return ReplayResult{Messages: clipped, ClippedParts: clippedParts, Changed: true}
	}
	leadingSystem := 0
	for leadingSystem < lastUser && clipped[leadingSystem].Role == "system" {
		leadingSystem++
	}
	fixed := 0
	for i := 0; i < leadingSystem; i++ {
		fixed += sizes[i]
	}
	for i := lastUser; i < len(sizes); i++ {
		fixed += sizes[i]
	}
	remaining := maxTokens - fixed - messageTokens(omittedNote(len(messages)))
	start, used := lastUser, 0
	for i := lastUser - 1; i >= leadingSystem; i-- {
		used += sizes[i]
		if used > remaining {
			break
		}
		if clipped[i].Role == "user" {
			start = i
		}
	}
	omitted := start - leadingSystem
	if omitted == 0 {
		return ReplayResult{Messages: clipped, ClippedParts: clippedParts, Changed: true}
	}
	out := append(append(append([]ai.ModelMessage{}, clipped[:leadingSystem]...), omittedNote(omitted)), clipped[start:]...)
	return ReplayResult{Messages: out, OmittedMessages: omitted, ClippedParts: clippedParts, Changed: true}
}
