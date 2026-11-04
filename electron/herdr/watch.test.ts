import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { parsePrompt } from '../../src/lib/herdr/prompt';
import type { HerdrChatItem } from './transcript';
import { HerdrTaskWatches, MAX_STOPS, answerSteps, isStop, lastReply, pendingQuestion, stopBrief } from './watch';

const ask: HerdrChatItem = {
    id: 't1',
    kind: 'tool',
    tool: {
        id: 'x',
        name: 'AskUserQuestion',
        input: { questions: [{ question: 'Which database?', options: [{ label: 'SQLite', description: 'local file' }, { label: 'Postgres' }] }] },
    },
};

describe('herdr task watches', () => {
    it('counts a stop only when work ended or something now waits on the user', () => {
        expect(isStop('working', 'done')).toBe(true);
        expect(isStop('working', 'idle')).toBe(true);
        expect(isStop('working', 'blocked')).toBe(true);
        expect(isStop('done', 'blocked')).toBe(true);
        expect(isStop('idle', 'done')).toBe(false);
        expect(isStop('blocked', 'working')).toBe(false);
        expect(isStop('blocked', 'blocked')).toBe(false);
    });

    it('persists watches, starts over on a new task, and gives up after enough stops or a day', () => {
        const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'watch-')), 'w.json');
        let now = 1_000;
        const w = new HerdrTaskWatches(file, () => now);
        w.watch({ paneId: 'p1', threadId: 'main', task: 'fix it', workspace: 'alma', agent: 'claude' });
        expect(w.stopped('p1')?.stops).toBe(1);
        expect(new HerdrTaskWatches(file, () => now).get('p1')?.stops).toBe(1);
        w.watch({ paneId: 'p1', threadId: 'main', task: 'and the test', workspace: 'alma', agent: 'claude' });
        expect(w.get('p1')).toMatchObject({ task: 'and the test', stops: 0 });
        for (let i = 0; i < MAX_STOPS; i++) w.stopped('p1');
        expect(w.get('p1')).toBeUndefined();
        expect(w.stopped('nope')).toBeUndefined();
        w.watch({ paneId: 'p2', threadId: 'main', task: 't', workspace: 'alma', agent: 'claude' });
        now += 25 * 60 * 60 * 1000;
        expect(w.get('p2')).toBeUndefined();
    });

    it("reads the chat's last reply and an unanswered AskUserQuestion", () => {
        const items: HerdrChatItem[] = [
            { id: '1', kind: 'user', text: 'fix it' },
            { id: '2', kind: 'assistant', text: 'Looking.' },
            { id: '3', kind: 'assistant', text: 'Two ways to do it.' },
            ask,
        ];
        expect(lastReply(items)).toBe('Two ways to do it.');
        expect(pendingQuestion(items)).toContain('Which database?');
        expect(pendingQuestion(items)).toContain('- SQLite — local file');
        expect(pendingQuestion([...items.slice(0, 3), { ...ask, tool: { ...ask.tool!, result: 'SQLite' } }])).toBeNull();
        expect(
            lastReply([
                { id: '1', kind: 'assistant', text: 'old' },
                { id: '2', kind: 'user', text: 'new ask' },
            ])
        ).toBeNull();
    });

    it('briefs the personal agent that a stop is not a finish', () => {
        const brief = stopBrief({
            watch: { paneId: 'w1:p3', threadId: 'main', task: 'Add a cache', workspace: 'alma', agent: 'claude', stops: 1, startedAt: 0 },
            status: 'blocked',
            lastReply: null,
            question: 'Which database?',
            prompt: parsePrompt('Which database?\n❯ 1. SQLite\n  2. Postgres\n  3. Type something.'),
        });
        expect(brief).toContain('waiting on an answer');
        expect(brief).toContain('Do NOT tell the user it is done');
        expect(brief).toContain('alma herdr answer --pane w1:p3 --option <n>');
        expect(brief).toContain('1. SQLite   ← cursor');
        expect(brief).toContain('(no output)');
    });

    it('answers a choice with the keys the prompt banner presses', () => {
        const p = parsePrompt('Do you want to proceed?\n❯ 1. Yes\n  2. Yes, and don’t ask again\n  3. No')!;
        expect(answerSteps(p, { option: 3 })).toEqual([{ keys: ['down', 'down', 'enter'] }]);
        expect(answerSteps(p, { option: 1 })).toEqual([{ keys: ['enter'] }]);
        expect(answerSteps(p, { option: 9 })).toMatch(/1 to 3/);
        const free = parsePrompt('Which database?\n❯ 1. SQLite\n  2. Postgres\n  3. Type something.')!;
        expect(answerSteps(free, { option: 3 })).toMatch(/--text/);
        expect(answerSteps(free, { option: 3, text: 'DuckDB' })).toEqual([{ keys: ['down', 'down'] }, { text: 'DuckDB' }, { keys: ['enter'] }]);
        // No cursor on screen: type the option's number.
        const blind = parsePrompt('Pick one\n  1. A\n  2. B')!;
        expect(answerSteps(blind, { option: 2 })).toEqual([{ text: '2' }]);
        expect(answerSteps(blind, { submit: true })).toMatch(/no Submit/);
    });
});
