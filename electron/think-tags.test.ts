import { describe, expect, it } from 'vitest';
import type { LanguageModelV3StreamPart } from '@ai-sdk/provider';
import { splitThinkText, thinkTagMiddleware, ThinkSplitter } from './think-tags';

async function run(deltas: string[]): Promise<LanguageModelV3StreamPart[]> {
    const parts: LanguageModelV3StreamPart[] = [
        { type: 'text-start', id: 't' },
        ...deltas.map(d => ({ type: 'text-delta' as const, id: 't', delta: d })),
        { type: 'text-end', id: 't' },
        { type: 'finish', finishReason: { unified: 'stop', raw: 'stop' }, usage: {} } as never,
    ];
    const res = await thinkTagMiddleware.wrapStream!({
        doStream: async () => ({ stream: new ReadableStream({ start(c) { for (const p of parts) c.enqueue(p); c.close(); } }) }),
    } as never);
    const out: LanguageModelV3StreamPart[] = [];
    const r = res.stream.getReader();
    for (;;) {
        const { done, value } = await r.read();
        if (done) return out;
        out.push(value);
    }
}

function view(parts: LanguageModelV3StreamPart[]): string[] {
    const out: string[] = [];
    for (const p of parts) {
        if (p.type === 'text-delta' || p.type === 'reasoning-delta') {
            const k = p.type === 'text-delta' ? 'text' : 'reasoning';
            const last = out[out.length - 1];
            if (last?.startsWith(`${k}:${p.id}:`)) out[out.length - 1] += p.delta;
            else out.push(`${k}:${p.id}:${p.delta}`);
        } else if (p.type !== 'finish') {
            out.push(`${p.type}:${(p as { id: string }).id}`);
        }
    }
    return out;
}

describe('think tags in the text (Discord: xiaoyumuxi)', () => {
    it('takes a <thinking> that opens a line out of the text, in its place', async () => {
        const deltas = '好的。\n<thinking>**Reproducing FIFO timeout**</thinking>刚定位到两个包超时'.match(/.{1,3}/gsu)!;
        expect(view(await run(deltas))).toEqual([
            'text-start:t',
            'text:t:好的。\n',
            'text-end:t',
            'reasoning-start:t-think-0',
            'reasoning:t-think-0:**Reproducing FIFO timeout**',
            'reasoning-end:t-think-0',
            'text-start:t-t1',
            'text:t-t1:刚定位到两个包超时',
            'text-end:t-t1',
        ]);
    });

    it('reads <think> too, at the very start', async () => {
        expect(view(await run(['<thi', 'nk>plan</th', 'ink>\n\nanswer']))).toEqual([
            'reasoning-start:t-think-0',
            'reasoning:t-think-0:plan',
            'reasoning-end:t-think-0',
            'text-start:t-t1',
            'text:t-t1:answer',
            'text-end:t-t1',
        ]);
    });

    it('leaves a tag mentioned inside a line', async () => {
        const text = 'Use `<think>` tags, e.g. a <thinking> block.';
        expect(view(await run([text]))).toEqual(['text-start:t', `text:t:${text}`, 'text-end:t']);
    });

    it('keeps a line that only starts like a tag', async () => {
        expect(view(await run(['a\n<th', 'ead>x']))).toEqual(['text-start:t', 'text:t:a\n<thead>x', 'text-end:t']);
    });

    it('ends an unclosed tag with the text', async () => {
        expect(view(await run(['<thinking>still going']))).toEqual([
            'reasoning-start:t-think-0',
            'reasoning:t-think-0:still going',
            'reasoning-end:t-think-0',
        ]);
    });

    it('passes a reply without tags through unchanged', async () => {
        expect(view(await run(['hello ', 'world']))).toEqual(['text-start:t', 'text:t:hello world', 'text-end:t']);
    });

    it('splits a whole text for doGenerate', () => {
        expect(splitThinkText('<think>a</think>\nb\n<thinking>c</thinking>d')).toEqual([
            { kind: 'reasoning', text: 'a' },
            { kind: 'text', text: 'b\n' },
            { kind: 'reasoning', text: 'c' },
            { kind: 'text', text: 'd' },
        ]);
    });

    it('holds back only what may be a closing tag', () => {
        const s = new ThinkSplitter();
        expect(s.push('<thinking>ab</thi')).toEqual([{ kind: 'open' }, { kind: 'reasoning', text: 'ab' }]);
        expect(s.push('nking>c')).toEqual([{ kind: 'close' }, { kind: 'text', text: 'c' }]);
    });
});
