/**
 * A thinking model on the hermes path (DeepSeek through a routing group with
 * no catalog entry) sometimes opens its <tool_call> while still reasoning and
 * closes it in the answer: the reasoning ends in `<tool_call>{"name":"Bash",…`
 * and the text starts with the rest and `</tool_call>`. hermesToolMiddleware
 * only reads text, so the call never ran and the reply showed a bare
 * `</tool_call>` after the thinking (Discord: WuSix).
 *
 * This sits under hermes and moves such a call back into the text: reasoning
 * is held from an unclosed <tool_call>; a call closed inside the reasoning is
 * released there untouched, and a held one is handed to the text only once
 * the text closes it. Anything else (a finish, another part, too much text
 * without a close) releases the hold as the reasoning it was.
 * Mirrors server-go/internal/hermes/split.go.
 */
import type { LanguageModelV3Middleware, LanguageModelV3StreamPart } from '@ai-sdk/provider';

const OPEN = '<tool_call>';
const CLOSE = '</tool_call>';
export const MAX_SPLIT_TOOL_CALL_HOLD = 64 << 10;

function partialStart(text: string, searched: string): number {
    for (let i = Math.max(0, text.length - searched.length + 1); i < text.length; i++) {
        if (searched.startsWith(text.slice(i))) return i;
    }
    return -1;
}

/** How much of buf can go out as reasoning now; the rest is an open call (or a partial open tag) to hold. */
export function splitReasoningHold(buf: string): number {
    let done = 0;
    for (;;) {
        const open = buf.indexOf(OPEN, done);
        if (open < 0) break;
        const close = buf.indexOf(CLOSE, open + OPEN.length);
        if (close < 0) return buf.length - open > MAX_SPLIT_TOOL_CALL_HOLD ? buf.length : open;
        done = close + CLOSE.length;
    }
    const p = partialStart(buf.slice(done), OPEN);
    return p >= 0 ? done + p : buf.length;
}

type Part = LanguageModelV3StreamPart;

export function createSplitToolCallStitcher() {
    let rId = '';
    let rBuf = '';
    let pending = false;
    let rEnd: Part | null = null;
    let held: Part[] = [];
    let tId = '';
    let tBuf = '';
    let out: Part[] = [];

    const emit = (p: Part) => out.push(p);
    const openCallHeld = () => rBuf.startsWith(OPEN);
    const flushReasoning = () => {
        if (rBuf) {
            emit({ type: 'reasoning-delta', id: rId, delta: rBuf } as Part);
            rBuf = '';
        }
    };
    const writeText = (prefix: string) => {
        const d = prefix + tBuf;
        if (d) emit({ type: 'text-delta', id: tId || 'txt-0', delta: d } as Part);
    };
    const replayText = (prefix: string) => {
        let wrote = false;
        for (const h of held) {
            if (h.type === 'text-end' && !wrote) {
                writeText(prefix);
                wrote = true;
            }
            emit(h);
            if (h.type === 'text-start' && !wrote) {
                writeText(prefix);
                wrote = true;
            }
        }
        if (!wrote) writeText(prefix);
        pending = false;
        rEnd = null;
        held = [];
        tBuf = '';
    };
    const release = () => {
        flushReasoning();
        if (rEnd) emit(rEnd);
        replayText('');
    };
    const commit = () => {
        const call = rBuf;
        rBuf = '';
        if (rEnd) emit(rEnd);
        replayText(call);
    };
    const startPending = (end: Part | null) => {
        pending = true;
        rEnd = end;
        tId = '';
        tBuf = '';
        held = [];
    };

    const handleFree = (p: Part) => {
        switch (p.type) {
            case 'reasoning-delta': {
                rId = p.id;
                rBuf += p.delta;
                const n = splitReasoningHold(rBuf);
                if (n > 0) {
                    emit({ ...p, delta: rBuf.slice(0, n) });
                    rBuf = rBuf.slice(n);
                }
                return;
            }
            case 'reasoning-end':
                if (openCallHeld()) {
                    startPending(p);
                    return;
                }
                flushReasoning();
                emit(p);
                return;
            case 'text-start':
            case 'text-delta':
                if (openCallHeld()) {
                    // Text began without a reasoning-end: hold as if it had ended.
                    startPending(null);
                    handle(p);
                    return;
                }
                flushReasoning();
                emit(p);
                return;
            default:
                flushReasoning();
                emit(p);
        }
    };

    const handle = (p: Part) => {
        if (pending) {
            if (p.type === 'text-start' || p.type === 'text-end') {
                if (p.type === 'text-start') tId = p.id;
                held.push(p);
                return;
            }
            if (p.type === 'text-delta') {
                if (!tId) tId = p.id;
                tBuf += p.delta;
                if (tBuf.includes(CLOSE)) commit();
                else if (tBuf.length > MAX_SPLIT_TOOL_CALL_HOLD) release();
                return;
            }
            release();
        }
        handleFree(p);
    };

    return {
        push(p: Part): Part[] {
            out = [];
            handle(p);
            return out;
        },
        end(): Part[] {
            out = [];
            if (pending) release();
            else flushReasoning();
            return out;
        },
    };
}

export function stitchSplitToolCallsStream(stream: ReadableStream<Part>): ReadableStream<Part> {
    const s = createSplitToolCallStitcher();
    return stream.pipeThrough(
        new TransformStream<Part, Part>({
            transform(part, controller) {
                for (const q of s.push(part)) controller.enqueue(q);
            },
            flush(controller) {
                for (const q of s.end()) controller.enqueue(q);
            },
        })
    );
}

/** Goes directly under hermesToolMiddleware (wrap the model with this first). */
export const splitToolCallMiddleware: LanguageModelV3Middleware = {
    specificationVersion: 'v3',
    wrapStream: async ({ doStream }) => {
        const result = await doStream();
        return { ...result, stream: stitchSplitToolCallsStream(result.stream) };
    },
};
