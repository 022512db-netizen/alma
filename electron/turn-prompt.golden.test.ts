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

    it('gives a headless run (alma run) a task profile: no persona, mood, onboarding or chat-UI sections', () => {
        const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'cases.json'), 'utf8')) as Array<{ name: string; facts: BasePromptFacts }>;
        const facts = cases.find(c => c.name === 'linux-headless-run')!.facts;
        const run = assembleBasePrompt(facts);
        const chat = assembleBasePrompt({ ...facts, headless: false });
        for (const s of [
            'You are Alma —',
            'YOU ARE A REAL PERSON',
            'SETUP NEEDED',
            '<notification_protocol>',
            'DEEP LINKS',
            'LIVE CODING MUSIC',
            'TRAVEL',
            'GLOBAL CONFIG DIRECTORY',
        ]) {
            expect(chat.systemPrompt).toContain(s);
            expect(run.systemPrompt).not.toContain(s);
        }
        for (const s of ['EMOTION SYSTEM', 'FATIGUE', 'SELFIE']) {
            expect(chat.dynamicContext).toContain(s);
            expect(run.dynamicContext).not.toContain(s);
        }
        for (const s of [
            'HEADLESS RUN',
            'LANGUAGE RULE',
            'SKILLS FIRST',
            'CREW',
            'WORKING DIRECTORY - Your working directory for this conversation is: /app',
        ]) {
            expect(run.systemPrompt).toContain(s);
        }
        expect(run.dynamicContext).toContain('TASKS');
        // The thread's own id and parent ride in the turn's context, so a
        // branch's system prompt is its source's (Discord: Kayphoon).
        expect(run.dynamicContext).toContain('PARENT');
        expect(run.systemPrompt).not.toContain('PARENT THREAD');
        expect(run.systemPrompt.length).toBeLessThan(chat.systemPrompt.length - 10_000);
    });

    it('reads the clock as Date does', () => {
        const c = promptClock(new Date(2026, 11, 24, 18, 30, 5));
        expect([c.year, c.month, c.date, c.day, c.hours, c.minutes, c.time.slice(0, 8)]).toEqual([2026, 11, 24, 4, 18, 30, '18:30:05']);
    });
});
