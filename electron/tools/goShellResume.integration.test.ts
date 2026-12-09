import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import http from 'node:http';
import type { AddressInfo } from 'node:net';
import { streamText, stepCountIs, tool, zodSchema, type ModelMessage } from 'ai';
import { MockLanguageModelV3 } from 'ai/test';
import { z } from 'zod';
import { bashOutputTool } from './bashOutput';
import { killShellTool } from './killShell';
import { useGoShells } from './shellManager';
import { setBackgroundConsumedHandler } from '../services/backgroundTaskResume';

// X: @JonahFu (0.4.2011): a chat started a background task, the task
// finished, the conversation went on — and the task was launched and run a
// second time.
//
// Turn 1 runs in Go, whose native Bash starts the shell in the Go server.
// Its completion resumes the thread in a Node turn (flushBgResume), whose
// BashOutput looked only in Node's own shellManager: "Background shell … not
// found". Told its task had finished but unable to read the result, the
// model ran the command again. The resumed turn here is the same: a model
// that reads the task's output, and runs the task again only when it cannot.

const SECRET = 'test-secret';
const GO_SHELL = 'go-shell-1';

type GoShell = { stdout: string; running: boolean; exitCode?: number; signal?: string };

let server: http.Server;
let base = '';
let shells: Map<string, GoShell>;
let requests: { op: string; id: string; waitMs?: number; secret?: string }[];

beforeEach(async () => {
    shells = new Map([[GO_SHELL, { stdout: 'built\n', running: false, exitCode: 0 }]]);
    requests = [];
    // The Go server's ShellNodePath (server-go/internal/turns/shell_node.go).
    server = http.createServer((req, res) => {
        let body = '';
        req.on('data', chunk => (body += chunk));
        req.on('end', () => {
            const secret = req.headers['x-alma-go-secret'] as string | undefined;
            if (req.url !== '/__alma_go/bash/shell' || secret !== SECRET) {
                res.writeHead(404).end();
                return;
            }
            const r = JSON.parse(body) as { op: string; id: string; waitMs?: number };
            requests.push({ ...r, secret });
            const shell = shells.get(r.id);
            res.setHeader('Content-Type', 'application/json');
            if (!shell) return res.end(JSON.stringify({ found: false }));
            if (r.op === 'kill') {
                const killed = shell.running;
                if (killed) Object.assign(shell, { running: false, signal: 'SIGTERM' });
                return res.end(JSON.stringify({ found: true, killed, signal: shell.signal ?? null }));
            }
            res.end(
                JSON.stringify({
                    found: true,
                    shell: {
                        id: r.id,
                        command: 'pnpm build',
                        stdout: shell.stdout,
                        stderr: '',
                        stdoutTruncated: false,
                        stderrTruncated: false,
                        running: shell.running,
                        exitCode: shell.exitCode,
                        signal: shell.signal,
                        startedAt: '2026-12-09T00:00:00.000Z',
                        finishedAt: shell.running ? undefined : '2026-12-09T00:00:05.000Z',
                        timedOut: false,
                    },
                })
            );
        });
    });
    await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));
    base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});

afterEach(async () => {
    useGoShells('', '');
    setBackgroundConsumedHandler(null);
    await new Promise(resolve => server.close(resolve));
});

const finish = (calls: boolean) => ({
    type: 'finish' as const,
    finishReason: { unified: calls ? ('tool-calls' as const) : ('stop' as const), raw: calls ? 'tool_calls' : 'stop' },
    usage: {
        inputTokens: { total: 1, noCache: 1, cacheRead: undefined, cacheWrite: undefined },
        outputTokens: { total: 1, text: 1, reasoning: undefined },
    },
});

/** The background resume's Node turn; returns how often the task ran in it. */
async function resumedTurn(): Promise<number> {
    let runs = 0;
    const model = new MockLanguageModelV3({
        doStream: async ({ prompt }) => {
            const last = [...prompt].reverse().find(m => m.role === 'tool');
            const lastText = JSON.stringify(last?.content ?? '');
            const step = prompt.filter(m => m.role === 'assistant').length;
            return {
                stream: new ReadableStream({
                    start(controller) {
                        controller.enqueue({ type: 'stream-start', warnings: [] });
                        if (step === 0) {
                            controller.enqueue({ type: 'tool-call', toolCallId: 'read', toolName: 'BashOutput', input: JSON.stringify({ bash_id: GO_SHELL }) });
                            controller.enqueue(finish(true));
                        } else if (step === 1 && lastText.includes('not found')) {
                            controller.enqueue({ type: 'tool-call', toolCallId: 'rerun', toolName: 'Bash', input: JSON.stringify({ command: 'pnpm build' }) });
                            controller.enqueue(finish(true));
                        } else {
                            controller.enqueue({ type: 'text-start', id: 't' });
                            controller.enqueue({ type: 'text-delta', id: 't', delta: 'The build finished.' });
                            controller.enqueue({ type: 'text-end', id: 't' });
                            controller.enqueue(finish(false));
                        }
                        controller.close();
                    },
                }),
            };
        },
    });
    const result = streamText({
        model,
        messages: [
            {
                role: 'user',
                content: `<system-reminder>Background task ${GO_SHELL} finished. Read its output with BashOutput.</system-reminder>`,
            },
        ] as ModelMessage[],
        tools: {
            BashOutput: bashOutputTool,
            KillShell: killShellTool,
            Bash: tool({
                inputSchema: zodSchema(z.object({ command: z.string() })),
                execute: async () => {
                    runs++;
                    return 'built';
                },
            }),
        },
        stopWhen: stepCountIs(5),
    });
    await result.text;
    return runs;
}

describe('a Node turn reads the background shell a Go turn started', () => {
    it('without the Go shell route the resumed turn runs the finished task again (the reported bug)', async () => {
        expect(await resumedTurn()).toBe(1);
    });

    it('the resumed turn reads the finished task from Go and does not run it again', async () => {
        const consumed: string[] = [];
        setBackgroundConsumedHandler(id => consumed.push(id));
        useGoShells(base, SECRET);
        expect(await resumedTurn()).toBe(0);
        expect(requests).toEqual([{ op: 'output', id: GO_SHELL, waitMs: 30_000, secret: SECRET }]);
        // The completion was read in-turn: no second wake-up for it.
        expect(consumed).toEqual([GO_SHELL]);
    });

    it('BashOutput returns the Go shell output like its own, and KillShell stops a Go shell', async () => {
        useGoShells(base, SECRET);
        shells.set('go-shell-2', { stdout: 'serving\n', running: true });
        const options = { toolCallId: 'c', messages: [], context: {} };
        const out = await bashOutputTool.execute!({ bash_id: 'go-shell-2', block: false }, options);
        expect(out).toMatchObject({ bash_id: 'go-shell-2', stdout: 'serving\n', running: true, exitCode: null, finishedAt: null });
        expect(requests.at(-1)).toMatchObject({ op: 'output', waitMs: 0 });
        expect(await killShellTool.execute!({ shell_id: 'go-shell-2' }, options)).toEqual({ shell_id: 'go-shell-2', killed: true, signal: 'SIGTERM' });
        expect(await killShellTool.execute!({ shell_id: 'nope' }, options)).toEqual({ shell_id: 'nope', killed: false, signal: null });
        await expect(bashOutputTool.execute!({ bash_id: 'nope', block: false }, options)).rejects.toThrow('not found');
    });
});
