import { EventEmitter } from 'node:events';
import { describe, expect, it } from 'vitest';
import { handleResponsesApiRequest } from './responses-api';

/** An Express response stand-in that records what was written. */
function fakeRes() {
    const res = new EventEmitter() as EventEmitter & Record<string, any>;
    res.chunks = [] as string[];
    res.writableFinished = false;
    res.setHeader = () => {};
    res.flushHeaders = () => {};
    res.write = (s: string) => {
        res.chunks.push(s);
        return true;
    };
    res.end = () => {
        res.writableFinished = true;
        res.emit('close');
    };
    res.status = () => res;
    res.json = (v: unknown) => {
        res.chunks.push(JSON.stringify(v));
        res.end();
    };
    return res;
}

function sse(events: unknown[]): Response {
    const body = events.map(e => `data: ${JSON.stringify(e)}\n\n`).join('') + 'data: [DONE]\n\n';
    return new Response(body, { headers: { 'content-type': 'text/event-stream' } });
}

/** A stream that sends `first` (if any) and then nothing, until aborted. */
function stalled(signal: AbortSignal | null | undefined, first?: unknown): Response {
    const stream = new ReadableStream<Uint8Array>({
        start(controller) {
            if (first) controller.enqueue(new TextEncoder().encode(`data: ${JSON.stringify(first)}\n\n`));
            signal?.addEventListener('abort', () => controller.error(new Error('aborted')));
        },
    });
    return new Response(stream, { headers: { 'content-type': 'text/event-stream' } });
}

const request = { body: { model: 'm', input: 'hi', stream: true } } as any;

describe('Responses proxy: an upstream that stalls', () => {
    it('is asked again when nothing went out past response.in_progress', async () => {
        let calls = 0;
        const customFetch = (async (_url: unknown, init?: RequestInit) => {
            calls++;
            if (calls === 1) return stalled(init?.signal, { choices: [{ delta: { role: 'assistant' } }] });
            return sse([{ choices: [{ delta: { content: 'hello' } }] }, { choices: [{ delta: {}, finish_reason: 'stop' }] }]);
        }) as typeof fetch;
        const res = fakeRes();
        await handleResponsesApiRequest(request, res as any, { baseUrl: 'http://up/v1', apiKey: 'k', customFetch, chunkTimeoutMs: 50 });
        const out = res.chunks.join('');
        expect(calls).toBe(2);
        expect(out).not.toContain('response.failed');
        expect(out).toContain('response.completed');
        expect(out).toContain('hello');
    });

    it('fails once output reached the client', async () => {
        let calls = 0;
        const customFetch = (async (_url: unknown, init?: RequestInit) => {
            calls++;
            return stalled(init?.signal, { choices: [{ delta: { content: 'partial' } }] });
        }) as typeof fetch;
        const res = fakeRes();
        await handleResponsesApiRequest(request, res as any, { baseUrl: 'http://up/v1', apiKey: 'k', customFetch, chunkTimeoutMs: 50 });
        const out = res.chunks.join('');
        expect(calls).toBe(1);
        expect(out).toContain('response.failed');
        expect(out).toContain('Stream stalled');
    });
});
