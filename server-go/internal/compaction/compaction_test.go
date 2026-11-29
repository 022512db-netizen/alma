package compaction

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// tsTemplate is text as it appears inside a TS template literal or a
// single-quoted string: newlines written as \n.
func tsTemplate(t *testing.T, s string) string {
	t.Helper()
	if strings.ContainsAny(s, "`\\'") || strings.Contains(s, "${") {
		t.Fatalf("text needs escaping the check does not model: %.80q", s)
	}
	return strings.ReplaceAll(s, "\n", `\n`)
}

// tsConstTemplate is the value of `const NAME = `...`;` in src: a template
// literal whose only escapes are \`, \\ and \$ and whose only
// substitutions are ${OTHER} constants declared the same way.
func tsConstTemplate(t *testing.T, src, name string) string {
	t.Helper()
	head := "const " + name + " = `"
	i := strings.Index(src, head)
	if i < 0 {
		t.Fatalf("no %s in the TS source", name)
	}
	body := src[i+len(head):]
	var b strings.Builder
	for k := 0; k < len(body); k++ {
		switch c := body[k]; {
		case c == '\\':
			k++
			if k == len(body) || !strings.ContainsRune("`\\$", rune(body[k])) {
				t.Fatalf("%s: an escape the check does not model", name)
			}
			b.WriteByte(body[k])
		case c == '`':
			return b.String()
		case c == '$' && strings.HasPrefix(body[k:], "${"):
			end := strings.IndexByte(body[k:], '}')
			if end < 0 {
				t.Fatalf("%s: unterminated ${", name)
			}
			b.WriteString(tsConstTemplate(t, src, body[k+2:k+end]))
			k += end
		default:
			b.WriteByte(c)
		}
	}
	t.Fatalf("%s: unterminated template", name)
	return ""
}

// TestPromptsMatchTS: compaction_prompts.json is what context-compactor.ts
// has (regenerate with scripts/gen-compaction-prompts.sh).
func TestPromptsMatchTS(t *testing.T) {
	raw, err := os.ReadFile("../../../electron/context-compactor.ts")
	if err != nil {
		t.Skipf("no TS source: %v", err)
	}
	src := string(raw)
	p := Text()
	for name, s := range map[string]string{"COMPACTION_SYSTEM_PROMPT": p.System, "COMPACTION_UPDATE_SYSTEM_PROMPT": p.Update} {
		if tsConstTemplate(t, src, name) != s {
			t.Errorf("%s differs from the TS source", name)
		}
	}
	if !strings.Contains(src, "const MAX_SUMMARY_INPUT_TEXT_LENGTH = 100_000;") {
		t.Error("MAX_SUMMARY_INPUT_TEXT_LENGTH moved")
	}

	i := strings.Index(src, "function buildSummarizationRequest(")
	j := strings.Index(src[i:], "\n}\n")
	if i < 0 || j < 0 {
		t.Fatal("no buildSummarizationRequest")
	}
	// The prompts are template literals joined with +: read them as one.
	build := regexp.MustCompile("`\\s*\\+\\s*`").ReplaceAllString(src[i:i+j], "")
	// Each prompt is its literal pieces in order, the arguments between.
	check := func(name, prompt string, args []string) {
		rest := build
		pieces := []string{prompt}
		for _, a := range []string{previousSlot, formattedSlot, identifiersSlot} {
			var next []string
			for _, piece := range pieces {
				next = append(next, strings.Split(piece, a)...)
			}
			pieces = next
		}
		if len(pieces) != len(args)+1 {
			t.Fatalf("%s: %d slots", name, len(pieces)-1)
		}
		for k, piece := range pieces {
			lit := tsTemplate(t, piece)
			at := strings.Index(rest, lit)
			if at < 0 {
				t.Fatalf("%s: piece %d %.80q not in buildSummarizationRequest", name, k, piece)
			}
			rest = rest[at+len(lit):]
			if k < len(args) {
				if !strings.HasPrefix(rest, args[k]) {
					t.Fatalf("%s: piece %d is not followed by %s", name, k, args[k])
				}
			}
		}
	}
	check("firstPrompt", p.FirstPrompt, []string{"${formattedMessages}", "${identifierChecklist(formattedMessages)}"})
	check("mergePrompt", p.MergePrompt, []string{"${clipForSummary(previousSummary, MAX_SUMMARY_INPUT_TEXT_LENGTH)}", "${formattedMessages}", "${identifierChecklist(formattedMessages)}"})
	if !strings.Contains(build, "instructions: COMPACTION_UPDATE_SYSTEM_PROMPT,") || !strings.Contains(build, "instructions: COMPACTION_SYSTEM_PROMPT,") {
		t.Error("buildSummarizationRequest's instructions moved")
	}

	if !strings.Contains(src, "`${request.instructions}"+tsTemplate(t, p.RetryInstructionsSuffix)+"`,") {
		t.Error("the retry instructions differ")
	}
	if strings.ContainsAny(p.RetryPromptFrom, `\^$.|?*+()[]{}/`) || strings.Contains(p.RetryPromptTo, "$") {
		t.Fatal("the retry rewrite is not a plain string replace")
	}
	if !strings.Contains(src, "request.prompt.replace(/"+p.RetryPromptFrom+"/, '"+tsTemplate(t, p.RetryPromptTo)+"')") {
		t.Error("the retry prompt rewrite differs")
	}
}

