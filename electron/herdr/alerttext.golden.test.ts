/**
 * The differential golden for a phone notification's words (alert-text.ts;
 * server-go/internal/herdr/alerttext.go): every case in
 * testdata/alerttext-cases.json runs alertText. `HERDR_GOLDEN_UPDATE=1`
 * writes alerttext-golden.jsonl; otherwise the output must equal it. The Go
 * test (TestAlertTextGolden) compares its own output to the same file, byte
 * for byte.
 */
import fs from 'fs';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { alertText } from './alert-text';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'alerttext-golden.jsonl');

describe('alert text golden', () => {
    it('matches alerttext-golden.jsonl', () => {
        const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'alerttext-cases.json'), 'utf8')).cases as any[];
        const lines = cases.map(c => JSON.stringify({ name: c.name, out: alertText(c.change, c.snap, c.what, c.turnTitle) }));
        if (process.env.HERDR_GOLDEN_UPDATE === '1') {
            fs.writeFileSync(GOLDEN, lines.join('\n') + '\n');
            return;
        }
        const want = fs.readFileSync(GOLDEN, 'utf8').trimEnd().split('\n');
        expect(lines.length).toBe(want.length);
        for (let i = 0; i < lines.length; i++) expect(lines[i], cases[i].name).toBe(want[i]);
    });
});
