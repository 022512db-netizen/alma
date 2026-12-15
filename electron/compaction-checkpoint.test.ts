import { describe, expect, it } from 'vitest';
import fs from 'node:fs';
import path from 'node:path';
import {
    checkpointTokenCap,
    factCoveredByAny,
    finalizeSummary,
    hardTokens,
    MAX_CHECKPOINT_TOKENS,
    MAX_CONSTRAINTS_CHARS,
    MAX_CONSTRAINTS_LINES,
    MAX_HARD_FACTS_CHARS,
    MAX_HARD_FACTS_LINES,
    ruleCoveredByAny,
    stripActiveWorkDone,
    SUMMARY_SECTIONS,
    trimCheckpointForBudget,
    trimCheckpointToBudget,
} from './compaction-checkpoint';

// The Go port (server-go/internal/compaction/checkpoint.go) runs the same cases.
const CASES = path.join(__dirname, '..', 'server-go', 'internal', 'compaction', 'testdata', 'checkpoint_cases.json');
const cases = JSON.parse(fs.readFileSync(CASES, 'utf8')) as Array<{
    name: string;
    summary: string;
    previous: string;
    transcript?: string;
    facts?: string[];
    rules?: string[];
    want: string;
    restored: number;
}>;
const extra = (c: (typeof cases)[number]) => (c.facts || c.rules ? { facts: c.facts ?? [], rules: c.rules ?? [] } : undefined);

describe('finalizeSummary', () => {
    for (const c of cases) {
        it(c.name, () => {
            expect(finalizeSummary(c.summary, c.previous || null, extra(c), c.transcript)).toEqual({ summary: c.want, restored: c.restored });
        });
    }

    it('is idempotent', () => {
        for (const c of cases) {
            const once = finalizeSummary(c.summary, c.previous || null, extra(c), c.transcript).summary;
            expect(finalizeSummary(once, c.previous || null, undefined, c.transcript)).toEqual({ summary: once, restored: 0 });
        }
    });

    it('puts every heading in order', () => {
        const out = finalizeSummary('## Context\n- a: `b`', null).summary;
        const headings = out
            .split('\n')
            .filter(l => l.startsWith('## '))
            .map(l => l.slice(3));
        expect(headings).toEqual([...SUMMARY_SECTIONS]);
    });

    it('reads code spans and quotes as hard tokens', () => {
        expect(hardTokens('- "原话" `~/x` “y z” 「打包」 `a`')).toEqual(['~/x', '原话', 'y z', '打包']);
    });

    it('enforces hard ceilings on Constraints and Hard facts while keeping pinned facts and standing rules', () => {
        const manyRules = [
            ...Array.from({ length: 15 }, (_, i) => `- "Note about topic ${i} with detail"`),
            ...Array.from({ length: 20 }, (_, i) => `- "Always follow standing rule ${i} on port \`${24000 + i}\`"`),
        ];
        const manyFacts = [
            ...Array.from({ length: 10 }, (_, i) => `  - Old PR #${100 + i} — merged`),
            ...Array.from({ length: 25 }, (_, i) => `  - Unpinned branch: \`feat/u-${i}\``),
            '  - Pinned worktree: `~/dev/wt/alma-active`',
            '  - Open pane: `w9:p1` (still running)',
        ];
        const input = [
            '## Active work',
            '- **Original request:** Ship bounded compaction',
            '- **In progress:** Editing `~/dev/wt/alma-active`',
            '- **Hard facts (verbatim):**',
            ...manyFacts,
            '',
            '## Constraints',
            ...manyRules,
            '',
            '## Decisions',
            'None',
            '',
            '## Context',
            'None',
        ].join('\n');

        const { summary } = finalizeSummary(input, null);
        const constraintLines = summary
            .split('## Constraints\n')[1]
            .split('\n\n## Decisions')[0]
            .split('\n')
            .filter(l => l.startsWith('- '));
        expect(constraintLines.length).toBeLessThanOrEqual(MAX_CONSTRAINTS_LINES);
        expect(constraintLines.reduce((n, l) => n + Array.from(l.trim()).length, 0)).toBeLessThanOrEqual(MAX_CONSTRAINTS_CHARS);
        // Standing rules survive ahead of non-standing notes.
        expect(constraintLines.some(l => l.includes('standing rule 19'))).toBe(true);
        expect(constraintLines.some(l => l.includes('Note about topic 0'))).toBe(false);

        const factBullets = summary
            .split('- **Hard facts (verbatim):**\n')[1]
            .split('\n\n## Constraints')[0]
            .split('\n')
            .filter(l => l.trim().startsWith('- '));
        expect(factBullets.length).toBeLessThanOrEqual(MAX_HARD_FACTS_LINES);
        expect(factBullets.reduce((n, l) => n + Array.from(l.trim()).length, 0)).toBeLessThanOrEqual(MAX_HARD_FACTS_CHARS);
        expect(factBullets.some(l => l.includes('~/dev/wt/alma-active'))).toBe(true);
        expect(factBullets.some(l => l.includes('w9:p1'))).toBe(true);
        expect(factBullets.some(l => l.includes('Old PR #100'))).toBe(false);
    });

    it('strips only the Done field inside Active work', () => {
        const note = [
            '## Active work',
            '- **Original request:** Ship it',
            '- **Done:**',
            '  - Merged PR #900 (`feat/old`)',
            '  - Deployed `0.4.1200`',
            '- **In progress:** Testing `feat/live`',
            '',
            '## Context',
            '- **Done:** unrelated context line',
        ].join('\n');
        const stripped = stripActiveWorkDone(note);
        expect(stripped).not.toContain('PR #900');
        expect(stripped).not.toContain('0.4.1200');
        expect(stripped).toContain('Testing `feat/live`');
        expect(stripped).toContain('unrelated context line');
    });

    it('matches fact and rule coverage with identifier boundaries and negation/span guards', () => {
        expect(factCoveredByAny('- Port `23017`', ['- e2e server: `127.0.0.1:23017`'])).toBe(true);
        expect(factCoveredByAny('- Pane `w1:p2`', ['- Pane `w1:p20`'])).toBe(false);
        expect(factCoveredByAny('- Run `12345678`', ['- CI: https://github.com/yetone/alma/actions/runs/12345678'])).toBe(true);
        expect(ruleCoveredByAny('- "Always run pnpm for builds" (2026-11-20)', ['- "Always run pnpm for builds." (2026-12-01)'])).toBe(true);
        expect(ruleCoveredByAny('- "Always push to main"', ['- "Never push to main"'])).toBe(false);
        expect(ruleCoveredByAny('- "Listen on `23018` only"', ['- "Listen on `23017` only"'])).toBe(false);
    });
});

