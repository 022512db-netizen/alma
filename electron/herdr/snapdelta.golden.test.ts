/**
 * The differential golden for /ws/herdr's topology deltas (snapshotDelta.ts;
 * server-go/internal/herdr/snapdelta.go): every case in
 * testdata/snapdelta-cases.json runs diffSnapshot (and applies what it
 * gives back to the first snapshot), applySnapshotDelta on a delta that
 * may not fit, or one socket's snapshotSender over a run of messages, the
 * socket skipping the ones the case names. `HERDR_GOLDEN_UPDATE=1` writes
 * snapdelta-golden.jsonl; otherwise the output must equal it. The Go test
 * (TestSnapshotDeltaGolden) compares its own output to the same file, byte
 * for byte.
 */
import fs from 'fs';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { applySnapshotDelta, diffSnapshot, snapshotSender } from './snapshotDelta';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'snapdelta-golden.jsonl');

function runCase(c: any): unknown {
    if (c.diff) {
        const [prev, next] = c.diff;
        const delta = diffSnapshot(prev, next);
        return { delta, applied: delta ? applySnapshotDelta(prev, delta) : null };
    }
    if (c.apply) return applySnapshotDelta(c.apply[0], c.apply[1]);
    const sent: unknown[] = [];
    let at = 0;
    const send = snapshotSender(m => {
        const ok = !c.skip.includes(at);
        sent.push({ m, ok });
        return ok;
    });
    for (; at < c.sender.length; at++) send(c.sender[at]);
    return sent;
}

describe('snapshot delta golden', () => {
    it('matches snapdelta-golden.jsonl', () => {
        const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'snapdelta-cases.json'), 'utf8')).cases as any[];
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
