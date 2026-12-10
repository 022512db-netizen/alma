import { describe, expect, it } from 'vitest';
import type { LanguageModelV3StreamPart } from '@ai-sdk/provider';
import { hermesToolMiddleware } from '@ai-sdk-tool/parser';
import { simulateReadableStream, wrapLanguageModel } from 'ai';
import { MockLanguageModelV3 } from 'ai/test';
import { createSplitToolCallStitcher, splitToolCallMiddleware } from './hermes-split-tool-calls';

type Part = LanguageModelV3StreamPart;

function parts(reason: string[], text: string[]): Part[] {
    const ps: Part[] = [];
    if (reason.length) {
        ps.push({ type: 'reasoning-start', id: 'r' } as Part);
        for (const d of reason) ps.push({ type: 'reasoning-delta', id: 'r', delta: d } as Part);
        ps.push({ type: 'reasoning-end', id: 'r' } as Part);
    }
    if (text.length) {
        ps.push({ type: 'text-start', id: 't' } as Part);
        for (const d of text) ps.push({ type: 'text-delta', id: 't', delta: d } as Part);
        ps.push({ type: 'text-end', id: 't' } as Part);
    }
    ps.push({ type: 'finish', finishReason: { unified: 'stop', raw: 'stop' }, usage: {} } as unknown as Part);
    return ps;
}

function run(ps: Part[]): string {
    const s = createSplitToolCallStitcher();
    const out = [...ps.flatMap(p => s.push(p)), ...s.end()];
    let r = '';
    let reasoning = '';
    let text = '';
    const flush = () => {
        if (reasoning) r += `R[${reasoning}]`;
        if (text) r += `T[${text}]`;
        reasoning = text = '';
    };
    for (const p of out) {
        if (p.type === 'reasoning-delta') reasoning += p.delta;
        else if (p.type === 'text-delta') text += p.delta;
        else {
            flush();
            r += `${p.type} `;
        }
    }
    flush();
    return r.trim();
}

const call = '{"name":"Bash","arguments":{"command":"ls -la"}}';

// A <tool_call> opened in the thinking and closed in the answer reaches hermes
// whole, instead of a bare </tool_call> in the reply (Discord: WuSix).
describe('hermes split tool calls', () => {
    it('moves a call closed in the answer out of the thinking', () => {
        expect(run(parts(['let me look.\n<tool_', 'call>' + call], ['</tool_call>']))).toBe(
            `reasoning-start R[let me look.\n]reasoning-end text-start T[<tool_call>${call}</tool_call>]text-end finish`
        );
    });
    it('joins JSON split across thinking and answer', () => {
        expect(run(parts(['x <tool_call>', '{"name":"Bash",'], ['"arguments":{"command":"ls"}}', '</tool_', 'call>']))).toBe(
            'reasoning-start R[x ]reasoning-end text-start T[<tool_call>{"name":"Bash","arguments":{"command":"ls"}}</tool_call>]text-end finish'
        );
    });
    it('leaves a call closed inside the thinking alone', () => {
        const r = `plan: <tool_call>${call}</tool_call> then`;
        expect(run(parts([r], ['Done.']))).toBe(`reasoning-start R[${r}]reasoning-end text-start T[Done.]text-end finish`);
    });
    it('gives the tag back to the thinking when the answer never closes it', () => {
        expect(run(parts(['the format is <tool_call>'], ['Here is the answer.']))).toBe(
            'reasoning-start R[the format is <tool_call>]reasoning-end text-start T[Here is the answer.]text-end finish'
        );
    });
    it('releases a partial tag at the end of the thinking', () => {
        expect(run(parts(['hmm <tool'], ['Hi']))).toBe('reasoning-start R[hmm <tool]reasoning-end text-start T[Hi]text-end finish');
    });
    it('passes plain text through', () => {
        expect(run(parts([], ['Hello ', 'world']))).toBe('text-start T[Hello world]text-end finish');
    });
    it('runs the call through hermes', async () => {
        const model = wrapLanguageModel({
            model: new MockLanguageModelV3({
                doStream: async () => ({
                    stream: simulateReadableStream({
                        chunks: parts(['let me look.\n<tool_call>' + call], ['</tool_call>']),
                    }),
                }),
            }),
            middleware: [hermesToolMiddleware as any, splitToolCallMiddleware],
        });
        const res = await model.doStream({
            prompt: [{ role: 'user', content: [{ type: 'text', text: 'hi' }] }],
            tools: [
                {
                    type: 'function',
                    name: 'Bash',
                    inputSchema: { type: 'object', properties: { command: { type: 'string' } }, required: ['command'] },
                },
            ],
        } as any);
        const got: Part[] = [];
        const reader = res.stream.getReader();
        for (;;) {
            const { done, value } = await reader.read();
            if (done) break;
            got.push(value as Part);
        }
        const calls = got.filter(p => p.type === 'tool-call') as any[];
        expect(calls.map(c => [c.toolName, JSON.parse(c.input)])).toEqual([['Bash', { command: 'ls -la' }]]);
        expect(
            got
                .filter(p => p.type === 'text-delta')
                .map((p: any) => p.delta)
                .join('')
        ).not.toContain('tool_call');
    });
});
