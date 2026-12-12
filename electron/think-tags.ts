/**
 * `<think>…</think>` and `<thinking>…</thinking>` that an upstream leaves in
 * the reply's text become a reasoning part (Discord: xiaoyumuxi). Some
 * OpenAI-compatible gateways put the model's reasoning summary into the
 * content wrapped in such a tag, and the chat showed the tags and the summary
 * as part of the answer.
 *
 * Only a tag that opens a line is taken (the start of the text, or right
 * after a newline), so prose or code that merely mentions `<think>` stays as
 * it was written. The text before and after the tag keeps its order around
 * the reasoning: the text part is closed at the tag and a new one opened
 * after it.
 *
 * This is the Node half of server-go/internal/turns/think.go.
 */
import type { LanguageModelV3Middleware, LanguageModelV3StreamPart } from '@ai-sdk/provider';
import { wrapLanguageModel } from 'ai';

const OPENERS: Array<[open: string, close: string]> = [
    ['<thinking>', '</thinking>'],
    ['<think>', '</think>'],
];

export type ThinkPiece = { kind: 'text' | 'reasoning'; text: string } | { kind: 'open' | 'close' };

/** ThinkSplitter splits one text part's deltas into text and reasoning. */
export class ThinkSplitter {
    private buf = '';
    private close: string | null = null;
    private lineStart = true;

    push(delta: string): ThinkPiece[] {
        this.buf += delta;
        const out: ThinkPiece[] = [];
        const text = (kind: 'text' | 'reasoning', s: string) => {
            if (s === '') return;
            out.push({ kind, text: s });
            if (kind === 'text') this.lineStart = s.endsWith('\n');
        };
        for (;;) {
            if (this.close === null) {
                let held = false;
                let opened = false;
                for (let i = 0; i <= this.buf.length; i = this.buf.indexOf('\n', i) + 1 || this.buf.length + 1) {
                    if (i === 0 && !this.lineStart) continue;
                    const rest = this.buf.slice(i);
                    if (rest === '') break;
                    const full = OPENERS.find(([o]) => rest.startsWith(o));
                    if (full) {
                        text('text', this.buf.slice(0, i));
                        out.push({ kind: 'open' });
                        this.close = full[1];
                        this.buf = rest.slice(full[0].length);
                        opened = true;
                        break;
                    }
                    if (OPENERS.some(([o]) => o.startsWith(rest))) {
                        text('text', this.buf.slice(0, i));
                        this.buf = rest;
                        held = true;
                        break;
                    }
                }
                if (opened) continue;
                if (!held) {
                    text('text', this.buf);
                    this.buf = '';
                }
                return out;
            }
            const j = this.buf.indexOf(this.close);
            if (j >= 0) {
                text('reasoning', this.buf.slice(0, j));
                out.push({ kind: 'close' });
                this.buf = this.buf.slice(j + this.close.length).replace(/^\n+/, '');
                this.close = null;
                this.lineStart = true;
                continue;
            }
            let keep = 0;
            for (let k = Math.min(this.close.length - 1, this.buf.length); k > 0; k--) {
                if (this.close.startsWith(this.buf.slice(-k))) {
                    keep = k;
                    break;
                }
            }
            text('reasoning', this.buf.slice(0, this.buf.length - keep));
            this.buf = this.buf.slice(this.buf.length - keep);
            return out;
        }
    }

    /** flush gives what is held at the end: an unclosed tag's reasoning ends there. */
    flush(): ThinkPiece[] {
        const out: ThinkPiece[] = [];
        if (this.close !== null) {
            if (this.buf) out.push({ kind: 'reasoning', text: this.buf });
            out.push({ kind: 'close' });
        } else if (this.buf) {
            out.push({ kind: 'text', text: this.buf });
        }
        this.buf = '';
        this.close = null;
        return out;
    }
}

