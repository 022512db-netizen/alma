/**
 * DeepSeek's DSML tool calls leaked as plain text, recovered as real calls.
 *
 *     <｜DSML｜ calls>
 *     <｜DSML｜ invoke name="Bash">
 *     <｜DSML｜ parameter name="command" string="true">ls</｜DSML｜ parameter>
 *     </｜DSML｜ invoke>
 *     </｜DSML｜ calls>
 *
 * The upstream (DeepSeek's API, or a router in front of it) should turn that
 * into structured tool_calls; some don't, now and then — two bars where the
 * parser expects one (`<｜｜DSML｜｜ calls>`), ASCII bars with spaces
 * (`< | DSML | calls>`), full-width angle brackets (`＜｜DSML｜ calls＞`).
 * The markup then reaches the user as text and no tool runs (Discord: WuSix).
 *
 * This is the Node half of server-go/internal/turns/dsml.go, for the turns
 * that stay in Node: DSML in the text is held back while it streams, parsed
 * when its block closes, and emitted as tool calls. Text that only starts like
 * DSML is released unchanged, and so is a block naming no tool of the call (a
 * model quoting DSML in prose, `invoke name="..."`, is not calling "...").
 */
import type { LanguageModelV3Middleware, LanguageModelV3StreamPart } from '@ai-sdk/provider';
import { wrapLanguageModel } from 'ai';

const BARS = '[|｜]';
const OPEN = '[<＜]';
const CLOSE = '[>＞]';

function tag(closing: boolean, name: string): string {
    return `${OPEN}\\s*${closing ? '/\\s*' : ''}${BARS}[|｜\\s]*DSML[|｜\\s]*${BARS}\\s*${name}`;
}

const CALLS_CLOSE = new RegExp(`${tag(true, '(?:function_)?calls')}\\s*${CLOSE}`);
const INVOKE = new RegExp(`${tag(false, 'invoke')}\\s+name\\s*=\\s*"([^"]*)"\\s*${CLOSE}([\\s\\S]*?)${tag(true, 'invoke')}\\s*${CLOSE}`, 'g');
const PARAM = new RegExp(`${tag(false, 'parameter')}\\s+name\\s*=\\s*"([^"]*)"([^>＞]*)${CLOSE}([\\s\\S]*?)${tag(true, 'parameter')}\\s*${CLOSE}`, 'g');
const STRING_ATTR = /string\s*=\s*"(true|false)"/;

/** How long a partial opener is held back. */
const OPENER_MAX = 64;
const KEYWORDS = ['calls', 'function_calls', 'invoke'];

const isBar = (c: string) => c === '|' || c === '｜';
const isSpace = (c: string) => c === ' ' || c === '\t' || c === '\n' || c === '\r';

/**
 * Reads s (starting with '<' or '＜') as a DSML block opener: full when it is
 * one, partial when s is too short to tell yet.
 */
export function dsmlOpener(s: string): { full: boolean; partial: boolean } {
    const rs = Array.from(s);
    let i = 1;
    while (i < rs.length && isSpace(rs[i])) i++;
    let bars = 0;
    while (i < rs.length && (isBar(rs[i]) || isSpace(rs[i]))) {
        if (isBar(rs[i])) bars++;
        i++;
    }
    if (i === rs.length) return { full: false, partial: rs.length < OPENER_MAX };
    if (bars === 0) return { full: false, partial: false };
    for (const c of 'DSML') {
        if (i === rs.length) return { full: false, partial: true };
        if (rs[i] !== c) return { full: false, partial: false };
        i++;
    }
    bars = 0;
    while (i < rs.length && (isBar(rs[i]) || isSpace(rs[i]))) {
        if (isBar(rs[i])) bars++;
        i++;
    }
    if (i === rs.length) return { full: false, partial: true };
    if (bars === 0) return { full: false, partial: false };
    const rest = rs.slice(i).join('');
    if (KEYWORDS.some((kw) => rest.startsWith(kw))) return { full: true, partial: false };
    if (KEYWORDS.some((kw) => kw.startsWith(rest))) return { full: false, partial: true };
    return { full: false, partial: false };
}

