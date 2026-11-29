import { describe, expect, it } from 'vitest';
import fs from 'node:fs';
import path from 'node:path';
import { extractIdentifiers, identifierChecklist, MAX_IDENTIFIERS } from './compaction-identifiers';

// The Go port (server-go/internal/compaction/identifiers.go) runs the same cases.
const CASES = path.join(__dirname, '..', 'server-go', 'internal', 'compaction', 'testdata', 'identifier_cases.json');
const cases = JSON.parse(fs.readFileSync(CASES, 'utf8')) as Array<{
    name: string;
    text: string;
    max?: number;
    want: Array<{ value: string; line: string }>;
    checklist?: string;
}>;

describe('extractIdentifiers', () => {
    for (const c of cases) {
        it(c.name, () => {
            expect(extractIdentifiers(c.text, c.max)).toEqual(c.want);
            if (c.checklist !== undefined) expect(identifierChecklist(c.text)).toBe(c.checklist);
        });
    }

    it('keeps at most MAX_IDENTIFIERS, the latest', () => {
        const text = Array.from({ length: MAX_IDENTIFIERS + 5 }, (_, i) => `build \`2026${String(i).padStart(8, '0')}\``).join('\n');
        const ids = extractIdentifiers(text);
        expect(ids).toHaveLength(MAX_IDENTIFIERS);
        expect(ids[0].value).toBe('202600000005');
    });
});
