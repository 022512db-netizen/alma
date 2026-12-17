package turns

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/compaction"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// testdata/c5_ui_fixture.json is Node's compactContext / fallbackCompaction
// (electron/context-compactor.ts, streamText mocked, Date.now pinned to
// 1767225600000, archive off) on the scenarios below: what each summariser
// call got and what it returned. Go must give the same calls and, rebuilt as
// Node rebuilds a UICompactResult, the same result.
func TestUICompactionMatchesNode(t *testing.T) {
	raw, err := os.ReadFile("testdata/c5_ui_fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	fx, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	defer func(f func() time.Time) { uiNow = f }(uiNow)
	uiNow = func() time.Time { return time.UnixMilli(1767225600000) }
	for _, sv := range fx.([]any) {
		sc := sv.(*jsonx.Object)
		name := jsonx.ToString(sc.Val("name"))
		t.Run(name, func(t *testing.T) {
			msgs := sc.Val("messages").([]any)
			in := &UICompactInput{
				Messages: msgs, SystemPrompt: jsonx.ToString(sc.Val("systemPrompt")), Target: 100000,
				KeepTurns: jsonx.ToNumber(sc.Val("keep")), LogPrefix: "[AutoCompact]",
			}
			if v, ok := sc.Get("target"); ok {
				in.Target = jsonx.ToNumber(v)
			}
			var res *UICompactResult
			m := &summaryModel{}
			for _, rv := range sc.Val("replies").([]any) {
				r := rv.(*jsonx.Object)
				if e, ok := r.Get("error"); ok {
					m.replies = append(m.replies, summaryReply{err: errors.New(jsonx.ToString(e))})
				} else {
					m.replies = append(m.replies, summaryReply{text: jsonx.ToString(r.Val("text")), finish: "stop"})
				}
			}
			if len(m.replies) == 0 {
				m.replies = []summaryReply{{err: errors.New("no reply scripted")}}
			}
			if sc.Val("fallback") == true {
				fb, err := planUIFallback(in, in.KeepTurns)
				if err != nil {
					t.Fatal(err)
				}
				res = fb.run()
			} else {
				pl, err := planUICompaction(in)
				if err != nil {
					t.Fatal(err)
				}
				res = pl.run(context.Background(), func(ctx context.Context, req compaction.Request) (string, error) {
					return generateSummaryText(ctx, m, req)
				})
			}

			prompts := sc.Val("prompts").([]any)
			if sc.Val("fallback") == true {
				m.calls = nil
			}
			if len(m.calls) != len(prompts) {
				t.Fatalf("%d summariser calls, Node made %d", len(m.calls), len(prompts))
			}
			for i, pv := range prompts {
				p := pv.(*jsonx.Object)
				system, user := promptText(m.calls[i])
				if system != jsonx.ToString(p.Val("instructions")) {
					t.Errorf("call %d instructions differ:\n go   %q\n node %q", i, system, p.Val("instructions"))
				}
				if user != jsonx.ToString(p.Val("prompt")) {
					t.Errorf("call %d prompt differs:\n go   %q\n node %q", i, user, p.Val("prompt"))
				}
			}

			want := sc.Val("result").(*jsonx.Object)
			got := rebuildUIResult(t, res, msgs)
			for _, k := range want.Keys() {
				w := jsonx.MarshalString(want.Val(k))
				g := jsonx.MarshalString(got.Val(k))
				if w != g {
					t.Errorf("%s differs:\n go   %s\n node %s", k, g, w)
				}
			}
			for _, k := range got.Keys() {
				if !want.Has(k) {
					t.Errorf("go has %s, node does not", k)
				}
			}
		})
	}
}

// rebuildUIResult is electron/server.ts goCompactTurnStart's rebuild.
func rebuildUIResult(t *testing.T, res *UICompactResult, msgs []any) *jsonx.Object {
	t.Helper()
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonx.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	o := v.(*jsonx.Object)
	var compacted []any
	for _, h := range o.Val("head").([]any) {
		compacted = append(compacted, h)
	}
	if res.Keep.TurnUser != nil {
		compacted = append(compacted, msgs[*res.Keep.TurnUser])
	}
	if s := res.Keep.Split; s != nil {
		cut := msgs[s.Index].(*jsonx.Object).Clone()
		cut.Set("parts", cut.Val("parts").([]any)[s.FromPart:])
		compacted = append(compacted, cut)
	}
	compacted = append(compacted, msgs[res.Keep.From:]...)
	out := jsonx.NewObject()
	out.Set("summary", res.Summary)
	if compacted == nil {
		compacted = []any{}
	}
	out.Set("compactedMessages", compacted)
	if res.HasSummaryMessage {
		out.Set("summaryMessage", compacted[0])
	}
	for _, k := range []string{"originalTokenCount", "compactedTokenCount", "compactedMessageCount", "compactedMessageIds", "partialCompactions", "success", "error"} {
		if val, ok := o.Get(k); ok {
			out.Set(k, val)
		}
	}
	return out
}

func TestTurnStartOutcome(t *testing.T) {
	fbIn := &UICompactInput{Messages: c4Msgs(t, `[
		{"id":"u0","role":"user","parts":[{"type":"text","text":"one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one"}]},
		{"id":"a0","role":"assistant","parts":[{"type":"text","text":"reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply"}]},
		{"id":"u1","role":"user","parts":[{"type":"text","text":"two"}]}
	]`), KeepTurns: 1}
	fb, err := planUIFallback(fbIn, 1)
	if err != nil {
		t.Fatal(err)
	}
	ok := &UICompactResult{Success: true, CompactedMessageCount: 2, OriginalTokenCount: 100, CompactedTokenCount: 40}
	if turnStartOutcome(ok, fb) != ok {
		t.Fatal("an effective summary is kept")
	}
	failed := &UICompactResult{Success: false, OriginalTokenCount: 100, CompactedTokenCount: 100}
	if turnStartOutcome(failed, fb) != failed {
		t.Fatal("a failure is returned as it is")
	}
	none := &UICompactResult{Success: true}
	if turnStartOutcome(none, fb) != none {
		t.Fatal("nothing compacted is returned as it is")
	}
	ineffective := &UICompactResult{Success: true, CompactedMessageCount: 2, OriginalTokenCount: 100, CompactedTokenCount: 120}
	em := turnStartOutcome(ineffective, fb)
	if em == nil || em == ineffective || em.CompactedMessageCount != 2 || em.CompactedTokenCount >= em.OriginalTokenCount {
		t.Fatalf("an ineffective summary falls back to the truncation: %+v", em)
	}
	single := &UICompactInput{Messages: c4Msgs(t, `[{"id":"u0","role":"user","parts":[{"type":"text","text":"only"}]}]`), KeepTurns: 1}
	fb, _ = planUIFallback(single, 1)
	if got := turnStartOutcome(ineffective, fb); got != nil {
		t.Fatalf("no reduction possible is null: %+v", got)
	}
}

func TestCompactTurnStartRefuses(t *testing.T) {
	r := &Runner{}
	if _, ok := r.CompactTurnStart("t", json.RawMessage(`{}`)); ok {
		t.Fatal("a runner without a model factory refuses")
	}
	t.Setenv("ALMA_NODE_COMPACT_TURNSTART", "1")
	if _, ok := r.CompactTurnStart("t", json.RawMessage(`{}`)); ok {
		t.Fatal("kill switch")
	}
}

func TestUICompactionTrimsOversizedCheckpoint(t *testing.T) {
	var contextBlocks []string
	for i := range 45 {
		contextBlocks = append(contextBlocks, fmt.Sprintf("### Topic %d\n- Detailed background note %d: %s", i, i, strings.Repeat("verbose architectural context ", 35)))
	}
	var decisions []string
	for i := range 25 {
		decisions = append(decisions, fmt.Sprintf("- Decision %d — historical rationale %s", i, strings.Repeat("explained in length ", 12)))
	}
	bloated := strings.Join([]string{
		"## Active work",
		`- **Original request:** "fix compaction growth"`,
		"- **Done:**",
		"  - Verified initial reproduction",
		"- **In progress:** validating branch `feat/compact-budget`",
		"- **Not done (priority order):**",
		"  1. P0 finish Go parity tests",
		"- **Promised, not yet delivered:** None",
		"- **Waiting on:** None",
		"- **First next action:** `go test ./internal/turns`",
		"- **Hard facts (verbatim):**",
		"  - Branch: `feat/compact-budget`",
		"  - Worktree: `~/dev/wt/alma-compact-growth`",
		"",
		"## Constraints",
		`- "始终用中文回复，不要省略硬事实"`,
		"",
		"## Decisions",
		strings.Join(decisions, "\n"),
		"",
		"## Context",
		strings.Join(contextBlocks, "\n\n"),
	}, "\n")

	msgs := c4Msgs(t, fmt.Sprintf(`[
		{"id":"u1","role":"user","parts":[{"type":"text","text":%q}]},
		{"id":"a1","role":"assistant","parts":[{"type":"text","text":%q}]},
		{"id":"u2","role":"user","parts":[{"type":"text","text":%q}]},
		{"id":"a2","role":"assistant","parts":[{"type":"text","text":%q}]},
		{"id":"u3","role":"user","parts":[{"type":"text","text":"Continue verifying feat/compact-budget"}]},
		{"id":"a3","role":"assistant","parts":[{"type":"text","text":"On it."}]}
	]`,
		"Old context turn 1: "+strings.Repeat("long debugging output ", 260),
		"Reply 1: "+strings.Repeat("analysis details ", 260),
		"Old context turn 2: "+strings.Repeat("more logs ", 260),
		"Reply 2: "+strings.Repeat("findings ", 260),
	))
	in := &UICompactInput{
		Messages:     msgs,
		SystemPrompt: "system",
		Target:       12_000,
		KeepTurns:    1,
		LogPrefix:    "[AutoCompact]",
	}
	pl, err := planUICompaction(in)
	if err != nil {
		t.Fatal(err)
	}
	res := pl.run(context.Background(), func(context.Context, compaction.Request) (string, error) {
		return bloated, nil
	})
	if !res.Success {
		t.Fatalf("unexpected failure: %s", res.Error)
	}
	if res.CompactedTokenCount >= res.OriginalTokenCount {
		t.Fatalf("expected compacted tokens < original: %d >= %d", res.CompactedTokenCount, res.OriginalTokenCount)
	}
	body := compaction.StripArchiveBlocks(res.Summary)
	if got, capTok := estimateTextTokens(body), compaction.CheckpointTokenCap(in.Target); got > capTok {
		t.Fatalf("summary body tokens %d > cap %d", got, capTok)
	}
	for _, want := range []string{"feat/compact-budget", "~/dev/wt/alma-compact-growth", `"始终用中文回复，不要省略硬事实"`} {
		if !strings.Contains(res.Summary, want) {
			t.Errorf("summary missing %q", want)
		}
	}
	if strings.Contains(res.Summary, "### Topic 0") {
		t.Errorf("oldest context topic should have been trimmed")
	}
}

func TestUICompactionRepeatedRoundsStayBounded(t *testing.T) {
	archiveRoot := t.TempDir()
	threadID := "thread-growth-14"
	target := 16_000.0
	var current []any
	var lastSummary string

	for round := 1; round <= 14; round++ {
		var retiredBranch string
		if round > 1 {
			retiredBranch = fmt.Sprintf("feat/round-%02d", round-1)
		}
		liveBranch := fmt.Sprintf("feat/round-%02d", round)
		var roundFacts []string
		for k := range 4 {
			roundFacts = append(roundFacts, fmt.Sprintf("  - R%d handle %d: `id-r%02d-k%d`", round, k, round, k))
		}
		var roundConstraints []string
		for k := range 3 {
			roundConstraints = append(roundConstraints, fmt.Sprintf(`- "必须遵守第 %d 轮规则 %d，不得跳过检查"`, round, k))
		}
		doneLine := "- **Done:** None"
		if retiredBranch != "" {
			doneLine = fmt.Sprintf("- **Done:** Merged and retired `%s`", retiredBranch)
		}
		summaryBody := strings.Join(append(append([]string{
			"## Active work",
			`- **Original request:** "keep long threads bounded"`,
			doneLine,
			fmt.Sprintf("- **In progress:** testing `%s`", liveBranch),
			"- **Not done (priority order):**",
			fmt.Sprintf("  1. P0 finish `%s`", liveBranch),
			"- **Promised, not yet delivered:** None",
			"- **Waiting on:** None",
			fmt.Sprintf("- **First next action:** run tests for `%s`", liveBranch),
			"- **Hard facts (verbatim):**",
			fmt.Sprintf("  - Active branch: `%s`", liveBranch),
		}, roundFacts...), append([]string{
			"",
			"## Constraints",
		}, append(roundConstraints,
			"",
			"## Decisions",
			fmt.Sprintf("- Decision round %d — keep summary concise", round),
			"",
			"## Context",
			fmt.Sprintf("### Round %d", round),
			fmt.Sprintf("- Notes for round %d: %s", round, strings.Repeat("context detail ", 25)),
		)...)...), "\n")

		newTurns := c4Msgs(t, fmt.Sprintf(`[
			{"id":"u-%d-a","role":"user","parts":[{"type":"text","text":%q}]},
			{"id":"a-%d-a","role":"assistant","parts":[{"type":"text","text":%q}]},
			{"id":"u-%d-b","role":"user","parts":[{"type":"text","text":%q}]},
			{"id":"a-%d-b","role":"assistant","parts":[{"type":"text","text":%q}]}
		]`,
			round, fmt.Sprintf("Round %d work on %s: %s", round, liveBranch, strings.Repeat("transcript padding ", 120)),
			round, fmt.Sprintf("Completed step %d: %s", round, strings.Repeat("output ", 120)),
			round, fmt.Sprintf("Keep working on %s", liveBranch),
			round, fmt.Sprintf("Still on %s.", liveBranch),
		))
		input := append(append([]any(nil), current...), newTurns...)
		pl, err := planUICompaction(&UICompactInput{
			Messages:     input,
			SystemPrompt: "system",
			Target:       target,
			KeepTurns:    1,
			Archive:      nodebridge.CompactionArchive{Enabled: true, Root: archiveRoot},
			ThreadID:     threadID,
			LogPrefix:    "[AutoCompact]",
		})
		if err != nil {
			t.Fatalf("round %d plan: %v", round, err)
		}
		res := pl.run(context.Background(), func(context.Context, compaction.Request) (string, error) {
			return summaryBody, nil
		})
		if !res.Success {
			t.Fatalf("round %d failed: %s", round, res.Error)
		}
		lastSummary = res.Summary
		rebuilt := rebuildUIResult(t, res, input)
		current = rebuilt.Val("compactedMessages").([]any)

		refs, ok := compaction.ParseArchiveRefs(lastSummary)
		wantRefs := min(round, compaction.MaxRenderedArchiveRefs)
		if !ok || len(refs) != wantRefs {
			t.Fatalf("round %d archive refs = %d (%v), want %d", round, len(refs), ok, wantRefs)
		}
		body := compaction.StripArchiveBlocks(lastSummary)
		if got, capTok := estimateTextTokens(body), compaction.CheckpointTokenCap(target); got > capTok {
			t.Fatalf("round %d body tokens %d > cap %d", round, got, capTok)
		}
		awBlock := compaction.ActiveWorkBlockOf(body)
		if awBlock == "" {
			t.Fatalf("round %d missing Active work", round)
		}
		factsIdx := strings.Index(awBlock, "- **Hard facts (verbatim):**\n")
		if factsIdx < 0 {
			t.Fatalf("round %d missing Hard facts field:\n%s", round, awBlock)
		}
		factsField := awBlock[factsIdx+len("- **Hard facts (verbatim):**\n"):]
		var factLines []string
		for _, l := range strings.Split(factsField, "\n") {
			if strings.TrimSpace(l) != "" {
				factLines = append(factLines, l)
			}
		}
		if len(factLines) > compaction.MaxHardFactsLines || len([]rune(factsField)) > compaction.MaxHardFactsChars {
			t.Fatalf("round %d facts exceeded ceiling: %d lines, %d chars", round, len(factLines), len([]rune(factsField)))
		}
		if !strings.Contains(factsField, liveBranch) {
			t.Fatalf("round %d missing live branch %s", round, liveBranch)
		}
		if retiredBranch != "" && strings.Contains(factsField, retiredBranch) {
			t.Fatalf("round %d resurrected retired branch %s", round, retiredBranch)
		}
		cStart := strings.Index(body, "## Constraints\n")
		cEnd := strings.Index(body, "\n\n## Decisions")
		if cStart < 0 || cEnd <= cStart {
			t.Fatalf("round %d missing Constraints section", round)
		}
		cBody := body[cStart+len("## Constraints\n") : cEnd]
		var cLines []string
		for _, l := range strings.Split(cBody, "\n") {
			if strings.TrimSpace(l) != "" {
				cLines = append(cLines, l)
			}
		}
		if len(cLines) > compaction.MaxConstraintsLines || len([]rune(cBody)) > compaction.MaxConstraintsChars {
			t.Fatalf("round %d constraints exceeded ceiling: %d lines, %d chars", round, len(cLines), len([]rune(cBody)))
		}
	}
	if !strings.Contains(lastSummary, fmt.Sprintf("showing the latest %d files, oldest first", compaction.MaxRenderedArchiveRefs)) {
		t.Fatalf("expected truncated archive scope after 14 rounds:\n%s", lastSummary)
	}
}

func TestCompactProgressiveShrinkOnPromptTooLong(t *testing.T) {
	// Build a large thread (~35k estimated tokens to compact) so halving from
	// target=40,000 produces strictly shorter transcripts across 4+ attempts.
	var parts []string
	for i := range 20 {
		parts = append(parts,
			fmt.Sprintf(`{"id":"u%d","role":"user","parts":[{"type":"text","text":"turn %d %s"}]}`, i, i, strings.Repeat("alpha beta gamma delta ", 160)),
			fmt.Sprintf(`{"id":"a%d","role":"assistant","parts":[{"type":"text","text":"reply %d %s"}]}`, i, i, strings.Repeat("epsilon zeta eta theta ", 160)),
		)
	}
	parts = append(parts,
		`{"id":"u-last","role":"user","parts":[{"type":"text","text":"continue"}]}`,
		`{"id":"a-last","role":"assistant","parts":[{"type":"text","text":"ok"}]}`,
	)
	msgs := c4Msgs(t, "["+strings.Join(parts, ",")+"]")
	in := &UICompactInput{
		Messages:     msgs,
		SystemPrompt: "system",
		Target:       40_000,
		KeepTurns:    1,
		LogPrefix:    "[ManualCompact]",
	}
	pl, err := planUICompaction(in)
	if err != nil {
		t.Fatal(err)
	}
	var promptLens []int
	res := pl.run(context.Background(), func(_ context.Context, req compaction.Request) (string, error) {
		promptLens = append(promptLens, len(req.Prompt))
		if len(promptLens) <= 3 {
			return "", errors.New("Prompt exceeds max length · HTTP 400 · 1261")
		}
		return "## Active work\n- **Original request:** \"test\"\n- **Done:** None\n- **In progress:** None\n- **Not done (priority order):** None\n- **Promised, not yet delivered:** None\n- **Waiting on:** None\n- **First next action:** None\n- **Hard facts (verbatim):** None\n\n## Constraints\nNone\n\n## Decisions\nNone\n\n## Context\nNone", nil
	})
	if !res.Success {
		t.Fatalf("expected progressive shrink to succeed, got error: %s", res.Error)
	}
	if len(promptLens) != 4 {
		t.Fatalf("expected 4 attempts, got %d (lens=%v)", len(promptLens), promptLens)
	}
	for i := 1; i < len(promptLens); i++ {
		if promptLens[i] >= promptLens[i-1] {
			t.Fatalf("attempt %d did not shrink prompt: %v", i+1, promptLens)
		}
	}

	// Non-token-limit error (e.g. timeout / HTTP 500) stops after 1 retry (2 calls).
	nonTokenCalls := 0
	res = pl.run(context.Background(), func(context.Context, compaction.Request) (string, error) {
		nonTokenCalls++
		return "", errors.New("context deadline exceeded")
	})
	if res.Success || nonTokenCalls != 2 {
		t.Fatalf("non-token-limit error: success=%v calls=%d, want false and 2", res.Success, nonTokenCalls)
	}
}

func TestCompactProgressiveShrinkTrimsHugePreviousSummary(t *testing.T) {
	hugePrev := "## Active work\n- **Original request:** \"keep going\"\n\n## Context\n" + strings.Repeat("old background fact line\n", 1500)
	msgs := c4Msgs(t, fmt.Sprintf(`[
		{"id":"ind1","role":"user","metadata":{"isCompactionSummary":true},"parts":[{"type":"text","text":%q}]},
		{"id":"u1","role":"user","parts":[{"type":"text","text":%q}]},
		{"id":"a1","role":"assistant","parts":[{"type":"text","text":%q}]},
		{"id":"u2","role":"user","parts":[{"type":"text","text":"latest"}]}
	]`,
		"<context_summary>\n"+hugePrev+"\n</context_summary>",
		"new work "+strings.Repeat("transcript detail ", 600),
		"new reply "+strings.Repeat("assistant output ", 600),
	))
	in := &UICompactInput{
		Messages:     msgs,
		SystemPrompt: "system",
		Target:       10_000,
		KeepTurns:    1,
		LogPrefix:    "[ManualCompact]",
	}
	pl, err := planUICompaction(in)
	if err != nil {
		t.Fatal(err)
	}
	var promptLens []int
	var prompts []string
	res := pl.run(context.Background(), func(_ context.Context, req compaction.Request) (string, error) {
		promptLens = append(promptLens, len(req.Prompt))
		prompts = append(prompts, req.Prompt)
		// Reject until prompt fits under 18,000 chars (requires shrinking both transcript and previousSummary).
		if len(req.Prompt) > 18_000 {
			return "", errors.New("Prompt exceeds max length · HTTP 400 · 1261")
		}
		return "## Active work\n- **Original request:** \"keep going\"\n- **Done:** None\n- **In progress:** None\n- **Not done (priority order):** None\n- **Promised, not yet delivered:** None\n- **Waiting on:** None\n- **First next action:** None\n- **Hard facts (verbatim):** None\n\n## Constraints\nNone\n\n## Decisions\nNone\n\n## Context\nNone", nil
	})
	if !res.Success {
		t.Fatalf("expected previousSummary trim to succeed, got error: %s (lens=%v)", res.Error, promptLens)
	}
	if len(promptLens) < 3 {
		t.Fatalf("expected at least 3 attempts to shrink transcript and previousSummary, got %v", promptLens)
	}
	for i := 1; i < len(promptLens); i++ {
		if promptLens[i] >= promptLens[i-1] {
			t.Fatalf("attempt %d did not shrink prompt: %v", i+1, promptLens)
		}
	}
	if !strings.Contains(prompts[len(prompts)-1], "...[clipped ") {
		t.Fatalf("expected final attempt to carry clipped previous summary")
	}
}
