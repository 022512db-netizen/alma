import { describe, expect, it, vi } from 'vitest';
import type { HerdrChatItem } from './transcript';
import { cleanTitle, grounded, latestTurn, TurnTitles } from './turn-title';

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
        expect(cleanTitle('行乐<br>')).toBe('行乐');
        expect(cleanTitle('<br>')).toBeNull();
    });
    it('unwraps only a quote pair around the whole title', () => {
        expect(cleanTitle('“修复通知标题”')).toBe('修复通知标题');
        expect(cleanTitle('"Open in" menu ignores Finder')).toBe('"Open in" menu ignores Finder');
        expect(cleanTitle('Rename "foo" to "bar"')).toBe('Rename "foo" to "bar"');
        expect(cleanTitle("Explain `vp check`")).toBe('Explain `vp check`');
    });
});

describe('grounded', () => {
    const turn = 'User: 继续帮我看看后方工作流程优化的进度\n\nAgent: 开好了，One School 那边单独开了个会话';
    it('keeps a title that shares words with the turn', () => {
        expect(grounded('后方工作流程进度', turn)).toBe('后方工作流程进度');
        expect(grounded('One School workflow', turn)).toBe('One School workflow');
        expect(grounded('Fix notifications', 'User: the notification names are wrong')).toBe('Fix notifications');
    });
    it('drops a title made of words the turn never used', () => {
        expect(grounded('行乐', turn)).toBeNull();
        expect(grounded('Holiday plans', turn)).toBeNull();
    });
    it('keeps what it cannot check', () => {
        expect(grounded('UI', turn)).toBe('UI');
        expect(grounded(null, turn)).toBeNull();
    });
});

describe('TurnTitles', () => {
    it('summarizes a turn once', async () => {
        const summarize = vi.fn(async () => 'Notification titles');
        const titles = new TurnTitles(summarize);
        const turn = { id: 'u2', text: 'User: notification titles' };
        expect(await titles.titleOf('s', turn)).toBe('Notification titles');
        expect(await titles.titleOf('s', turn)).toBe('Notification titles');
        expect(summarize).toHaveBeenCalledTimes(1);
        await titles.titleOf('s', { id: 'u3', text: 'User: notification y' });
        expect(summarize).toHaveBeenCalledTimes(2);
    });

    it('gives up on a slow model without failing, and keeps its late answer', async () => {
        let resolve!: (t: string) => void;
        const titles = new TurnTitles(() => new Promise(r => (resolve = r)), 10);
        const turn = { id: 'u1', text: 'User: the late title' };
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

    it('drops a title the turn does not support', async () => {
        const titles = new TurnTitles(async () => '行乐<br>');
        expect(await titles.titleOf('s', { id: 'u1', text: 'User: 继续看看后方工作流程' })).toBeNull();
    });
});
