/**
 * The differential golden for naming an agent's latest turn (turn-title.ts
 * isAlmaNote, latestTurn, readLatestTurn, askTitle, cleanTitle, grounded;
 * server-go/internal/herdr/turntitle.go): every case in
 * testdata/turntitle-cases.json, readLatestTurn reading pages of the case's
 * items through a fake transcript whose reads are recorded.
 * `HERDR_GOLDEN_UPDATE=1` writes turntitle-golden.jsonl; otherwise the
 * output must equal it. The Go test (TestTurnTitleGolden) compares its own
 * output to the same file, byte for byte.
 */
import fs from 'fs';
import path from 'path';
import { describe, expect, it } from 'vitest';
import type { HerdrChatItem } from './transcript';
import { askTitle, cleanTitle, grounded, isAlmaNote, isFollowUpAsk, isGenericTurnTitle, latestTurn, readLatestTurn, stripUploadPaths } from './turn-title';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'turntitle-golden.jsonl');

type Json = any;

function runCase(c: Json): unknown {
    switch (c.fn) {
        case 'note':
            return isAlmaNote(c.text);
        case 'strip':
            return stripUploadPaths(c.text);
        case 'followup':
            return isFollowUpAsk(c.text);
        case 'generic':
            return isGenericTurnTitle(c.title);
        case 'latest':
            return latestTurn(c.items as HerdrChatItem[]);
        case 'read': {
            const items = c.items as HerdrChatItem[];
            const reads: number[][] = [];
            const headReads: number[] = [];
            const reader: {
                readBefore(end: number, want: number): { items: HerdrChatItem[]; start: number; end: number };
                readHead?: (want: number) => HerdrChatItem[];
            } = {
                readBefore(end: number, want: number) {
                    reads.push([end, want]);
                    if (c.stall && end >= 0) return { items: [], start: end, end };
                    const e = end < 0 ? items.length : end;
                    const s = Math.max(0, e - want);
                    return { items: items.slice(s, e), start: s, end: e };
                },
            };
            if (c.head) {
                reader.readHead = (want: number) => {
                    headReads.push(want);
                    return items.slice(0, want);
                };
            }
            const turn = c.first === undefined ? readLatestTurn(reader) : readLatestTurn(reader, c.first, c.step, c.max);
            return c.head ? { turn, reads, headReads } : { turn, reads };
        }
        case 'ask':
            return askTitle(c.asked);
        case 'clean':
            return cleanTitle(c.raw);
        case 'grounded':
            return grounded(c.title, c.turn);
        case 'name':
            return grounded(cleanTitle(c.raw), c.turn);
        default:
            throw new Error(`unknown fn ${c.fn}`);
    }
}

describe('turn title golden', () => {
    it('matches turntitle-golden.jsonl', () => {
        const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'turntitle-cases.json'), 'utf8')).cases as Json[];
        const lines = cases.map(c => JSON.stringify({ name: c.name, out: runCase(c) ?? null }));
        if (process.env.HERDR_GOLDEN_UPDATE === '1') {
            fs.writeFileSync(GOLDEN, lines.join('\n') + '\n');
            return;
        }
        const want = fs.readFileSync(GOLDEN, 'utf8').trimEnd().split('\n');
        expect(lines.length).toBe(want.length);
        for (let i = 0; i < lines.length; i++) expect(lines[i], cases[i].name).toBe(want[i]);
    });
});
