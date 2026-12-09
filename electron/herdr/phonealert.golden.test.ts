/**
 * The differential golden for which herdr status changes reach the phone
 * (phone-alert-gate.ts PhoneAlertGate, with the hub listener's seen call;
 * server-go/internal/herdr/phonealert.go): every case in
 * testdata/phonealert-cases.json run against a real PhoneAlertGate.
 * `HERDR_GOLDEN_UPDATE=1` writes phonealert-golden.jsonl; otherwise the
 * output must equal it. The Go test (TestPhoneAlertGolden) compares its own
 * output to the same file, byte for byte.
 */
import fs from 'fs';
import path from 'path';
import { describe, expect, it } from 'vitest';
import type { HerdrStatusChange } from './hub';
import { PhoneAlertGate } from './phone-alert-gate';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'phonealert-golden.jsonl');

type Json = any;

const entries = (m: Map<string, number>) => [...m.entries()].sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));

function runCase(c: Json): unknown {
    const g = new PhoneAlertGate();
    const s = g as unknown as Record<string, any>;
    const out: unknown[] = [];
    for (const op of (c.ops ?? []) as Json[]) {
        let r: unknown = null;
        if (op.seen) g.seen(op.seen, op.now);
        else if ('snap' in op) {
            // The hub listener's call.
            const snapshot = op.snap;
            g.seen(((snapshot as { panes?: { pane_id: string }[] } | null)?.panes ?? []).map(p => p.pane_id), op.now);
        } else if (op.allow) r = g.allow(op.allow as HerdrStatusChange, op.now);
        else throw new Error(`unknown op ${JSON.stringify(op)}`);
        out.push([r, entries(s.born), entries(s.worked), entries(s.finished), s.started]);
    }
    return out;
}

describe('phone alert gate golden', () => {
    it('matches phonealert-golden.jsonl', () => {
        const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'phonealert-cases.json'), 'utf8')).cases as Json[];
        const lines = cases.map(c => JSON.stringify({ name: c.name, out: runCase(c) }));
        if (process.env.HERDR_GOLDEN_UPDATE === '1') {
            fs.writeFileSync(GOLDEN, lines.join('\n') + '\n');
            return;
        }
        const want = fs.readFileSync(GOLDEN, 'utf8').trimEnd().split('\n');
        expect(lines.length).toBe(want.length);
        for (let i = 0; i < lines.length; i++) expect(lines[i], cases[i].name).toBe(want[i]);
    });
});
