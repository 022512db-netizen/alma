import { afterEach, describe, expect, it, vi } from 'vitest';

const tasks = new Map<string, Record<string, any>>();
const running = new Set<string>();
let listener: ((id: string, messagesOnly: boolean) => void) | null = null;
vi.mock('./tools/taskManager', () => ({
    listTasks: () => [...tasks.values()],
    getTask: (id: string) => tasks.get(id),
    isTaskAgentRunning: (id: string) => running.has(id),
    onTaskRecordChange: (l: typeof listener) => {
        listener = l;
    },
}));

import { goTasksMirrorOn, startGoTasksMirror, stopGoTasksMirror } from './go-tasks-mirror';

const tick = () => new Promise(r => setTimeout(r, 0));

describe('go-tasks-mirror', () => {
    afterEach(() => {
        stopGoTasksMirror();
        tasks.clear();
        running.clear();
    });

    it('sends a snapshot, then each change in order', async () => {
        tasks.set('a', { id: 'a', status: 'completed', messages: [{ role: 'assistant', content: 'x' }] });
        const bodies: any[] = [];
        startGoTasksMirror(async b => bodies.push(b));
        expect(goTasksMirrorOn()).toBe(true);
        await tick();
        expect(bodies).toEqual([
            {
                snapshot: true,
                records: [
                    {
                        id: 'a',
                        text: '{"id":"a","status":"completed","messages":[{"role":"assistant","content":"x"}]}',
                        listText: '{"id":"a","status":"completed"}',
                        running: false,
                    },
                ],
            },
        ]);

        tasks.set('b', { id: 'b', status: 'running' });
        running.add('b');
        listener!('b', false);
        listener!('b', false);
        await tick();
        expect(bodies[1]).toEqual({ records: [{ id: 'b', text: '{"id":"b","status":"running"}', listText: '{"id":"b","status":"running"}', running: true }] });

        // Log entries alone wait a little and are sent together.
        vi.useFakeTimers();
        try {
            tasks.get('b')!.messages = [{ role: 'assistant', content: '1' }];
            listener!('b', true);
            listener!('b', true);
            await vi.advanceTimersByTimeAsync(300);
        } finally {
            vi.useRealTimers();
        }
        await tick();
        expect(bodies.length).toBe(3);
        expect(bodies[2].records[0].text).toContain('"content":"1"');
    });

    it('sends a snapshot again after a failed push', async () => {
        tasks.set('a', { id: 'a' });
        let fail = true;
        const bodies: any[] = [];
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        startGoTasksMirror(async b => {
            if (fail) {
                fail = false;
                throw new Error('down');
            }
            bodies.push(b);
        });
        await tick();
        tasks.set('c', { id: 'c' });
        listener!('c', false);
        await tick();
        await tick();
        expect(bodies).toEqual([
            {
                snapshot: true,
                records: [
                    { id: 'a', text: '{"id":"a"}', listText: '{"id":"a"}', running: false },
                    { id: 'c', text: '{"id":"c"}', listText: '{"id":"c"}', running: false },
                ],
            },
        ]);
        warn.mockRestore();
    });
});
