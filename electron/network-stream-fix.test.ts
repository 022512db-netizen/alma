import { describe, expect, it } from 'vitest';
import { createParser } from 'eventsource-parser';
import { createOpenAIStreamFixTransform, isNonObjectDataLine } from './network';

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
