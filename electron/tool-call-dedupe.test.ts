import { describe, expect, it, vi } from 'vitest';

import { dedupeToolCallIds, dedupeToolCallStream } from './tool-call-dedupe';

type Msg = { role: string; content: Array<Record<string, unknown>> };
const call = (id: string, input: unknown = { cmd: 'ls' }) => ({ type: 'tool-call', toolCallId: id, toolName: 'Bash', input });
const result = (id: string, value = 'ok') => ({ type: 'tool-result', toolCallId: id, toolName: 'Bash', output: { type: 'text', value } });

describe('dedupeToolCallIds', () => {
    it('returns the same prompt when every id is unique', () => {
        const prompt: Msg[] = [
            { role: 'assistant', content: [call('a'), call('b')] },
            { role: 'tool', content: [result('a'), result('b')] },
        ];
        expect(dedupeToolCallIds(prompt)).toBe(prompt);
    });

    it('drops a re-emitted call and its extra result (Discord: haohaolalahao, "Duplicate call_id")', () => {
        vi.spyOn(console, 'warn').mockImplementation(() => {});
        const prompt: Msg[] = [
            { role: 'user', content: [{ type: 'text', text: 'hi' }] },
            { role: 'assistant', content: [call('call_00_x'), call('call_00_x')] },
            { role: 'tool', content: [result('call_00_x', 'first'), result('call_00_x', 'second')] },
        ];
        const out = dedupeToolCallIds(prompt);
        expect(out[1].content).toEqual([call('call_00_x')]);
        expect(out[2].content).toEqual([result('call_00_x', 'first')]);
    });

    it('renames a reused id in a later step and pairs it with its own result', () => {
        vi.spyOn(console, 'warn').mockImplementation(() => {});
        const prompt: Msg[] = [
            { role: 'assistant', content: [call('call_00_x', { cmd: 'ls' })] },
            { role: 'tool', content: [result('call_00_x', 'ls out')] },
            { role: 'assistant', content: [call('call_00_x', { cmd: 'pwd' })] },
            { role: 'tool', content: [result('call_00_x', 'pwd out')] },
        ];
        const out = dedupeToolCallIds(prompt);
        const ids = out.flatMap(m => m.content.map(p => p.toolCallId));
        expect(new Set(ids.filter((_, i) => i % 2 === 0)).size).toBe(2);
        expect(out[2].content[0]).toMatchObject({ toolCallId: 'call_00_x_dup_1', input: { cmd: 'pwd' } });
        expect(out[3].content[0]).toMatchObject({ toolCallId: 'call_00_x_dup_1', output: { value: 'pwd out' } });
        expect(out[1].content[0]).toMatchObject({ toolCallId: 'call_00_x', output: { value: 'ls out' } });
    });

    it('drops a tool message left empty by the dedupe', () => {
        vi.spyOn(console, 'warn').mockImplementation(() => {});
        const prompt: Msg[] = [
            { role: 'assistant', content: [call('a'), call('a')] },
            { role: 'tool', content: [result('a')] },
            { role: 'tool', content: [result('a')] },
        ];
        const out = dedupeToolCallIds(prompt);
        expect(out.map(m => m.role)).toEqual(['assistant', 'tool']);
    });
});

describe('dedupeToolCallStream', () => {
    it('drops a tool call streamed twice in one response', async () => {
        vi.spyOn(console, 'warn').mockImplementation(() => {});
        const parts = [
            { type: 'tool-input-start', id: 'a', toolName: 'Bash' },
            { type: 'tool-input-delta', id: 'a', delta: '{}' },
            { type: 'tool-input-end', id: 'a' },
            { type: 'tool-call', toolCallId: 'a', toolName: 'Bash', input: '{}' },
            { type: 'tool-input-start', id: 'a', toolName: 'Bash' },
            { type: 'tool-input-delta', id: 'a', delta: '{}' },
            { type: 'tool-input-end', id: 'a' },
            { type: 'tool-call', toolCallId: 'a', toolName: 'Bash', input: '{}' },
            { type: 'finish' },
        ];
        const stream = new ReadableStream({
            start(c) {
                parts.forEach(p => c.enqueue(p));
                c.close();
            },
        });
        const out: unknown[] = [];
        const reader = dedupeToolCallStream(stream).getReader();
        for (;;) {
            const { done, value } = await reader.read();
            if (done) break;
            out.push(value);
        }
        expect(out).toEqual([...parts.slice(0, 4), parts[8]]);
    });
});
