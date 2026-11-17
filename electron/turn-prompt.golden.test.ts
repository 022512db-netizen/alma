/**
 * The differential golden for the Go port (server-go/internal/turnprompt):
 * every case in testdata/cases.json run through assembleBasePrompt, one JSON
 * line each (the system prompt as its length and sha256, the rest in full).
 * `TURN_PROMPT_GOLDEN_UPDATE=1` writes golden.jsonl; otherwise the output must
 * equal it. The Go test compares its own Assemble to the same file.
 */
import crypto from 'crypto';
import fs from 'fs';
import path from 'path';
import { describe, expect, it, vi } from 'vitest';

vi.mock('./database-sqlite', () => ({ databaseService: {} }));
vi.mock('./mood-context', () => ({ loadMoodContext: vi.fn() }));
vi.mock('./persona-context', () => ({ loadPersonaContext: vi.fn() }));
vi.mock('./shellDetector', () => ({ getShellInfo: vi.fn(), isPwsh: vi.fn() }));

import { assembleBasePrompt, promptClock, type BasePromptFacts } from './turn-prompt';

const TESTDATA = path.join(__dirname, '..', 'server-go', 'internal', 'turnprompt', 'testdata');
const GOLDEN = path.join(TESTDATA, 'golden.jsonl');

describe('assembleBasePrompt golden', () => {
    it('matches golden.jsonl', () => {
        const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'cases.json'), 'utf8')) as Array<{
            name: string;
            facts: BasePromptFacts;
        }>;
        const lines = cases.map(c => {
            const p = assembleBasePrompt(c.facts);
            return JSON.stringify({
                name: c.name,
                systemPromptLength: p.systemPrompt.length,
                systemPromptSha256: crypto.createHash('sha256').update(p.systemPrompt).digest('hex'),
                dynamicContext: p.dynamicContext,
                fileMemoryContext: p.fileMemoryContext,
            });
        });
        const got = lines.join('\n') + '\n';
        if (process.env.TURN_PROMPT_GOLDEN_UPDATE === '1') {
            fs.writeFileSync(GOLDEN, got);
            process.stdout.write('GOLDEN-BEGIN\n' + got + 'GOLDEN-END\n');
        }
        expect(got).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });

    it('reads the clock as Date does', () => {
        const c = promptClock(new Date(2026, 11, 24, 18, 30, 5));
        expect([c.year, c.month, c.date, c.day, c.hours, c.minutes, c.time.slice(0, 8)]).toEqual([2026, 11, 24, 4, 18, 30, '18:30:05']);
    });
});
