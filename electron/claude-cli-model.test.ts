import { EventEmitter } from 'node:events';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { PassThrough } from 'node:stream';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { LanguageModelV3StreamPart } from '@ai-sdk/provider';

const spawnMock = vi.hoisted(() => vi.fn());
vi.mock('node:child_process', () => ({ spawn: spawnMock }));
vi.mock('./claude-mcp-bridge', () => ({ MCP_SERVER_NAME: 'alma', writeMcpBridgeScript: () => '/dev/null' }));

import { createClaudeCliModel } from './claude-cli-model';

// Usage numbers recorded from a real `claude -p --output-format stream-json
// --include-partial-messages` run that made three API calls (two Bash tool
// calls, then "done"). The `result` event's usage is the SUM of the three.
const call = (cacheWrite: number, cacheRead: number, output: number, content: unknown[], stop: string) => [
    {
        type: 'stream_event',
        event: {
            type: 'message_start',
            message: { usage: { input_tokens: 2, cache_creation_input_tokens: cacheWrite, cache_read_input_tokens: cacheRead, output_tokens: 1 } },
        },
    },
    {
        type: 'assistant',
        message: { content, usage: { input_tokens: 2, cache_creation_input_tokens: cacheWrite, cache_read_input_tokens: cacheRead, output_tokens: 1 } },
    },
    {
        type: 'stream_event',
        event: {
            type: 'message_delta',
            delta: { stop_reason: stop },
            usage: { input_tokens: 2, cache_creation_input_tokens: cacheWrite, cache_read_input_tokens: cacheRead, output_tokens: output },
        },
    },
];
const RUN = [
    { type: 'system', subtype: 'init' },
    ...call(11045, 18531, 76, [{ type: 'tool_use', id: 'toolu_1', name: 'Bash', input: { command: 'echo alpha' } }], 'tool_use'),
    ...call(2308, 29576, 74, [{ type: 'tool_use', id: 'toolu_2', name: 'Bash', input: { command: 'echo beta' } }], 'tool_use'),
    ...call(121, 31884, 3, [{ type: 'text', text: 'done' }], 'end_turn'),
    {
        type: 'result',
        subtype: 'success',
        is_error: false,
        result: 'done',
        stop_reason: 'end_turn',
        num_turns: 3,
        usage: { input_tokens: 6, cache_creation_input_tokens: 13474, cache_read_input_tokens: 79991, output_tokens: 153 },
    },
];

function fakeChild(events: unknown[]) {
    const child = new EventEmitter() as EventEmitter & { stdout: PassThrough; stderr: PassThrough; stdin: PassThrough; kill: () => void; pid: number };
    child.stdout = new PassThrough();
    child.stderr = new PassThrough();
    child.stdin = new PassThrough();
    child.kill = () => undefined;
    child.pid = 4242;
    child.stdin.on('finish', () => {
        setTimeout(() => {
            child.stdout.write(events.map(e => JSON.stringify(e)).join('\n') + '\n');
            child.stdout.end();
            child.emit('close', 0);
        }, 0);
    });
    return child;
}

async function collect(stream: ReadableStream<LanguageModelV3StreamPart>) {
    const parts: LanguageModelV3StreamPart[] = [];
    const reader = stream.getReader();
    for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        parts.push(value);
    }
    return parts;
}

describe('claude-cli-model usage', () => {
    beforeEach(() => {
        spawnMock.mockReset();
        // The model refuses to start without a `claude` on PATH; the spawn is
        // mocked, so any file with that name will do (CI has no Claude Code).
        const bin = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-fake-claude-'));
        fs.writeFileSync(path.join(bin, 'claude'), '#!/bin/sh\nexit 0\n', { mode: 0o755 });
        process.env.PATH = `${bin}${path.delimiter}${process.env.PATH ?? ''}`;
    });

    it('reports the LAST API call of the run as the finish usage, not the run-cumulative result usage', async () => {
        spawnMock.mockImplementation(() => fakeChild(RUN));
        const model = createClaudeCliModel('claude-sonnet-5');
        const { stream } = await model.doStream({ prompt: [{ role: 'user', content: [{ type: 'text', text: 'go' }] }] });
        const parts = await collect(stream);
        const finish = parts.find(p => p.type === 'finish');
        expect(finish).toBeDefined();
        if (finish?.type !== 'finish') throw new Error('unreachable');
        // The context the last request occupied: 2 + 121 + 31,884 in, 3 out.
        expect(finish.usage.inputTokens).toEqual({ total: 32007, noCache: 2, cacheRead: 31884, cacheWrite: 121 });
        expect(finish.usage.outputTokens.total).toBe(3);
        // and NOT 6 + 13,474 + 79,991 = 93,471 (the sum over all three calls).
        expect(finish.usage.inputTokens.total).toBeLessThan(93471);
        expect(finish.finishReason).toMatchObject({ unified: 'stop' });
    });

    it('falls back to the result usage when the run streamed no per-call usage', async () => {
        spawnMock.mockImplementation(() => fakeChild([RUN[0], RUN[RUN.length - 1]]));
        const model = createClaudeCliModel('claude-sonnet-5');
        const { stream } = await model.doStream({ prompt: [{ role: 'user', content: [{ type: 'text', text: 'go' }] }] });
        const finish = (await collect(stream)).find(p => p.type === 'finish');
        if (finish?.type !== 'finish') throw new Error('no finish');
        expect(finish.usage.inputTokens.total).toBe(6 + 13474 + 79991);
    });
});
