import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it, vi } from 'vitest';
import { cleanRecap, HerdrRecaps, planRecap, recapConversation, RECAP_AWAY_MS, type HerdrRecap } from './recap';
import type { HerdrChatItem } from './transcript';

const T0 = Date.parse('2026-12-09T10:00:00Z');
const at = (min: number) => new Date(T0 + min * 60_000).toISOString();
const later = T0 + 60 * 60_000;

function chat(): HerdrChatItem[] {
    return [
        { id: 'u1', kind: 'user', time: at(0), text: 'fix the flaky login test' },
        { id: 't1', kind: 'tool', time: at(1), tool: { id: 't1', name: 'Bash', input: { command: 'pnpm test login' }, done: true, is_error: true } },
        { id: 'a1', kind: 'assistant', time: at(2), text: 'The test raced the session cookie; I added a wait and it passes now.' },
    ];
}

describe('planRecap', () => {
    it('is due once the agent has been quiet a while, hung after the last item', () => {
        const plan = planRecap(chat(), { now: later, lastActivity: 0, status: 'idle' });
        expect(plan.due).toBe(true);
        if (plan.due) {
            expect(plan.after).toBe('a1');
            expect(plan.conversation).toContain('User: fix the flaky login test');
            expect(plan.conversation).toContain('Tool Bash: pnpm test login (failed)');
            expect(plan.conversation).toContain('Agent: The test raced');
        }
    });

    it('waits while the agent works or was active just now', () => {
        expect(planRecap(chat(), { now: later, lastActivity: 0, status: 'working' })).toEqual({ due: false, reason: 'busy' });
        expect(planRecap(chat(), { now: T0 + 3 * 60_000, lastActivity: 0, status: 'idle' })).toEqual({ due: false, reason: 'recent' });
        // The file changed after the items' last time (a tool result being written).
        expect(planRecap(chat(), { now: later, lastActivity: later - RECAP_AWAY_MS + 1, status: 'idle' })).toEqual({ due: false, reason: 'recent' });
    });

    it('writes no second recap for the same spot, and none with nothing new since the last', () => {
        const prev: HerdrRecap = { id: 'r', text: 'x', time: at(30), after: 'a1' };
        expect(planRecap(chat(), { now: later, lastActivity: 0, status: 'idle', prev })).toEqual({ due: false, reason: 'nothing_new' });
        const more = [...chat(), { id: 'u2', kind: 'user', time: at(40), text: 'thanks' } as HerdrChatItem];
        expect(planRecap(more, { now: later, lastActivity: 0, status: 'idle', prev })).toEqual({ due: false, reason: 'nothing_new' });
        const answered = [...more, { id: 'a2', kind: 'assistant', time: at(41), text: 'Anytime.' } as HerdrChatItem];
        const plan = planRecap(answered, { now: later, lastActivity: 0, status: 'idle', prev });
        expect(plan.due && plan.after).toBe('a2');
        expect(plan.due && plan.conversation.startsWith('Earlier recap: x')).toBe(true);
    });

    it("leaves Claude Code's own recap alone", () => {
        const items = [...chat(), { id: 'r1', kind: 'recap', time: at(30), text: 'Fixed the login test.' } as HerdrChatItem];
        expect(planRecap(items, { now: later, lastActivity: 0, status: 'idle' })).toEqual({ due: false, reason: 'native' });
    });

    it('skips a one-line exchange and a reply still being written', () => {
        const hi: HerdrChatItem[] = [
            { id: 'u1', kind: 'user', time: at(0), text: 'hi' },
            { id: 'a1', kind: 'assistant', time: at(0), text: 'Hello!' },
        ];
        expect(planRecap(hi, { now: later, lastActivity: 0, status: 'idle' })).toEqual({ due: false, reason: 'nothing_new' });
        const streaming = [...chat(), { id: 'a2', kind: 'assistant', time: at(3), text: 'Also…', streaming: true } as HerdrChatItem];
        const plan = planRecap(streaming, { now: later, lastActivity: 0, status: 'idle' });
        expect(plan.due && plan.after).toBe('a1');
    });

    it("leaves Alma's lead-mode notes out of what the model reads", () => {
        const items: HerdrChatItem[] = [
            ...chat(),
            { id: 'n1', kind: 'user', time: at(3), text: 'Lead mode is off for this conversation: you can do things yourself.' },
            { id: 'a2', kind: 'assistant', time: at(3), text: 'Understood.' },
        ];
        const text = recapConversation(items);
        expect(text).not.toContain('Lead mode');
        expect(text).not.toContain('Understood');
    });
});

describe('cleanRecap', () => {
    it('drops labels, markdown and line breaks', () => {
        expect(cleanRecap('Recap: **Fixed** the test.\nNext I will ship it.')).toBe('Fixed the test. Next I will ship it.');
        expect(cleanRecap('回顾：修好了登录测试，接下来发版。')).toBe('修好了登录测试，接下来发版。');
        expect(cleanRecap('  ')).toBeNull();
        expect(cleanRecap(null)).toBeNull();
    });
});

describe('HerdrRecaps', () => {
    it('writes one recap per spot, shares a running one, and keeps them in a file', async () => {
        const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'recaps-')), 'recaps.json');
        let release!: (s: string) => void;
        const write = vi.fn(() => new Promise<string | null>(r => (release = r)));
        const recaps = new HerdrRecaps(write, file);
        const opts = { now: later, lastActivity: 0, status: 'idle' };
        const a = recaps.ensure('s1', chat(), opts);
        const b = recaps.ensure('s1', chat(), opts);
        release('Recap: Fixed the flaky login test; next I will run the full suite.');
        expect(await a).toEqual({ made: true });
        expect(await b).toEqual({ made: true });
        expect(write).toHaveBeenCalledTimes(1);
        expect(await recaps.ensure('s1', chat(), opts)).toEqual({ made: false, reason: 'nothing_new' });
        const [r] = recaps.of('s1');
        expect(r).toMatchObject({ after: 'a1', text: 'Fixed the flaky login test; next I will run the full suite.' });
        recaps.save();
        expect(new HerdrRecaps(null, file).of('s1')).toEqual([r]);
    });

    it('says why none was made', async () => {
        expect(await new HerdrRecaps(null).ensure('s', chat(), { now: later, lastActivity: 0, status: 'idle' })).toEqual({ made: false, reason: 'no_model' });
        const failing = new HerdrRecaps(() => Promise.reject(new Error('boom')));
        expect(await failing.ensure('s', chat(), { now: later, lastActivity: 0, status: 'idle' })).toEqual({ made: false, reason: 'failed' });
        const slow = new HerdrRecaps(() => new Promise(() => {}), null, 10);
        expect(await slow.ensure('s', chat(), { now: later, lastActivity: 0, status: 'idle' })).toEqual({ made: false, reason: 'failed' });
        expect(slow.of('s')).toEqual([]);
    });
});
