package compaction

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestFinalizeSummaryCases runs the cases electron/compaction-checkpoint.test.ts runs.
func TestFinalizeSummaryCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/checkpoint_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Summary, Previous, Transcript, Want string
		Facts, Rules                              []string
		Restored                                  int
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range cases {
		got, restored := FinalizeSummaryWithTranscript(c.Summary, c.Previous, c.Transcript, c.Facts, c.Rules)
		if got != c.Want || restored != c.Restored {
			t.Errorf("%s: got %d restored\n%s\nwant %d\n%s", c.Name, restored, got, c.Restored, c.Want)
		}
		if again, n := FinalizeSummaryWithTranscript(got, c.Previous, c.Transcript, nil, nil); again != got || n != 0 {
			t.Errorf("%s: not idempotent", c.Name)
		}
	}
}

// TestSummarySectionsMatchTS: the Go list and the TS list are one list, and
// the prompt names every heading in that order.
func TestSummarySectionsMatchTS(t *testing.T) {
	raw, err := os.ReadFile("../../../electron/compaction-checkpoint.ts")
	if err != nil {
		t.Skipf("no TS source: %v", err)
	}
	quoted := make([]string, len(SummarySections))
	for i, s := range SummarySections {
		quoted[i] = "'" + s + "'"
	}
	if !strings.Contains(string(raw), "SUMMARY_SECTIONS = ["+strings.Join(quoted, ", ")+"]") {
		t.Error("SummarySections differs from SUMMARY_SECTIONS")
	}
	for _, p := range []string{Text().System, Text().Update} {
		at := 0
		for _, s := range SummarySections {
			i := strings.Index(p[at:], "\n## "+s+"\n")
			if i < 0 {
				t.Fatalf("prompt lacks ## %s (in order)", s)
			}
			at += i + 1
		}
	}
}

func TestFinalizeSummaryHardCeilings(t *testing.T) {
	var manyRules []string
	for i := range 15 {
		manyRules = append(manyRules, fmt.Sprintf(`- "Note about topic %d with detail"`, i))
	}
	for i := range 20 {
		manyRules = append(manyRules, fmt.Sprintf("- \"Always follow standing rule %d on port `%d`\"", i, 24000+i))
	}
	var manyFacts []string
	for i := range 10 {
		manyFacts = append(manyFacts, fmt.Sprintf("  - Old PR #%d — merged", 100+i))
	}
	for i := range 25 {
		manyFacts = append(manyFacts, fmt.Sprintf("  - Unpinned branch: `feat/u-%d`", i))
	}
	manyFacts = append(manyFacts,
		"  - Pinned worktree: `~/dev/wt/alma-active`",
		"  - Open pane: `w9:p1` (still running)",
	)
	input := strings.Join(append(append([]string{
		"## Active work",
		"- **Original request:** Ship bounded compaction",
		"- **In progress:** Editing `~/dev/wt/alma-active`",
		"- **Hard facts (verbatim):**",
	}, manyFacts...), append([]string{
		"",
		"## Constraints",
	}, append(manyRules, "", "## Decisions", "None", "", "## Context", "None")...)...), "\n")

	out, _ := FinalizeSummary(input, "")
	cBlock := strings.Split(strings.Split(out, "## Constraints\n")[1], "\n\n## Decisions")[0]
	var cLines []string
	cChars := 0
	for _, l := range strings.Split(cBlock, "\n") {
		if strings.HasPrefix(l, "- ") {
			cLines = append(cLines, l)
			cChars += utf8.RuneCountInString(strings.TrimSpace(l))
		}
	}
	if len(cLines) > MaxConstraintsLines || cChars > MaxConstraintsChars {
		t.Fatalf("constraints exceeded cap: lines=%d chars=%d", len(cLines), cChars)
	}
	if !strings.Contains(cBlock, "standing rule 19") || strings.Contains(cBlock, "Note about topic 0") {
		t.Fatalf("unexpected constraint prioritization:\n%s", cBlock)
	}

	fBlock := strings.Split(strings.Split(out, "- **Hard facts (verbatim):**\n")[1], "\n\n## Constraints")[0]
	var fLines []string
	fChars := 0
	for _, l := range strings.Split(fBlock, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "- ") {
			fLines = append(fLines, l)
			fChars += utf8.RuneCountInString(strings.TrimSpace(l))
		}
	}
	if len(fLines) > MaxHardFactsLines || fChars > MaxHardFactsChars {
		t.Fatalf("hard facts exceeded cap: lines=%d chars=%d", len(fLines), fChars)
	}
	if !strings.Contains(fBlock, "~/dev/wt/alma-active") || !strings.Contains(fBlock, "w9:p1") || strings.Contains(fBlock, "Old PR #100") {
		t.Fatalf("unexpected hard facts prioritization:\n%s", fBlock)
	}
}

