/**
 * A running subagent can be told something mid-run, stopped, and listed with
 * its real state; a resume sent to a running one is refused instead of
 * starting a second run over it (Discord: SongRenShuo).
 */

import type { ModelMessage } from 'ai';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const running = new Set<string>();
const executeBg = vi.fn();
vi.mock('./agentExecutor', () => ({
    isAgentRunning: (id: string) => running.has(id),
    executeAgentWithCurrentModel: vi.fn(),
    executeAgentInBackgroundWithCurrentModel: (...a: unknown[]) => executeBg(...a),
    promoteForegroundRun: vi.fn(),
}));
vi.mock('./taskResolve', () => ({
    resolveTaskInputs: async () => ({ managedAgent: undefined, subagentType: 'general-purpose', model: undefined, fromCaller: false }),
}));
vi.mock('../database-sqlite', () => ({ databaseService: { getSqlite: () => null } }));

import {
    SUBAGENT_STEER_PREFIX,
    applySubagentSteers,
    beginSubagentRun,
    resetSubagentControlForTest,
    sendToSubagent,
    setSubagentRunMode,
    stopSubagent,
    subagentState,
    useGoSubagentControl,
} from './subagentControl';
import { createTask, getTask, setTaskPersistence, updateTaskStatus } from './taskManager';

const u = (text: string): ModelMessage => ({ role: 'user', content: text });
const texts = (m: ModelMessage[]) => m.map(x => (typeof x.content === 'string' ? x.content : JSON.stringify(x.content)));

describe('subagent control', () => {
    beforeEach(() => resetSubagentControlForTest());
    afterEach(() => {
        vi.unstubAllGlobals();
        running.clear();
        setTaskPersistence(null);
    });

    it('a message sent mid-run goes in before the next step and stays where it arrived', async () => {
        const run = beginSubagentRun('t1');
        const step0 = [u('write the release notes')];
        expect(applySubagentSteers('t1', step0)).toBe(step0);

        expect(await sendToSubagent('t1', 'no release this time')).toEqual({ ok: true, where: 'node' });
        const step1 = [...step0, u('a'), u('b')];
        const out1 = applySubagentSteers('t1', step1);
        expect(texts(out1)).toEqual(['write the release notes', 'a', 'b', SUBAGENT_STEER_PREFIX + 'no release this time']);

        const step2 = [...step1, u('c')];
        expect(texts(applySubagentSteers('t1', step2))).toEqual([
            'write the release notes',
            'a',
            'b',
            SUBAGENT_STEER_PREFIX + 'no release this time',
            'c',
        ]);
        run.end();
        expect(await sendToSubagent('t1', 'late')).toEqual({ ok: false, reason: 'not_running' });
    });

    it('stop aborts the run; the parent signal still aborts it too', async () => {
        const parent = new AbortController();
        const a = beginSubagentRun('t2', parent.signal);
        expect(await stopSubagent('t2')).toEqual({ ok: true, where: 'node' });
        expect(a.signal.aborted).toBe(true);
        a.end();

        const b = beginSubagentRun('t3', parent.signal);
        parent.abort();
        expect(b.signal.aborted).toBe(true);
        b.end();
    });

    it('a Claude Code / ACP coder takes no messages mid-run', async () => {
        const run = beginSubagentRun('t4');
        setSubagentRunMode('t4', 'acp');
        expect(await sendToSubagent('t4', 'x')).toEqual({ ok: false, reason: 'acp' });
        run.end();
    });

    it("a run Go drives is reached on Go's control route", async () => {
        const calls: unknown[] = [];
        vi.stubGlobal('fetch', async (url: string, init: { body: string; headers: Record<string, string> }) => {
            calls.push({ url, body: JSON.parse(init.body), secret: init.headers['X-Alma-Go-Secret'] });
            return new Response(JSON.stringify({ held: true }), { status: 200 });
        });
        useGoSubagentControl('http://127.0.0.1:9', 's3cret');
        const run = beginSubagentRun('t5');
        setSubagentRunMode('t5', 'go');
        expect(await sendToSubagent('t5', 'hi')).toEqual({ ok: true, where: 'go' });
        run.end();
        expect(calls).toEqual([
            { url: 'http://127.0.0.1:9/__alma_go/subagent/control', body: { op: 'send', runId: 't5', text: 'hi' }, secret: 's3cret' },
        ]);
    });

    it('a record that says running with no run behind it is terminated', () => {
        const live = new Set(['a']);
        expect(subagentState({ id: 'a', status: 'running' }, live)).toBe('running');
        expect(subagentState({ id: 'b', status: 'running' }, live)).toBe('terminated');
        expect(subagentState({ id: 'c', status: 'completed', result: { success: false, error: 'Process terminated on app restart' } }, live)).toBe('terminated');
        expect(subagentState({ id: 'd', status: 'completed', result: { success: false, error: 'boom' } }, live)).toBe('failed');
        expect(subagentState({ id: 'e', status: 'completed', result: { success: true } }, live)).toBe('completed');
    });

    it('the Task tool will not resume a run that is still going', async () => {
        setTaskPersistence({ persist() {}, log() {} });
        const t = createTask('build', 'p', 'general-purpose', undefined, undefined, true, { parentThreadId: 'th1' });
        updateTaskStatus(t.id, 'running');
        running.add(t.id);
        const { taskTool } = await import('./task');
        const out = (await taskTool.execute!(
            { description: 'build', prompt: 'also do X', resume: t.id, run_in_background: true } as never,
            { toolCallId: 'c1', messages: [] } as never
        )) as { status: string; message: string };
        expect(out.status).toBe('running');
        expect(out.message).toContain(`alma subagent send ${t.id}`);
        expect(executeBg).not.toHaveBeenCalled();
        expect(getTask(t.id)?.status).toBe('running');
    });
});

describe('crew runs a restart cut off', () => {
    it('stop counting as active once the database is open; a live one stays', async () => {
        const updates: [string, unknown][] = [];
        const sqlite = {
            prepare: () => ({ all: () => [{ taskId: 'dead' }, { taskId: 'alive' }] }),
        };
        const db = await import('../database-sqlite');
        Object.assign(db.databaseService, {
            getSqlite: () => sqlite,
            updateAgentRunByTaskId: (id: string, u: unknown) => updates.push([id, u]),
        });
        try {
            const { settleCutOffCrewRuns } = await import('./agentCrewService');
            expect(settleCutOffCrewRuns(id => id === 'alive')).toBe(1);
            expect(updates).toEqual([['dead', { status: 'failed', outputSummary: 'Process terminated on app restart' }]]);
        } finally {
            Object.assign(db.databaseService, { getSqlite: () => null });
        }
    });
});