/** The first DSML opener in s: its offset (or -1) and whether it is whole. */
export function dsmlScan(s: string): { start: number; full: boolean } {
    for (let off = 0; off < s.length; ) {
        const a = s.indexOf('<', off);
        const b = s.indexOf('＜', off);
        const at = a < 0 ? b : b < 0 ? a : Math.min(a, b);
        if (at < 0) return { start: -1, full: false };
        const o = dsmlOpener(s.slice(at));
        if (o.full) return { start: at, full: true };
        if (o.partial) return { start: at, full: false };
        off = at + 1;
    }
    return { start: -1, full: false };
}

export interface DsmlCall {
    name: string;
    /** JSON object text. */
    input: string;
}

type Known = ((name: string) => boolean) | null;

/** Every complete invoke in block that names a known tool. */
export function parseDsmlCalls(block: string, known: Known): DsmlCall[] {
    const calls: DsmlCall[] = [];
    for (const m of block.matchAll(INVOKE)) {
        const name = m[1].trim();
        if (!name || (known && !known(name))) continue;
        let args: Record<string, unknown> = {};
        for (const pm of m[2].matchAll(PARAM)) {
            const pname = pm[1].trim();
            if (!pname) continue;
            const raw = pm[3];
            const sm = STRING_ATTR.exec(pm[2]);
            let v: unknown = raw;
            if (sm && sm[1] === 'false') {
                try {
                    v = JSON.parse(raw.trim());
                } catch {
                    v = raw;
                }
            }
            args[pname] = v;
        }
        // A model that leaked the OpenAI shape writes the whole argument
        // object as one parameter called "arguments".
        const keys = Object.keys(args);
        if (keys.length === 1 && keys[0] === 'arguments') {
            const a = args.arguments;
            if (a && typeof a === 'object' && !Array.isArray(a)) args = a as Record<string, unknown>;
        }
        calls.push({ name, input: JSON.stringify(args) });
    }
    return calls;
}

/** Splits a finished text around its DSML block; null when it holds no call. */
export function splitDsmlText(text: string, known: Known): { before: string; after: string; calls: DsmlCall[] } | null {
    const { start, full } = dsmlScan(text);
    if (start < 0 || !full) return null;
    const rest = text.slice(start);
    const m = CALLS_CLOSE.exec(rest);
    const end = m ? m.index + m[0].length : rest.length;
    const calls = parseDsmlCalls(rest.slice(0, end), known);
    if (calls.length === 0) return null;
    return { before: text.slice(0, start), after: rest.slice(end), calls };
}

let seq = 0;
const callId = () => `call_dsml_${Date.now().toString(16)}_${++seq}`;

type Part = LanguageModelV3StreamPart;

function callParts(c: DsmlCall): Part[] {
    const id = callId();
    return [
        { type: 'tool-input-start', id, toolName: c.name } as Part,
        { type: 'tool-input-delta', id, delta: c.input } as Part,
        { type: 'tool-input-end', id } as Part,
        { type: 'tool-call', toolCallId: id, toolName: c.name, input: c.input } as Part,
    ];
}

function asToolCalls<T>(finishReason: T): T {
    if (typeof finishReason === 'string') return 'tool-calls' as unknown as T;
    if (finishReason && typeof finishReason === 'object') return { ...(finishReason as object), unified: 'tool-calls' } as T;
    return finishReason;
}

interface TextState {
    pending: string;
    block: string;
    inBlock: boolean;
    calls: DsmlCall[];
}