/** splitThinkText is ThinkSplitter over a whole text, for doGenerate. */
export function splitThinkText(text: string): Array<{ kind: 'text' | 'reasoning'; text: string }> {
    const s = new ThinkSplitter();
    const pieces = [...s.push(text), ...s.flush()];
    const out: Array<{ kind: 'text' | 'reasoning'; text: string }> = [];
    for (const p of pieces) {
        if (p.kind === 'open') out.push({ kind: 'reasoning', text: '' });
        else if (p.kind === 'close') out.push({ kind: 'text', text: '' });
        else if ('text' in p) {
            const last = out[out.length - 1];
            if (last && last.kind === p.kind) last.text += p.text;
            else out.push({ kind: p.kind, text: p.text });
        }
    }
    return out.filter(p => p.text !== '');
}

const MAY_OPEN = /<think/;

export const thinkTagMiddleware: LanguageModelV3Middleware = {
    specificationVersion: 'v3',
    wrapGenerate: async ({ doGenerate }) => {
        const res = await doGenerate();
        if (!res.content.some(p => p.type === 'text' && MAY_OPEN.test(p.text))) return res;
        const content: typeof res.content = [];
        for (const p of res.content) {
            if (p.type !== 'text' || !MAY_OPEN.test(p.text)) {
                content.push(p);
                continue;
            }
            for (const piece of splitThinkText(p.text)) {
                content.push(piece.kind === 'text' ? { ...p, text: piece.text } : { type: 'reasoning', text: piece.text });
            }
        }
        return { ...res, content };
    },
    wrapStream: async ({ doStream }) => {
        const { stream, ...rest } = await doStream();
        type Open = {
            split: ThinkSplitter;
            start: Extract<LanguageModelV3StreamPart, { type: 'text-start' }>;
            /** The text part open now, if one is. */
            textId: string | null;
            n: number;
            reasoningId: string | null;
        };
        const open = new Map<string, Open>();
        const emit = (o: Open, pieces: ThinkPiece[], c: TransformStreamDefaultController<LanguageModelV3StreamPart>) => {
            for (const p of pieces) {
                if (p.kind === 'open') {
                    if (o.textId) c.enqueue({ type: 'text-end', id: o.textId });
                    o.textId = null;
                    o.reasoningId = `${o.start.id}-think-${o.n++}`;
                    c.enqueue({ type: 'reasoning-start', id: o.reasoningId });
                } else if (p.kind === 'close') {
                    if (o.reasoningId) c.enqueue({ type: 'reasoning-end', id: o.reasoningId });
                    o.reasoningId = null;
                } else if (p.kind === 'reasoning') {
                    if (o.reasoningId) c.enqueue({ type: 'reasoning-delta', id: o.reasoningId, delta: p.text });
                } else if (p.kind === 'text') {
                    if (!o.textId) {
                        o.textId = o.n === 0 ? o.start.id : `${o.start.id}-t${o.n}`;
                        c.enqueue({ ...o.start, id: o.textId });
                    }
                    c.enqueue({ type: 'text-delta', id: o.textId, delta: p.text });
                }
            }
        };
        return {
            ...rest,
            stream: stream.pipeThrough(
                new TransformStream<LanguageModelV3StreamPart, LanguageModelV3StreamPart>({
                    transform(chunk, c) {
                        if (chunk.type === 'text-start') {
                            open.set(chunk.id, { split: new ThinkSplitter(), start: chunk, textId: null, n: 0, reasoningId: null });
                            return;
                        }
                        const o = open.get((chunk as { id?: string }).id ?? '');
                        if (chunk.type === 'text-delta' && o) {
                            emit(o, o.split.push(chunk.delta), c);
                            return;
                        }
                        if (chunk.type === 'text-end' && o) {
                            emit(o, o.split.flush(), c);
                            open.delete(chunk.id);
                            // A text part that was all reasoning still opens and
                            // closes, as the upstream sent one.
                            if (!o.textId && o.n === 0) c.enqueue(o.start);
                            if (o.textId || o.n === 0) c.enqueue({ ...chunk, id: o.textId ?? o.start.id });
                            return;
                        }
                        c.enqueue(chunk);
                    },
                    flush(c) {
                        for (const [id, o] of open) {
                            emit(o, o.split.flush(), c);
                            if (o.textId) c.enqueue({ type: 'text-end', id: o.textId });
                            open.delete(id);
                        }
                    },
                })
            ),
        };
    },
};

export function withThinkTags<T>(model: T): T {
    return wrapLanguageModel({ model: model as never, middleware: thinkTagMiddleware as never }) as unknown as T;
}
