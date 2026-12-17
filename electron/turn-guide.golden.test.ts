/**
 * The differential golden for the Go port of turnGuidance
 * (server-go/internal/turnprompt Guidance): each flag combination's text, as
 * its UTF-16 length and sha256. `TURN_PROMPT_GOLDEN_UPDATE=1` writes
 * guide-golden.json; otherwise the output must equal it.
 */
import crypto from 'crypto';
import fs from 'fs';
import path from 'path';
import { describe, expect, it, vi } from 'vitest';

vi.mock('./database-sqlite', () => ({ databaseService: {} }));
vi.mock('./references/timeClues', () => ({ readTimeClues: vi.fn() }));

import { readTimeClues } from './references/timeClues';
import { buildTurnGuide, turnGuidance } from './turn-guide';

const GOLDEN = path.join(__dirname, '..', 'server-go', 'internal', 'turnprompt', 'testdata', 'guide-golden.json');

const CASES = [
    { toolSearch: false, acp: false, artifacts: false, workspacePath: '' },
    { toolSearch: true, acp: false, artifacts: false, workspacePath: '' },
    { toolSearch: true, acp: true, artifacts: true, workspacePath: '/w' },
    { toolSearch: false, acp: false, artifacts: true, workspacePath: '' },
    { toolSearch: true, acp: false, artifacts: true, workspacePath: '/Users/a b/项目' },
];

describe('turnGuidance golden', () => {
    it('matches guide-golden.json', () => {
        const got =
            JSON.stringify(
                CASES.map(c => {
                    const p = turnGuidance(c);
                    return { ...c, length: p.length, sha256: crypto.createHash('sha256').update(p).digest('hex') };
                }),
                null,
                2
            ) + '\n';
        if (process.env.TURN_PROMPT_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, got);
        expect(got).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});

// alma-releases#444: today's time clues change whenever any thread gets a date
// expression, so they must stay out of the system prompt (the guide's prompt).
describe('buildTurnGuide', () => {
    const req = { now: new Date('2026-12-02T03:00:00Z'), sourceZone: 'Asia/Tokyo', toolSearch: true, acp: false, artifacts: false };

    it('keeps the time clues apart from the guidance', async () => {
        vi.mocked(readTimeClues).mockReturnValue({ clues: [{ text: '明天下午' }] } as never);
        const guide = await buildTurnGuide(req);
        expect(guide.prompt).toBe(turnGuidance(req));
        expect(guide.prompt).not.toContain('TIME-CLUE');
        expect(guide.clues).toContain("TODAY'S TIME-CLUE REFERENCES");
        expect(guide.clues).toContain('明天下午');
    });

    it("takes Go's framed answer as it is, clues apart", async () => {
        expect(await buildTurnGuide(req, { result: { prompt: 'P', clues: 'C' } })).toEqual({ prompt: 'P', clues: 'C' });
        expect(await buildTurnGuide(req, { result: { prompt: 'P' } })).toEqual({ prompt: 'P', clues: '' });
    });

    it('has no clues when none were read today', async () => {
        vi.mocked(readTimeClues).mockReturnValue({ clues: [] } as never);
        expect(await buildTurnGuide(req)).toEqual({ prompt: turnGuidance(req), clues: '' });
    });

    it('skips cross-session time clues in isolated blind-review mode (Discord: Been)', async () => {
        vi.mocked(readTimeClues).mockClear();
        vi.mocked(readTimeClues).mockReturnValue({ clues: [{ text: 'NVDA 财报明天发布' }] } as never);
        const guide = await buildTurnGuide({ ...req, isolated: true });
        expect(guide.prompt).toBe(turnGuidance(req));
        expect(guide.clues).toBe('');
        expect(readTimeClues).not.toHaveBeenCalled();
    });
});
