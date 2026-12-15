import { describe, expect, it } from 'vitest';
import { createParser } from 'eventsource-parser';
import {
    ALMA_ACTIVITY_KEY_HEADER,
    addSSEActivityListener,
    addSSEKeepaliveListener,
    createOpenAIStreamFixTransform,
    isKeepaliveSSELine,
    isNonObjectDataLine,
    wrapFetchWithOpenAIStreamFix,
} from './network';

async function runTransform(input: string): Promise<string> {
    const encoder = new TextEncoder();
    const source = new ReadableStream<Uint8Array>({
        start(controller) {
            controller.enqueue(encoder.encode(input));
            controller.close();
        },
    });
    return new Response(source.pipeThrough(createOpenAIStreamFixTransform())).text();
}

function parseEvents(text: string): string[] {
    const events: string[] = [];
    const parser = createParser({ onEvent: e => events.push(e.data) });
    parser.feed(text);
    return events;
}

describe('isNonObjectDataLine', () => {
    it('flags bare JSON values', () => {
        expect(isNonObjectDataLine('data: null')).toBe(true);
        expect(isNonObjectDataLine('data:null')).toBe(true);
        expect(isNonObjectDataLine('data: 42')).toBe(true);
        expect(isNonObjectDataLine('data: "ping"')).toBe(true);
    });

    it('keeps objects, [DONE], empty and non-JSON data', () => {
        expect(isNonObjectDataLine('data: {"a":1}')).toBe(false);
        expect(isNonObjectDataLine('data: [DONE]')).toBe(false);
        expect(isNonObjectDataLine('data: ')).toBe(false);
        expect(isNonObjectDataLine('data: not json')).toBe(false);
        expect(isNonObjectDataLine(': keepalive')).toBe(false);
    });
});

describe('createOpenAIStreamFixTransform', () => {
    it('drops a `data: null` event between chunks without breaking the stream', async () => {
        const chunk = (content: string) =>
            `data: ${JSON.stringify({ id: 'x', object: 'chat.completion.chunk', created: 1, model: 'm', choices: [{ index: 0, delta: { content } }] })}\n\n`;
        const out = await runTransform(chunk('Hel') + 'data: null\n\n' + chunk('lo') + 'data: [DONE]\n\n');
        const events = parseEvents(out);
        expect(events).toHaveLength(3);
        expect(events.map(e => (e === '[DONE]' ? e : JSON.parse(e).choices[0].delta.content))).toEqual(['Hel', 'lo', '[DONE]']);
    });
});

describe('SSE activity keepalive is scoped to its own generation', () => {
    const sseResponse = () => new Response('data: {"a":1}\n\n: ping\n\n', { headers: { 'content-type': 'text/event-stream' } });

    async function stream(headers?: Record<string, string>) {
        const fetchFn = wrapFetchWithOpenAIStreamFix((async () => sseResponse()) as typeof fetch);
        const res = await fetchFn('https://example.test/v1/chat/completions', headers ? { headers } : undefined);
        await res.text();
    }

    it('wakes only the listener whose key the request carries', async () => {
        let mine = 0;
        let other = 0;
        const offMine = addSSEActivityListener('turn-a', () => mine++);
        const offOther = addSSEActivityListener('turn-b', () => other++);
        try {
            await stream({ [ALMA_ACTIVITY_KEY_HEADER]: 'turn-a' });
            expect(mine).toBeGreaterThan(0);
            expect(other).toBe(0);
        } finally {
            offMine();
            offOther();
        }
    });

    it('untagged SSE traffic (title generation, memory) keeps no turn alive', async () => {
        let calls = 0;
        const off = addSSEActivityListener('stuck-turn', () => calls++);
        try {
            await stream();
            await stream({ 'x-other': '1' });
            expect(calls).toBe(0);
        } finally {
            off();
        }
    });

    it('unsubscribing one listener leaves the others on the same key', async () => {
        let a = 0;
        let b = 0;
        const offA = addSSEActivityListener('turn-c', () => a++);
        const offB = addSSEActivityListener('turn-c', () => b++);
        offA();
        try {
            await stream({ [ALMA_ACTIVITY_KEY_HEADER]: 'turn-c' });
            expect(a).toBe(0);
            expect(b).toBeGreaterThan(0);
        } finally {
            offB();
        }
    });
});