describe('trimCheckpointToBudget / trimCheckpointForBudget', () => {
    const bloated = [
        '## Active work',
        '- **Original request:** Keep compaction bounded',
        '- **Done:**',
        '  - Completed phase 1 ' + 'a'.repeat(120),
        '  - Completed phase 2 ' + 'b'.repeat(120),
        '- **In progress:** Auditing `~/dev/wt/live`',
        '- **First next action:** Run `vitest`',
        '- **Hard facts (verbatim):**',
        '  - Finished branch `feat/old` — merged ' + 'f'.repeat(80),
        '  - Unpinned branch `feat/mid` ' + 'u'.repeat(80),
        '  - Live worktree: `~/dev/wt/live`',
        '',
        '## Constraints',
        '- "Just an old note without cue" ' + 'n'.repeat(80),
        '- "Always use pnpm, never npm"',
        '',
        '## Decisions',
        '- Decision 1: ' + 'd'.repeat(140),
        '- Decision 2: ' + 'e'.repeat(140),
        '',
        '## Context',
        '### Old topic',
        '- Old detail 1 ' + 'x'.repeat(200),
        '',
        '### Recent topic',
        '- Recent detail 1 ' + 'y'.repeat(140),
        '- Recent detail 2 ' + 'z'.repeat(140),
        '',
        '## Extra Legacy Section',
        '- Legacy line ' + 'l'.repeat(160),
    ].join('\n');

    it('trims progressively in priority order (extra -> Context -> Decisions -> Done -> Hard facts -> Constraints)', () => {
        // Trim extra + old Context block while preserving Decisions, Done, Hard facts and Constraints.
        const mid = trimCheckpointToBudget(bloated, c => c.length <= bloated.length - 450);
        expect(mid).not.toContain('Extra Legacy Section');
        expect(mid).not.toContain('Old detail 1');
        expect(mid).toContain('Recent detail 2');
        expect(mid).toContain('Decision 1');
        expect(mid).toContain('Finished branch `feat/old`');
        expect(mid).toContain('Always use pnpm, never npm');

        // Tighter budget trims Decisions, Done and finished/unpinned Hard facts before touching pinned Hard facts or standing Constraints.
        const tight = trimCheckpointToBudget(bloated, c => c.length <= 540);
        expect(tight.length).toBeLessThanOrEqual(540);
        expect(tight).not.toContain('Decision 1');
        expect(tight).not.toContain('Completed phase 1');
        expect(tight).not.toContain('Finished branch `feat/old`');
        expect(tight).toContain('~/dev/wt/live');
        expect(tight).toContain('Always use pnpm, never npm');
    });

    it('computes bounded checkpointTokenCap and avoids wiping Active work for impossible total budgets', () => {
        expect(checkpointTokenCap(undefined)).toBe(MAX_CHECKPOINT_TOKENS);
        expect(checkpointTokenCap(4_000)).toBe(1_500);
        expect(checkpointTokenCap(10_000)).toBe(2_500);
        expect(checkpointTokenCap(200_000)).toBe(MAX_CHECKPOINT_TOKENS);

        // Total budget is impossible because kept messages alone are 50,000 tokens (above target 10,000),
        // while the checkpoint body itself is already under bodyCap (<= 2,500) and total < original (60,000).
        const impossibleTarget = trimCheckpointForBudget(bloated, {
            bodyTokens: s => Math.ceil(s.length / 4),
            totalTokens: s => 50_000 + Math.ceil(s.length / 4),
            originalTokenCount: 60_000,
            targetTokenLimit: 10_000,
        });
        expect(impossibleTarget).toBe(bloated);

        // When body itself exceeds bodyCap (simulate huge body via custom token fn), trims to bodyCap without wiping everything.
        const bodyOverCap = trimCheckpointForBudget(bloated, {
            bodyTokens: s => s.length * 2,
            totalTokens: s => 50_000 + s.length * 2,
            originalTokenCount: 60_000,
            targetTokenLimit: 10_000, // bodyCap = 2500 -> s.length <= 1250
        });
        expect(bodyOverCap.length * 2).toBeLessThanOrEqual(2_500);
        expect(bodyOverCap).toContain('~/dev/wt/live');
        expect(bodyOverCap).toContain('Always use pnpm, never npm');
    });
});