/** A TransformStream converting DSML in text parts to tool calls. */
export function dsmlTransform(known: Known): TransformStream<Part, Part> {
    const states = new Map<string, TextState>();
    let converted = 0;
    type Ctl = TransformStreamDefaultController<Part>;
    const text = (ctl: Ctl, id: string, s: string) => {
        if (s) ctl.enqueue({ type: 'text-delta', id, delta: s } as Part);
    };
    const feed = (ctl: Ctl, id: string, st: TextState, s: string, final: boolean): void => {
        if (st.inBlock) {
            st.block += s;
            const m = CALLS_CLOSE.exec(st.block);
            if (!m && !final) return;
            const end = m ? m.index + m[0].length : st.block.length;
            const block = st.block.slice(0, end);
            const rest = st.block.slice(end);
            st.block = '';
            st.inBlock = false;
            const calls = parseDsmlCalls(block, known);
            if (calls.length > 0) st.calls.push(...calls);
            else text(ctl, id, block);
            if (rest) feed(ctl, id, st, rest, final);
            return;
        }
        const buf = st.pending + s;
        st.pending = '';
        const { start, full } = dsmlScan(buf);
        if (start < 0) {
            // After a recovered block, hold whitespace-only tails back.
            if (st.calls.length > 0 && buf.trim() === '') st.pending = buf;
            else text(ctl, id, buf);
            return;
        }
        if (full) {
            text(ctl, id, buf.slice(0, start));
            st.inBlock = true;
            feed(ctl, id, st, buf.slice(start), final);
            return;
        }
        if (final) {
            text(ctl, id, buf);
            return;
        }
        text(ctl, id, buf.slice(0, start));
        st.pending = buf.slice(start);
    };
    const finishText = (ctl: Ctl, id: string, st: TextState) => {
        feed(ctl, id, st, '', true);
        if (st.calls.length === 0 && st.pending.trim() !== '') text(ctl, id, st.pending);
        st.pending = '';
    };
    const emitCalls = (ctl: Ctl, st: TextState) => {
        for (const c of st.calls) {
            for (const p of callParts(c)) ctl.enqueue(p);
            converted++;
        }
        st.calls = [];
    };
    const settleAll = (ctl: Ctl) => {
        for (const [id, st] of states) {
            finishText(ctl, id, st);
            emitCalls(ctl, st);
        }
        states.clear();
    };
    const fresh = (): TextState => ({ pending: '', block: '', inBlock: false, calls: [] });
    return new TransformStream<Part, Part>({
        transform(chunk, ctl) {
            const c = chunk as Part & { id?: string; delta?: string; finishReason?: unknown };
            switch (c.type) {
                case 'text-start':
                    states.set(c.id!, fresh());
                    ctl.enqueue(chunk);
                    return;
                case 'text-delta': {
                    let st = states.get(c.id!);
                    if (!st) states.set(c.id!, (st = fresh()));
                    feed(ctl, c.id!, st, c.delta ?? '', false);
                    return;
                }
                case 'text-end': {
                    const st = states.get(c.id!);
                    states.delete(c.id!);
                    if (st) finishText(ctl, c.id!, st);
                    ctl.enqueue(chunk);
                    if (st) emitCalls(ctl, st);
                    return;
                }
                case 'finish':
                    settleAll(ctl);
                    ctl.enqueue(converted > 0 ? ({ ...c, finishReason: asToolCalls(c.finishReason) } as Part) : chunk);
                    return;
                default:
                    ctl.enqueue(chunk);
            }
        },
        // A stream cut off without finish still releases what it held.
        flush(ctl) {
            settleAll(ctl);
        },
    });
}

function knownTools(tools: ReadonlyArray<{ name?: string }> | undefined): Known {
    const names = new Set((tools ?? []).map((t) => t.name ?? ''));
    return (name) => names.has(name);
}

export function createDsmlToolCallMiddleware(): LanguageModelV3Middleware {
    return {
        specificationVersion: 'v3',
        wrapGenerate: async ({ doGenerate, params }) => {
            const result = await doGenerate();
            if (!params.tools?.length) return result;
            const known = knownTools(params.tools as Array<{ name?: string }>);
            const content: typeof result.content = [];
            let converted = 0;
            for (const part of result.content) {
                if (part.type !== 'text') {
                    content.push(part);
                    continue;
                }
                const split = splitDsmlText(part.text, known);
                if (!split) {
                    content.push(part);
                    continue;
                }
                if ((split.before + split.after).trim() !== '') content.push({ ...part, text: split.before.trim() + split.after });
                for (const c of split.calls) {
                    content.push({ type: 'tool-call', toolCallId: callId(), toolName: c.name, input: c.input } as (typeof content)[number]);
                    converted++;
                }
            }
            if (converted === 0) return result;
            return { ...result, content, finishReason: asToolCalls(result.finishReason) };
        },
        wrapStream: async ({ doStream, params }) => {
            const result = await doStream();
            if (!params.tools?.length) return result;
            return { ...result, stream: result.stream.pipeThrough(dsmlTransform(knownTools(params.tools as Array<{ name?: string }>))) };
        },
    };
}

/** Wraps a v3 or v4 model so DSML tool calls leaked as text run as tools. */
export function withDsmlToolCalls<T>(model: T): T {
    const version = (model as { specificationVersion?: string } | null | undefined)?.specificationVersion;
    if (version !== 'v3' && version !== 'v4') return model;
    return wrapLanguageModel({ model: model as never, middleware: createDsmlToolCallMiddleware() as never }) as unknown as T;
}
