import { describe, expect, it, vi } from 'vitest';
import type { HerdrChatItem } from './transcript';
import { cleanTitle, latestTurn, TurnTitles } from './turn-title';

const user = (id: string, text: string): HerdrChatItem => ({ id, kind: 'user', text });
const said = (id: string, text: string): HerdrChatItem => ({ id, kind: 'assistant', text });
const tool = (id: string): HerdrChatItem => ({ id, kind: 'tool', tool: { id, name: 'Bash', done: true } });

describe('latestTurn', () => {
    it('takes the last ask and the last words after it, not the first turn', () => {
        const turn = latestTurn([
            user('u1', 'set up the repo'),
            said('a1', 'done'),
            user('u2', '修一下通知标题'),
            tool('t1'),
            said('a2', '看一下'),
            said('a3', '已修好'),
        ]);
        expect(turn).toEqual({ id: 'u2', text: 'User: 修一下通知标题\n\nAgent: 已修好' });
    });

    it('joins messages sent in a row and keys the turn by the first', () => {
        const turn = latestTurn([said('a0', 'hi'), user('u1', 'fix the build'), user('u2', 'and the tests')]);
        expect(turn).toEqual({ id: 'u1', text: 'User: fix the build\n\nand the tests' });
    });

    it('is null without a user message', () => {
        expect(latestTurn([said('a1', 'hello')])).toBeNull();
    });
});

describe('cleanTitle', () => {
    it('strips quotes, labels and trailing punctuation', () => {
        expect(cleanTitle('"Fix notification titles."')).toBe('Fix notification titles');
        expect(cleanTitle('标题：修复通知标题。\nextra')).toBe('修复通知标题');
        expect(cleanTitle('  ')).toBeNull();
        expect(cleanTitle('x'.repeat(200))).toBeNull();
    });
});

describe('TurnTitles', () => {
    it('summarizes a turn once', async () => {
        const summarize = vi.fn(async () => 'Notification titles');
        const titles = new TurnTitles(summarize);
        const turn = { id: 'u2', text: 'User: x' };
        expect(await titles.titleOf('s', turn)).toBe('Notification titles');
        expect(await titles.titleOf('s', turn)).toBe('Notification titles');
        expect(summarize).toHaveBeenCalledTimes(1);
        await titles.titleOf('s', { id: 'u3', text: 'User: y' });
        expect(summarize).toHaveBeenCalledTimes(2);
    });

    it('gives up on a slow model without failing, and keeps its late answer', async () => {
        let resolve!: (t: string) => void;
        const titles = new TurnTitles(() => new Promise(r => (resolve = r)), 10);
        const turn = { id: 'u1', text: 'User: x' };
        expect(await titles.titleOf('s', turn)).toBeNull();
        resolve('Late title');
        await new Promise(r => setTimeout(r, 0));
        expect(await titles.titleOf('s', turn)).toBe('Late title');
    });

    it('is null when the model fails', async () => {
        const titles = new TurnTitles(async () => {
            throw new Error('no model');
        });
        expect(await titles.titleOf('s', { id: 'u1', text: 'User: x' })).toBeNull();
    });
});
