package herdr

import (
	"reflect"
	"strings"
	"testing"
)

func queuedBashScreen(queue, detail, command string) string {
	title := " Bash command · from the general-purpose agent"
	if queue != "" {
		pad := max(1, 71-len([]rune(title))-len([]rune(queue)))
		title += strings.Repeat(" ", pad) + queue
	}
	lines := []string{
		"✻ Waiting for 16 background agents to finish",
		"",
		strings.Repeat("─", 71),
		title,
	}
	if detail != "" {
		lines = append(lines, " "+detail)
	}
	lines = append(lines,
		strings.Repeat("╌", 71),
		" │ "+command,
		strings.Repeat("╌", 71),
		" This shell -c script runs rm and could not be checked",
		"",
		" Do you want to proceed?",
		" ❯ 1. Yes",
		"   2. No",
		"",
		" Esc to cancel · Tab to amend · ctrl+x ctrl+k twice to stop backgroun…",
	)
	return strings.Join(lines, "\n")
}

func TestPromptQueueHeaderAndDetail(t *testing.T) {
	// Real Claude Code layout: right-aligned "5 of 16" fills row 0 to the
	// panel's width, with the description on row 1. Row 1 must stay in Detail
	// rather than being unwrapped onto Title.
	screen := queuedBashScreen(
		"5 of 16",
		"Rerun the four red files on main and head",
		`cd ~/dev/wt/magpie-provlink-break && git checkout -q -- . && echo ok`,
	)
	p := ParsePrompt(screen)
	if p == nil || p.Context == nil {
		t.Fatalf("parsed prompt = %+v", p)
	}
	if p.Context.Title != "Bash command · from the general-purpose agent" {
		t.Fatalf("title = %q", p.Context.Title)
	}
	if p.Context.Queue != "5 of 16" || p.QueuePos() != 5 {
		t.Fatalf("queue = %q pos = %d", p.Context.Queue, p.QueuePos())
	}
	if !reflect.DeepEqual(p.Context.Detail, []string{"Rerun the four red files on main and head"}) {
		t.Fatalf("detail = %q", p.Context.Detail)
	}
	if p.Cursor != 0 || len(p.Options) != 2 || p.Options[0].Label != "Yes" {
		t.Fatalf("options = %+v cursor = %d", p.Options, p.Cursor)
	}

	// Narrow panel where only one space separates the source and "5 of 16"
	// at the panel's right edge still extracts the queue counter.
	narrowTitle := " Bash command · from the general-purpose agent 5 of 16"
	narrowRule := strings.Repeat("─", len([]rune(narrowTitle))+1)
	narrowDash := strings.Repeat("╌", len([]rune(narrowTitle))+1)
	narrow := strings.Join([]string{
		narrowRule,
		narrowTitle,
		" Rerun four files",
		narrowDash,
		" │ echo hi",
		narrowDash,
		"",
		" Do you want to proceed?",
		" ❯ 1. Yes",
		"   2. No",
	}, "\n")
	pn := ParsePrompt(narrow)
	if pn == nil || pn.Context == nil || pn.Context.Queue != "5 of 16" || pn.Context.Title != "Bash command · from the general-purpose agent" {
		t.Fatalf("narrow context = %+v", pn)
	}

	// Plain prose ending in "N of M" well before the right edge is not a queue counter.
	plain := strings.Join([]string{
		strings.Repeat("─", 71),
		" Step 2 of 5",
		" Run check",
		strings.Repeat("╌", 71),
		" │ echo check",
		strings.Repeat("╌", 71),
		"",
		" Do you want to proceed?",
		" ❯ 1. Yes",
		"   2. No",
	}, "\n")
	pp := ParsePrompt(plain)
	if pp == nil || pp.Context == nil || pp.Context.Queue != "" || pp.Context.Title != "Step 2 of 5" {
		t.Fatalf("plain title falsely split: %+v", pp.Context)
	}
}