func TestSummarizationRequest(t *testing.T) {
	first, ok := SummarizationRequest("USER: hi $1 \x00FORMATTED\x00", "")
	if !ok || first.Instructions != Text().System ||
		first.Prompt != "Here is the full conversation to compact. Produce the <analysis>, then the structured summary exactly as instructed. The conversation continues after your summary — do not conclude it.\n\n<conversation>\nUSER: hi $1 \x00FORMATTED\x00\n</conversation>" {
		t.Fatalf("%+v", first)
	}
	merge, ok := SummarizationRequest("F", "P")
	if !ok || merge.Instructions != Text().Update || !strings.Contains(merge.Prompt, "<previous-summary>\nP\n</previous-summary>\n\n<new-conversation>\nF\n</new-conversation>") ||
		!strings.HasPrefix(merge.Prompt, "Merge the previous summary") {
		t.Fatalf("%+v", merge)
	}
	// generateSummaryText's retry, as context-compactor.test.ts checks it.
	retry := RetryRequest(first)
	if !strings.Contains(retry.Instructions, "Skip the <analysis> block") || !strings.HasPrefix(retry.Instructions, Text().System+"\n\nIMPORTANT:") ||
		!strings.Contains(retry.Prompt, "Skip the <analysis> block and produce only the structured summary") || strings.Contains(retry.Prompt, "Produce the <analysis>") {
		t.Fatalf("%+v", retry)
	}
	if r := RetryRequest(merge); !strings.Contains(r.Prompt, "Skip the <analysis> block and produce only the merged structured summary") {
		t.Fatalf("%q", r.Prompt)
	}
	// A long previous summary is clipped as clipForSummary does.
	long := strings.Repeat("é", MaxSummaryInputTextLength+5)
	r, ok := SummarizationRequest("F", long)
	if !ok || !strings.Contains(r.Prompt, strings.Repeat("é", MaxSummaryInputTextLength)+"\n...[clipped 5 chars]\n</previous-summary>") {
		t.Fatal("not clipped")
	}
}

func TestClipForSummary(t *testing.T) {
	for _, c := range []struct {
		in   string
		max  int
		want string
		ok   bool
	}{
		{"abc", 3, "abc", true},
		{"abcd", 3, "abc\n...[clipped 1 chars]", true},
		{"a😀b", 3, "a😀\n...[clipped 1 chars]", true},
		{"a😀b", 2, "", false}, // JS would cut the pair in half
		{"😀😀", 2, "😀\n...[clipped 2 chars]", true},
	} {
		if got, ok := ClipForSummary(c.in, c.max); got != c.want || ok != c.ok {
			t.Errorf("%q %d: %q %v", c.in, c.max, got, ok)
		}
	}
}

// context-compactor.test.ts describe('extractSummaryBody').
func TestExtractSummaryBody(t *testing.T) {
	s, trunc := ExtractSummaryBody("<analysis>\nthinking...\n</analysis>\n\n## Conversation Summary\n\n### 1. Primary Request and Intent\nX")
	if !strings.HasPrefix(s, "## Conversation Summary") || strings.Contains(s, "thinking...") || trunc {
		t.Fatalf("%q %v", s, trunc)
	}
	if s, trunc := ExtractSummaryBody("  ## Conversation Summary\nX "); s != "## Conversation Summary\nX" || trunc {
		t.Fatalf("%q", s)
	}
	if s, _ := ExtractSummaryBody("<analysis>\nlong\n## Conversation Summary\nY"); s != "## Conversation Summary\nY" {
		t.Fatalf("%q", s)
	}
	if s, trunc := ExtractSummaryBody("<analysis>\n1. walking the messages... 2. more..."); s != "" || !trunc {
		t.Fatalf("%q %v", s, trunc)
	}
	// The JS regex details: /i folds ASCII only, ^ with /m follows \r and
	// U+2028, trim takes U+FEFF but not U+0085.
	if s, _ := ExtractSummaryBody("<ANALYSIS>x</Analysis>\ufeff body \u3000"); s != "body" {
		t.Fatalf("%q", s)
	}
	if s, _ := ExtractSummaryBody("<analysis>x\u2028## A"); s != "## A" {
		t.Fatalf("%q", s)
	}
	if s, _ := ExtractSummaryBody("<analysis>x\r## B"); s != "## B" {
		t.Fatalf("%q", s)
	}
	if s, trunc := ExtractSummaryBody("<analysis>x</analy\u017fis>y"); s != "" || !trunc {
		t.Fatalf("%q", s)
	}
	if s, _ := ExtractSummaryBody("\u0085x\u0085"); s != "\u0085x\u0085" {
		t.Fatalf("%q", s)
	}
}