func TestStripActiveWorkDone(t *testing.T) {
	note := strings.Join([]string{
		"## Active work",
		"- **Original request:** Ship it",
		"- **Done:**",
		"  - Merged PR #900 (`feat/old`)",
		"  - Deployed `0.4.1200`",
		"- **In progress:** Testing `feat/live`",
		"",
		"## Context",
		"- **Done:** unrelated context line",
	}, "\n")
	stripped := StripActiveWorkDone(note)
	if strings.Contains(stripped, "PR #900") || strings.Contains(stripped, "0.4.1200") {
		t.Fatalf("Done items leaked:\n%s", stripped)
	}
	if !strings.Contains(stripped, "Testing `feat/live`") || !strings.Contains(stripped, "unrelated context line") {
		t.Fatalf("live lines stripped:\n%s", stripped)
	}
	if !FactCoveredByAny("- Port `23017`", []string{"- e2e server: `127.0.0.1:23017`"}) ||
		FactCoveredByAny("- Pane `w1:p2`", []string{"- Pane `w1:p20`"}) ||
		!FactCoveredByAny("- Run `12345678`", []string{"- CI: https://github.com/yetone/alma/actions/runs/12345678"}) {
		t.Fatal("FactCoveredByAny boundary mismatch")
	}
	if !RuleCoveredByAny(`- "Always run pnpm for builds" (2026-11-20)`, []string{`- "Always run pnpm for builds." (2026-12-01)`}) ||
		RuleCoveredByAny(`- "Always push to main"`, []string{`- "Never push to main"`}) ||
		RuleCoveredByAny("- \"Listen on `23018` only\"", []string{"- \"Listen on `23017` only\""}) {
		t.Fatal("RuleCoveredByAny guard mismatch")
	}
}

func TestTrimCheckpointBudget(t *testing.T) {
	bloated := strings.Join([]string{
		"## Active work",
		"- **Original request:** Keep compaction bounded",
		"- **Done:**",
		"  - Completed phase 1 " + strings.Repeat("a", 120),
		"  - Completed phase 2 " + strings.Repeat("b", 120),
		"- **In progress:** Auditing `~/dev/wt/live`",
		"- **First next action:** Run `vitest`",
		"- **Hard facts (verbatim):**",
		"  - Finished branch `feat/old` — merged " + strings.Repeat("f", 80),
		"  - Unpinned branch `feat/mid` " + strings.Repeat("u", 80),
		"  - Live worktree: `~/dev/wt/live`",
		"",
		"## Constraints",
		`- "Just an old note without cue" ` + strings.Repeat("n", 80),
		`- "Always use pnpm, never npm"`,
		"",
		"## Decisions",
		"- Decision 1: " + strings.Repeat("d", 140),
		"- Decision 2: " + strings.Repeat("e", 140),
		"",
		"## Context",
		"### Old topic",
		"- Old detail 1 " + strings.Repeat("x", 200),
		"",
		"### Recent topic",
		"- Recent detail 1 " + strings.Repeat("y", 140),
		"- Recent detail 2 " + strings.Repeat("z", 140),
		"",
		"## Extra Legacy Section",
		"- Legacy line " + strings.Repeat("l", 160),
	}, "\n")

	mid := TrimCheckpointToBudget(bloated, func(c string) bool { return len(c) <= len(bloated)-450 })
	if strings.Contains(mid, "Extra Legacy Section") || strings.Contains(mid, "Old detail 1") {
		t.Fatalf("expected extra/old context trimmed:\n%s", mid)
	}
	if !strings.Contains(mid, "Recent detail 2") || !strings.Contains(mid, "Decision 1") || !strings.Contains(mid, "Always use pnpm, never npm") {
		t.Fatalf("unexpectedly over-trimmed:\n%s", mid)
	}

	tight := TrimCheckpointToBudget(bloated, func(c string) bool { return len(c) <= 540 })
	if len(tight) > 540 || strings.Contains(tight, "Decision 1") || strings.Contains(tight, "Completed phase 1") || strings.Contains(tight, "Finished branch `feat/old`") {
		t.Fatalf("tight trim failed (len=%d):\n%s", len(tight), tight)
	}
	if !strings.Contains(tight, "~/dev/wt/live") || !strings.Contains(tight, "Always use pnpm, never npm") {
		t.Fatalf("pinned fact or standing rule lost:\n%s", tight)
	}

	if CheckpointTokenCap(0) != MaxCheckpointTokens || CheckpointTokenCap(4000) != 1500 || CheckpointTokenCap(10000) != 2500 || CheckpointTokenCap(200000) != MaxCheckpointTokens {
		t.Fatal("CheckpointTokenCap mismatch")
	}
	impossible := TrimCheckpointForBudget(bloated, TrimCheckpointForBudgetOpts{
		BodyTokens:         func(s string) int { return (len(s) + 3) / 4 },
		TotalTokens:        func(s string) int { return 50000 + (len(s)+3)/4 },
		OriginalTokenCount: 60000,
		TargetTokenLimit:   10000,
	})
	if impossible != bloated {
		t.Fatalf("expected unchanged summary on impossible total target")
	}
	bodyOverCap := TrimCheckpointForBudget(bloated, TrimCheckpointForBudgetOpts{
		BodyTokens:         func(s string) int { return len(s) * 2 },
		TotalTokens:        func(s string) int { return 50000 + len(s)*2 },
		OriginalTokenCount: 60000,
		TargetTokenLimit:   10000,
	})
	if len(bodyOverCap)*2 > 2500 || !strings.Contains(bodyOverCap, "~/dev/wt/live") || !strings.Contains(bodyOverCap, "Always use pnpm, never npm") {
		t.Fatalf("bodyOverCap failed (len=%d):\n%s", len(bodyOverCap), bodyOverCap)
	}
}
