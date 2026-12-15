/**
 * A running subagent can be told something mid-run, stopped, and listed with
 * its real state; a resume sent to a running one is refused instead of
 * starting a second run over it (Discord: SongRenShuo).
 */

import { stepCountIs, streamText, tool, zodSchema, type ModelMessage } from 'ai';
import { MockLanguageModelV3 } from 'ai/test';
import { z } from 'zod';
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

    it('a message sent mid-run goes in once before the next step and is not duplicated on later steps', async () => {
        const run = beginSubagentRun('t1');
        const step0 = [u('write the release notes')];
        expect(applySubagentSteers('t1', step0)).toBe(step0);

        expect(await sendToSubagent('t1', 'no release this time')).toEqual({ ok: true, where: 'node' });
        const step1 = [...step0, u('a'), u('b')];
        const out1 = applySubagentSteers('t1', step1);
        expect(texts(out1)).toEqual(['write the release notes', 'a', 'b', SUBAGENT_STEER_PREFIX + 'no release this time']);

        // AI SDK streamText persists prepareStep's returned messages into the
        // next step, so out1 already carries the steer; applying again with no
        // new steer must return the same array unchanged.
        const step2 = [...out1, u('c')];
        expect(applySubagentSteers('t1', step2)).toBe(step2);
        expect(texts(applySubagentSteers('t1', step2))).toEqual(['write the release notes', 'a', 'b', SUBAGENT_STEER_PREFIX + 'no release this time', 'c']);
        run.end();
        expect(await sendToSubagent('t1', 'late')).toEqual({ ok: false, reason: 'not_running' });
    });

    it('real streamText: two steers across parallel tool steps never duplicate or trigger MissingToolResultsError', async () => {
        const run = beginSubagentRun('stream-two-steers');
        const usage = {
            inputTokens: { total: 10, noCache: 10, cacheRead: undefined, cacheWrite: undefined },
            outputTokens: { total: 5, text: 5, reasoning: undefined },
        };
        const prompts: string[] = [];
        let callNum = 0;
        const model = new MockLanguageModelV3({
            doStream: async options => {
                prompts.push(JSON.stringify(options.prompt));
                const step = callNum++;
                return {
                    stream: new ReadableStream({
                        start(controller) {
                            controller.enqueue({ type: 'stream-start', warnings: [] });
                            if (step === 0) {
                                controller.enqueue({ type: 'tool-call', toolCallId: 'call_0', toolName: 'echo', input: '{"text":"s0"}' });
                                controller.enqueue({ type: 'finish', finishReason: { unified: 'tool-calls', raw: 'tool-calls' }, usage });
                            } else if (step === 1) {
                                controller.enqueue({
                                    type: 'tool-call',
                                    toolCallId: 'call8d837afa9151435590251b16',
                                    toolName: 'echo',
                                    input: '{"text":"p1"}',
                                });
                                controller.enqueue({
                                    type: 'tool-call',
                                    toolCallId: 'calld615426850be46b2b9a877a1',
                                    toolName: 'echo',
                                    input: '{"text":"p2"}',
                                });
                                controller.enqueue({ type: 'finish', finishReason: { unified: 'tool-calls', raw: 'tool-calls' }, usage });
                            } else if (step === 2) {
                                controller.enqueue({ type: 'tool-call', toolCallId: 'call_2', toolName: 'echo', input: '{"text":"s2"}' });
                                controller.enqueue({ type: 'finish', finishReason: { unified: 'tool-calls', raw: 'tool-calls' }, usage });
                            } else {
                                controller.enqueue({ type: 'text-start', id: 't' });
                                controller.enqueue({ type: 'text-delta', id: 't', delta: 'done' });
                                controller.enqueue({ type: 'text-end', id: 't' });
                                controller.enqueue({ type: 'finish', finishReason: { unified: 'stop', raw: 'stop' }, usage });
                            }
                            controller.close();
                        },
                    }),
                };
            },
        });
        try {
            const result = streamText({
                model,
                messages: [{ role: 'user', content: 'start task' }],
                tools: {
                    echo: tool({
                        inputSchema: zodSchema(z.object({ text: z.string() })),
                        execute: async (_input, { toolCallId }) => {
                            if (toolCallId === 'call_0') await sendToSubagent('stream-two-steers', 'first steer');
                            if (toolCallId === 'call8d837afa9151435590251b16') await sendToSubagent('stream-two-steers', 'second steer');
                            return `ok:${toolCallId}`;
                        },
                    }),
                },
                stopWhen: stepCountIs(6),
                prepareStep: async ({ messages }) => {
                    const steered = applySubagentSteers('stream-two-steers', messages);
                    return steered !== messages ? { messages: steered } : {};
                },
            });
            await result.consumeStream();
            expect(await result.text).toBe('done');
            expect(prompts).toHaveLength(4);
            expect(prompts[3].split('first steer').length - 1).toBe(1);
            expect(prompts[3].split('second steer').length - 1).toBe(1);
        } finally {
            run.end();
        }
    });

    it('real streamText: a steer followed by mid-turn compaction never re-inserts into tool-call/result pairs', async () => {
        const run = beginSubagentRun('stream-steer-compact');
        const usage = {
            inputTokens: { total: 10, noCache: 10, cacheRead: undefined, cacheWrite: undefined },
            outputTokens: { total: 5, text: 5, reasoning: undefined },
        };
        let callNum = 0;
        let compacted = false;
        const model = new MockLanguageModelV3({
            doStream: async () => {
                const step = callNum++;
                return {
                    stream: new ReadableStream({
                        start(controller) {
                            controller.enqueue({ type: 'stream-start', warnings: [] });
                            if (step === 0) {
                                controller.enqueue({ type: 'tool-call', toolCallId: 'call_0', toolName: 'echo', input: '{"text":"s0"}' });
                                controller.enqueue({ type: 'finish', finishReason: { unified: 'tool-calls', raw: 'tool-calls' }, usage });
                            } else if (step === 1) {
                                controller.enqueue({ type: 'tool-call', toolCallId: 'call_a', toolName: 'echo', input: '{"text":"a"}' });
                                controller.enqueue({ type: 'tool-call', toolCallId: 'call_b', toolName: 'echo', input: '{"text":"b"}' });
                                controller.enqueue({ type: 'finish', finishReason: { unified: 'tool-calls', raw: 'tool-calls' }, usage });
                            } else if (step === 2) {
                                controller.enqueue({ type: 'tool-call', toolCallId: 'call_c', toolName: 'echo', input: '{"text":"c"}' });
                                controller.enqueue({ type: 'finish', finishReason: { unified: 'tool-calls', raw: 'tool-calls' }, usage });
                            } else {
                                controller.enqueue({ type: 'text-start', id: 't' });
                                controller.enqueue({ type: 'text-delta', id: 't', delta: 'survived compaction' });
                                controller.enqueue({ type: 'text-end', id: 't' });
                                controller.enqueue({ type: 'finish', finishReason: { unified: 'stop', raw: 'stop' }, usage });
                            }
                            controller.close();
                        },
                    }),
                };
            },
        });
        try {
            const result = streamText({
                model,
                messages: [{ role: 'user', content: 'start task' }],
                tools: {
                    echo: tool({
                        inputSchema: zodSchema(z.object({ text: z.string() })),
                        execute: async (_input, { toolCallId }) => {
                            if (toolCallId === 'call_0') await sendToSubagent('stream-steer-compact', 'stay focused');
                            return `ok:${toolCallId}`;
                        },
                    }),
                },
                stopWhen: stepCountIs(6),
                prepareStep: async ({ stepNumber, messages }) => {
                    const steered = applySubagentSteers('stream-steer-compact', messages);
                    if (stepNumber === 2 && !compacted) {
                        compacted = true;
                        const tail = steered.slice(-2);
                        return {
                            messages: [
                                { role: 'user', content: '<context_summary>\nsummary\n</context_summary>' },
                                { role: 'user', content: '<system-reminder>\ncontinue\n</system-reminder>' },
                                ...tail,
                            ],
                        };
                    }
                    return steered !== messages ? { messages: steered } : {};
                },
            });
            await result.consumeStream();
            expect(await result.text).toBe('survived compaction');
            expect(compacted).toBe(true);
            expect(callNum).toBe(4);
        } finally {
            run.end();
        }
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
        const touchedAt = new Date(Date.now() + 60_000).toISOString();
        touchSubagentActivity('node-1', touchedAt);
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
        expect(activity.get('node-1')?.lastActivityAt).toBe(touchedAt);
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
