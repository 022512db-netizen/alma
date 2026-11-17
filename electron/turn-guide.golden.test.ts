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

import { turnGuidance } from './turn-guide';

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
