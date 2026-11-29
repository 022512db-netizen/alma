// Package compaction is the Go port of electron/context-compactor.ts's
// summary request: the summariser's instructions and prompt
// (buildSummarizationRequest), its output-limit retry (generateSummaryText)
// and the analysis-stripping of its reply (extractSummaryBody). The prompt
// text is compaction_prompts.json, generated from the TS source by
// scripts/gen-compaction-prompts.sh and checked by TestPromptsMatchTS.
package compaction

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

//go:embed compaction_prompts.json
var promptsJSON []byte

// Prompts is compaction_prompts.json.
type Prompts struct {
	System                  string `json:"system"`
	Update                  string `json:"update"`
	FirstPrompt             string `json:"firstPrompt"`
	MergePrompt             string `json:"mergePrompt"`
	RetryInstructionsSuffix string `json:"retryInstructionsSuffix"`
	RetryPromptFrom         string `json:"retryPromptFrom"`
	RetryPromptTo           string `json:"retryPromptTo"`
}

// The placeholders the generator calls buildSummarizationRequest with.
const (
	formattedSlot   = "\x00FORMATTED\x00"
	previousSlot    = "\x00PREVIOUS\x00"
	identifiersSlot = "\x00IDENTIFIERS\x00"
)

// MaxSummaryInputTextLength is MAX_SUMMARY_INPUT_TEXT_LENGTH: the clip
// applied to a previous summary (and to each text part of the transcript).
const MaxSummaryInputTextLength = 100_000

var prompts = func() Prompts {
	var p Prompts
	if err := json.Unmarshal(promptsJSON, &p); err != nil {
		panic("compaction: compaction_prompts.json: " + err.Error())
	}
	return p
}()

// Text is the embedded prompt text.
func Text() Prompts { return prompts }

// Request is a summariser call's instructions (the system prompt) and
// prompt (its one user message), with what the gap pass checks the reply
// against: the transcript the prompt carries ("" for no gap pass) and the
// previous summary a merge folds in.
type Request struct {
	Instructions    string
	Prompt          string
	Transcript      string
	PreviousSummary string
	// Source is the transcript uncapped (SummaryRequest.source; "" =
	// Transcript): the gap pass checks the note against it.
	Source string
}

// GapSource is what the gap pass checks the note against: Source, else
// Transcript.
func (r Request) GapSource() string {
	if r.Source != "" {
		return r.Source
	}
	return r.Transcript
}

// SummarizationRequest is buildSummarizationRequest: the first summary of
// a transcript, or (previousSummary non-empty) the merge of a previous
// summary with what happened after it. ok false: the clipped previous
// summary would split a UTF-16 surrogate pair, which Go strings cannot
// carry as JS does (the caller leaves the compaction to Node).
func SummarizationRequest(formattedMessages, previousSummary string) (Request, bool) {
	if previousSummary != "" {
		prev, ok := ClipForSummary(previousSummary, MaxSummaryInputTextLength)
		if !ok {
			return Request{}, false
		}
		return Request{Instructions: prompts.Update, Prompt: fill(prompts.MergePrompt, map[string]string{previousSlot: prev, formattedSlot: formattedMessages, identifiersSlot: IdentifierChecklist(formattedMessages)}),
			Transcript: formattedMessages, PreviousSummary: previousSummary}, true
	}
	return Request{Instructions: prompts.System, Prompt: fill(prompts.FirstPrompt, map[string]string{formattedSlot: formattedMessages, identifiersSlot: IdentifierChecklist(formattedMessages)}),
		Transcript: formattedMessages}, true
}

// RetryRequest is generateSummaryText's second attempt after the model's
// output limit cut the first: no analysis pass and a hard length cap.
func RetryRequest(r Request) Request {
	return Request{
		Instructions:    r.Instructions + prompts.RetryInstructionsSuffix,
		Prompt:          strings.Replace(r.Prompt, prompts.RetryPromptFrom, prompts.RetryPromptTo, 1),
		Transcript:      r.Transcript,
		PreviousSummary: r.PreviousSummary,
		Source:          r.Source,
	}
}

// fill replaces each slot in template once, never rescanning what it put in.
func fill(template string, values map[string]string) string {
	var b strings.Builder
	for template != "" {
		at, slot := -1, ""
		for s := range values {
			if i := strings.Index(template, s); i >= 0 && (at < 0 || i < at) {
				at, slot = i, s
			}
		}
		if at < 0 {
			b.WriteString(template)
			break
		}
		b.WriteString(template[:at])
		b.WriteString(values[slot])
		template = template[at+len(slot):]
	}
	return b.String()
}

// ClipForSummary is clipForSummary, over UTF-16 code units as JS counts
// them. ok false: the cut would split a surrogate pair.
func ClipForSummary(value string, max int) (string, bool) {
	n := jsLen(value)
	if n <= max {
		return value, true
	}
	units := 0
	for i, r := range value {
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		if units+w > max {
			if units < max {
				return "", false
			}
			return value[:i] + "\n...[clipped " + strconv.Itoa(n-max) + " chars]", true
		}
		units += w
	}
	return value, true
}

func jsLen(s string) int {
	n := 0
	for _, r := range s {
		if r == utf8.RuneError {
			n++
			continue
		}
		n += len(utf16.Encode([]rune{r}))
	}
	return n
}

// ExtractSummaryBody is extractSummaryBody: the summary without the
// <analysis> scratch block; truncatedInAnalysis when the reply was cut off
// inside that block (no summary at all).
func ExtractSummaryBody(raw string) (summary string, truncatedInAnalysis bool) {
	text := jsTrim(raw)
	if i := indexASCIIFold(text, "</analysis>"); i >= 0 {
		return jsTrim(text[i+len("</analysis>"):]), false
	}
	if indexASCIIFold(text, "<analysis>") >= 0 {
		if h := lineStartIndex(text, "## "); h >= 0 {
			return jsTrim(text[h:]), false
		}
		return "", true
	}
	return text, false
}

// indexASCIIFold is a JS /needle/i search (no u flag: only ASCII letters
// fold) for an ASCII needle.
func indexASCIIFold(s, needle string) int {
	lower := func(c byte) byte {
		if 'A' <= c && c <= 'Z' {
			return c + 'a' - 'A'
		}
		return c
	}
outer:
	for i := 0; i+len(needle) <= len(s); i++ {
		for j := 0; j < len(needle); j++ {
			if lower(s[i+j]) != lower(needle[j]) {
				continue outer
			}
		}
		return i
	}
	return -1
}

// lineStartIndex is a JS /^prefix/m search: prefix at the start or after
// a line terminator (\n, \r, U+2028, U+2029).
func lineStartIndex(s, prefix string) int {
	for i := 0; i <= len(s)-len(prefix); {
		if strings.HasPrefix(s[i:], prefix) {
			return i
		}
		j := strings.IndexAny(s[i:], "\n\r\u2028\u2029")
		if j < 0 {
			return -1
		}
		_, w := utf8.DecodeRuneInString(s[i+j:])
		i += j + w
	}
	return -1
}

// Trim is String.prototype.trim (generateSummaryText's retry.text.trim()).
func Trim(s string) string { return jsTrim(s) }

// jsTrim is String.prototype.trim: JS whitespace and line terminators.
func jsTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		switch r {
		case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
			return true
		}
		return r >= 0x2000 && r <= 0x200a
	})
}
