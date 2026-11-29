import { describe, expect, it } from 'vitest';
import fs from 'node:fs';
import path from 'node:path';
import { finalizeSummary, hardTokens, SUMMARY_SECTIONS } from './compaction-checkpoint';

// The Go port (server-go/internal/compaction/checkpoint.go) runs the same cases.
const CASES = path.join(__dirname, '..', 'server-go', 'internal', 'compaction', 'testdata', 'checkpoint_cases.json');
const cases = JSON.parse(fs.readFileSync(CASES, 'utf8')) as Array<{
    name: string;
    summary: string;
    previous: string;
    facts?: string[];
    rules?: string[];
    want: string;
    restored: number;
}>;
const extra = (c: (typeof cases)[number]) => (c.facts || c.rules ? { facts: c.facts ?? [], rules: c.rules ?? [] } : undefined);

describe('finalizeSummary', () => {
    for (const c of cases) {
        it(c.name, () => {
            expect(finalizeSummary(c.summary, c.previous || null, extra(c))).toEqual({ summary: c.want, restored: c.restored });
        });
    }

    it('is idempotent', () => {
        for (const c of cases) {
            const once = finalizeSummary(c.summary, c.previous || null, extra(c)).summary;
            expect(finalizeSummary(once, c.previous || null)).toEqual({ summary: once, restored: 0 });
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
});