func TestQueuedAsksAreTold(t *testing.T) {
	a := mustPrompt(t, queuedBashScreen("1 of 4", "Prepare check dir 1", "mkdir -p ~/scratch/check-1 && ls ~/scratch/check-1"))
	again := mustPrompt(t, queuedBashScreen("1 of 4", "Prepare check dir 1", "mkdir -p ~/scratch/check-1 && ls ~/scratch/check-1"))
	b := mustPrompt(t, queuedBashScreen("2 of 4", "Prepare check dir 2", "mkdir -p ~/scratch/check-1 && ls ~/scratch/check-1/old"))
	if !IsSameQuestion(a, b) {
		t.Fatal("queued prompts share the same question and options")
	}
	if IsSameAsk(a, b) {
		t.Fatal("next queued prompt with different command must not be the same ask")
	}
	if !IsSameAsk(a, again) {
		t.Fatal("same queued prompt read again must be the same ask")
	}

	// Total queue count growing (5 of 16 -> 5 of 21) is still the same ask,
	// while SamePrompt notices so the UI updates the counter badge.
	p5of16 := mustPrompt(t, queuedBashScreen("5 of 16", "Run check", "rm -rf /tmp/run-a"))
	p5of21 := mustPrompt(t, queuedBashScreen("5 of 21", "Run check", "rm -rf /tmp/run-a"))
	if !IsSameAsk(p5of16, p5of21) {
		t.Fatal("total queue growth (5 of 16 -> 5 of 21) must stay the same ask")
	}
	if SamePrompt(p5of16, p5of21) {
		t.Fatal("SamePrompt should reflect queue total update")
	}

	// Two consecutive background agents asking the exact same command are
	// still separated by their queue position (5 of 16 vs 6 of 16).
	p6of16 := mustPrompt(t, queuedBashScreen("6 of 16", "Run check", "rm -rf /tmp/run-a"))
	if IsSameAsk(p5of16, p6of16) {
		t.Fatal("consecutive queue positions with identical command must be distinct asks")
	}

	// First prompt becoming numbered when a second agent queues up (none -> 1 of 2)
	// stays the same ask, while advancing to 2 of 2 does not.
	pSingle := mustPrompt(t, queuedBashScreen("", "Run check", "rm -rf /tmp/run-a"))
	p1of2 := mustPrompt(t, queuedBashScreen("1 of 2", "Run check", "rm -rf /tmp/run-a"))
	p2of2 := mustPrompt(t, queuedBashScreen("2 of 2", "Run check", "rm -rf /tmp/run-a"))
	if !IsSameAsk(pSingle, p1of2) {
		t.Fatal("unnumbered -> 1 of 2 with same command must stay the same ask")
	}
	if IsSameAsk(pSingle, p2of2) {
		t.Fatal("unnumbered -> 2 of 2 must be a new ask")
	}

	// Unaligned vs aligned with the matching Bash call stays the same ask,
	// and never matches a different queued command.
	call := ToolCall{
		ID:   "t1",
		Name: "Bash",
		Input: map[string]any{
			"command":     "mkdir -p ~/scratch/check-1 && ls ~/scratch/check-1 && echo ready",
			"description": "Prepare check dir 1",
		},
	}
	aligned := AlignPrompt(a, []ToolCall{call})
	if aligned.Context == nil || !aligned.Context.FromCall {
		t.Fatalf("aligned = %+v", aligned.Context)
	}
	if !IsSameAsk(aligned, again) {
		t.Fatal("aligned prompt must match unaligned screen read of same ask")
	}
	if IsSameAsk(aligned, b) {
		t.Fatal("aligned prompt must not match next queued ask")
	}

	// Non-command (Raw) queued prompts tolerate total growth (5 of 16 -> 5 of 21)
	// and separate queue positions (5 of 16 -> 6 of 16).
	rawScreen := func(queue, body string) string {
		title := " Edit file · from the general-purpose agent"
		pad := max(1, 71-len([]rune(title))-len([]rune(queue)))
		return strings.Join([]string{
			strings.Repeat("─", 71),
			title + strings.Repeat(" ", pad) + queue,
			" " + body,
			"",
			" Do you want to proceed?",
			" ❯ 1. Yes",
			"   2. No",
		}, "\n")
	}
	r5of16 := mustPrompt(t, rawScreen("5 of 16", "src/foo.ts"))
	r5of21 := mustPrompt(t, rawScreen("5 of 21", "src/foo.ts"))
	r6of16 := mustPrompt(t, rawScreen("6 of 16", "src/foo.ts"))
	if !IsSameAsk(r5of16, r5of21) {
		t.Fatal("raw context must treat total queue growth as same ask")
	}
	if IsSameAsk(r5of16, r6of16) {
		t.Fatal("raw context must separate queue positions")
	}
}

func TestAlignPromptSharedPrefixParallelSubagents(t *testing.T) {
	prefix := "cd ~/dev/wt/magpie-provlink-break && "
	cmdA := prefix + "git checkout -q -- . && rm -rf /tmp/run-a"
	cmdB := prefix + "git diff --stat && rm -rf /tmp/run-b"
	screenA := mustPrompt(t, queuedBashScreen("5 of 16", "Agent A", cmdA))

	// Only subagent B's call is present, sharing >24 unspaced prefix runes:
	// AlignPrompt must not overwrite screenA's command with cmdB.
	unmatched := AlignPrompt(screenA, []ToolCall{
		{ID: "b", Name: "Bash", Input: map[string]any{"command": cmdB, "description": "Agent B"}},
	})
	if unmatched.Context.FromCall || *unmatched.Context.Command != cmdA {
		t.Fatalf("falsely aligned onto sibling subagent: fromCall=%v cmd=%q", unmatched.Context.FromCall, *unmatched.Context.Command)
	}

	// When both calls are present, AlignPrompt picks cmdA even when cmdB is newer in the slice.
	matched := AlignPrompt(screenA, []ToolCall{
		{ID: "a", Name: "Bash", Input: map[string]any{"command": cmdA, "description": "Agent A full"}},
		{ID: "b", Name: "Bash", Input: map[string]any{"command": cmdB, "description": "Agent B"}},
	})
	if !matched.Context.FromCall || *matched.Context.Command != cmdA {
		t.Fatalf("aligned wrong call: fromCall=%v cmd=%q", matched.Context.FromCall, *matched.Context.Command)
	}
	if matched.Context.Queue != "5 of 16" {
		t.Fatalf("AlignPrompt dropped Queue: %q", matched.Context.Queue)
	}
}
