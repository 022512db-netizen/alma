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
    buildSubagentListRow,
    formatStuckTaskErrorText,
    formatSubagentDuration,
    liveSubagentMeta,
    resetSubagentControlForTest,
    sendToSubagent,
    setSubagentRunMode,
    stopSubagent,
    subagentState,
    touchSubagentActivity,
    useGoSubagentControl,
} from './subagentControl';
import { createTask, findTaskByParentToolCallId, getTask, setTaskPersistence, updateTaskStatus } from './taskManager';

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

    it('tracks live startedAt/lastActivityAt across Node and Go, formats duration and stuck Task errors, and finds tasks by parentToolCallId', async () => {
        setTaskPersistence({ persist() {}, log() {} });
        const run = beginSubagentRun('node-1');
        touchSubagentActivity('node-1', '2026-12-15T02:10:00.000Z');
        vi.stubGlobal('fetch', async () =>
            new Response(
                JSON.stringify({
                    ids: ['go-1'],
                    activity: {
                        'go-1': { startedAt: '2026-12-15T02:00:00.000Z', lastActivityAt: '2026-12-15T02:08:05.000Z' },
                    },
                }),
                { status: 200 }
            )
        );
        useGoSubagentControl('http://127.0.0.1:9', 'sec');
        const { live, activity } = await liveSubagentMeta();
        expect(live.has('node-1')).toBe(true);
        expect(live.has('go-1')).toBe(true);
        expect(activity.get('node-1')?.lastActivityAt).toBe('2026-12-15T02:10:00.000Z');
        expect(activity.get('go-1')).toEqual({ startedAt: '2026-12-15T02:00:00.000Z', lastActivityAt: '2026-12-15T02:08:05.000Z' });
        run.end();

        const nowMs = Date.parse('2026-12-15T02:08:12.000Z');
        const runningRow = buildSubagentListRow(
            {
                id: 'go-1',
                description: 'Compile Android',
                subagentType: 'coder',
                agentProfileName: 'Developer',
                status: 'running',
                runInBackground: true,
                parentThreadId: 'th1',
                createdAt: '2026-12-15T01:59:50.000Z',
                updatedAt: '2026-12-15T02:00:01.000Z',
            },
            live,
            activity,
            nowMs
        );
        expect(runningRow).toMatchObject({
            id: 'go-1',
            state: 'running',
            startedAt: '2026-12-15T02:00:00.000Z',
            lastActivityAt: '2026-12-15T02:08:05.000Z',
            elapsedMs: 492000,
            elapsed: '8m12s',
        });

        const completedRow = buildSubagentListRow(
            {
                id: 'done-1',
                description: 'Run tests',
                status: 'completed',
                createdAt: '2026-12-15T01:00:00.000Z',
                startedAt: '2026-12-15T01:00:05.000Z',
                updatedAt: '2026-12-15T02:05:05.000Z',
                result: { success: true, completedAt: '2026-12-15T02:05:05.000Z' },
            },
            new Set(),
            new Map(),
            nowMs
        );
        expect(completedRow).toMatchObject({
            state: 'completed',
            startedAt: '2026-12-15T01:00:05.000Z',
            lastActivityAt: '2026-12-15T02:05:05.000Z',
            elapsedMs: 3900000,
            elapsed: '1h05m',
        });

        expect(formatSubagentDuration(0)).toBe('0s');
        expect(formatSubagentDuration(45_000)).toBe('45s');
        expect(formatSubagentDuration(492_000)).toBe('8m12s');
        expect(formatSubagentDuration(3_900_000)).toBe('1h05m');

        expect(formatStuckTaskErrorText('Stream timed out (a tool produced no output for 600s)', { id: 'ag-1', status: 'running' }, true)).toContain(
            'Subagent is still running in the background (taskId: "ag-1"). Call TaskOutput(task_id: "ag-1", block: true)'
        );
        expect(formatStuckTaskErrorText('Stream timed out (a tool produced no output for 600s)', { id: 'ag-2', status: 'completed' }, false)).toContain(
            'Subagent (taskId: "ag-2") has already completed; call TaskOutput(task_id: "ag-2", block: false)'
        );

        const spawned = createTask('gradle', 'p', 'coder', undefined, undefined, false, {
            parentThreadId: 'th-lookup',
            parentMessageId: 'msg-lookup',
            parentToolCallId: 'call-lookup',
        });
        updateTaskStatus(spawned.id, 'running');
        const found = findTaskByParentToolCallId('call-lookup', 'msg-lookup');
        expect(found?.id).toBe(spawned.id);
        expect(found?.startedAt).toBeTruthy();
        expect(found?.lastActivityAt).toBeTruthy();
    });

    it('alma subagent list CLI displays started, elapsed, and last-activity and preserves --json', async () => {
        const http = await import('node:http');
        const { execFile } = await import('node:child_process');
        const { promisify } = await import('node:util');
        const path = await import('node:path');
        const execFileAsync = promisify(execFile);
        const rows = [
            {
                id: 'sub-run-1',
                description: 'Cold Gradle build',
                subagentType: 'coder',
                agentName: 'Developer',
                state: 'running',
                runInBackground: true,
                parentThreadId: 'th-cli',
                createdAt: '2026-12-15T02:00:00.000Z',
                startedAt: '2026-12-15T02:00:00.000Z',
                updatedAt: '2026-12-15T02:08:05.000Z',
                lastActivityAt: '2026-12-15T02:08:05.000Z',
                elapsedMs: 492000,
                elapsed: '8m12s',
            },
            {
                id: 'sub-done-2',
                description: 'Lint check',
                subagentType: 'coder',
                state: 'completed',
                runInBackground: false,
                parentThreadId: 'th-cli',
                createdAt: '2026-12-15T01:50:00.000Z',
                startedAt: '2026-12-15T01:50:00.000Z',
                updatedAt: '2026-12-15T01:50:32.000Z',
                lastActivityAt: '2026-12-15T01:50:32.000Z',
                elapsedMs: 32000,
                elapsed: '32s',
            },
        ];
        const server = http.createServer((req, res) => {
            if (req.url === '/api/subagents') {
                res.writeHead(200, { 'Content-Type': 'application/json' });
                res.end(JSON.stringify({ subagents: rows }));
                return;
            }
            res.writeHead(404);
            res.end();
        });
        await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));
        const addr = server.address() as { port: number };
        try {
            const almaBin = path.resolve(process.cwd(), 'bin/alma');
            const env = { ...process.env, ALMA_API_URL: `http://127.0.0.1:${addr.port}`, ALMA_THREAD_ID: 'th-cli' };
            const { stdout: textOut } = await execFileAsync(process.execPath, [almaBin, 'subagent', 'list'], { env, encoding: 'utf-8' });
            expect(textOut).toContain('sub-run-1  running');
            expect(textOut).toContain('started 2026-12-15 02:00:00Z');
            expect(textOut).toContain('elapsed 8m12s');
            expect(textOut).toContain('last-activity 2026-12-15 02:08:05Z');
            expect(textOut).toContain('sub-done-2  completed');
            expect(textOut).toContain('elapsed 32s');

            const { stdout: jsonOut } = await execFileAsync(process.execPath, [almaBin, 'subagent', 'list', '--json'], { env, encoding: 'utf-8' });
            const parsed = JSON.parse(jsonOut);
            expect(parsed).toHaveLength(2);
            expect(parsed[0]).toMatchObject({ id: 'sub-run-1', startedAt: '2026-12-15T02:00:00.000Z', elapsed: '8m12s', lastActivityAt: '2026-12-15T02:08:05.000Z' });
        } finally {
            await new Promise<void>(resolve => server.close(() => resolve()));
        }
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