describe('gateway keepalives are not activity', () => {
    it('tells keepalive lines from output', () => {
        expect(isKeepaliveSSELine(': keepalive')).toBe(true);
        expect(isKeepaliveSSELine('event: ping')).toBe(true);
        expect(isKeepaliveSSELine('data: {"type":"ping"}')).toBe(true);
        expect(isKeepaliveSSELine('event: response.in_progress')).toBe(true);
        expect(isKeepaliveSSELine('data: {"type":"response.in_progress","response":{"id":"r","status":"in_progress","output":[{"type":"message"}]}}')).toBe(true);
        expect(isKeepaliveSSELine('data: {"type":"response.output_text.delta","delta":"hi"}')).toBe(false);
        expect(isKeepaliveSSELine('event: response.reasoning_summary_text.delta')).toBe(false);
        expect(isKeepaliveSSELine('data: {"choices":[{"delta":{"content":"\\"type\\":\\"ping\\""}}]}')).toBe(false);
        expect(isKeepaliveSSELine('data: [DONE]')).toBe(false);
    });

    it('a stream of only keepalives (upstream hung behind Magpie) wakes no watchdog', async () => {
        let calls = 0;
        let keepalives = 0;
        const off = addSSEActivityListener('hung-turn', () => calls++);
        const offKa = addSSEKeepaliveListener('hung-turn', () => keepalives++);
        const body =
            'event: response.created\ndata: {"type":"response.created","response":{}}\n\n' +
            ': keepalive\n\n'.repeat(3) +
            'event: response.in_progress\ndata: {"type":"response.in_progress","response":{}}\n\n'.repeat(3);
        try {
            const fetchFn = wrapFetchWithOpenAIStreamFix((async () => new Response(body, { headers: { 'content-type': 'text/event-stream' } })) as typeof fetch);
            await (await fetchFn('https://example.test/v1/responses', { headers: { [ALMA_ACTIVITY_KEY_HEADER]: 'hung-turn' } })).text();
            expect(calls).toBe(0);
            expect(keepalives).toBeGreaterThan(0);
        } finally {
            off();
            offKa();
        }
    });

    it('separates normal data lines, one-shot opening lifecycle events, and explicit keepalives', async () => {
        async function runStream(key: string, body: string) {
            let activity = 0;
            let keepalive = 0;
            const offAct = addSSEActivityListener(key, () => activity++);
            const offKa = addSSEKeepaliveListener(key, () => keepalive++);
            try {
                const fetchFn = wrapFetchWithOpenAIStreamFix((async () => new Response(body, { headers: { 'content-type': 'text/event-stream' } })) as typeof fetch);
                await (await fetchFn('https://example.test/v1/responses', { headers: { [ALMA_ACTIVITY_KEY_HEADER]: key } })).text();
                return { activity, keepalive };
            } finally {
                offAct();
                offKa();
            }
        }

        // Normal data token wakes activity ONLY, never keepalive.
        expect(await runStream('k-data', 'data: {"choices":[{"delta":{"content":"正在生成 Excel..."}}]}\n\n')).toEqual({ activity: 1, keepalive: 0 });
        // Opening response.created + single response.in_progress wake neither (silent reasoning keeps full streamMs).
        expect(
            await runStream(
                'k-open',
                'event: response.created\ndata: {"type":"response.created","response":{}}\n\nevent: response.in_progress\ndata: {"type":"response.in_progress","response":{}}\n\n'
            )
        ).toEqual({ activity: 0, keepalive: 0 });
        // Repeated response.in_progress wakes keepalive ONLY.
        const rep = await runStream(
            'k-rep',
            'event: response.in_progress\ndata: {"type":"response.in_progress","response":{}}\n\nevent: response.in_progress\ndata: {"type":"response.in_progress","response":{}}\n\n'
        );
        expect(rep.activity).toBe(0);
        expect(rep.keepalive).toBeGreaterThan(0);
        // Magpie `: keepalive` and Anthropic `ping` wake keepalive ONLY.
        expect(await runStream('k-ka', ': keepalive\n\nevent: ping\ndata: {"type":"ping"}\n\n')).toEqual({ activity: 0, keepalive: 3 });
    });
});
