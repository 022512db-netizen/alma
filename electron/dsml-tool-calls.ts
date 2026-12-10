/**
 * DeepSeek & Qwen tool calls leaked as plain text, recovered as real calls.
 *
 * Handles three upstream/router leak formats:
 * 1. DeepSeek V4 DSML (including double full-width bars, ASCII bars with
 *    spaces, full-width angle brackets, single/double quoted attributes):
 *        <｜DSML｜ calls>
 *        <｜DSML｜ invoke name="Bash">
 *        <｜DSML｜ parameter name="command" string="true">ls</｜DSML｜ parameter>
 *        </｜DSML｜ invoke>
 *        </｜DSML｜ calls>
 * 2. DeepSeek V3/R1 raw special tokens (vLLM/SGLang/Ollama leaks):
 *        <｜tool▁calls▁begin｜><｜tool▁call▁begin｜>function<｜tool▁sep｜>Bash
 *        ```json
 *        {"command":"ls"}
 *        ```<｜tool▁call▁end｜><｜tool▁calls▁end｜>
 * 3. Qwen `<tool_call>` blocks (full-width brackets supported):
 *    - Qwen3-Coder XML:
 *        <tool_call>
 *        <function=Bash>
 *        <parameter=command>
 *        ls
 *        </parameter>
 *        </function>
 *        </tool_call>
 *    - Qwen2.5/Qwen3 JSON (skipped when hermesToolMiddleware is active below
 *      us so hermes retains exact ownership of its own `<tool_call>` JSON):
 *        <tool_call>{"name": "Bash", "arguments": {"command": "ls"}}</tool_call>
 *
 * 4. A generative-UI tool written as a tag of its own name, its input in the
 *    attributes or the body (Discord: WuSix):
 *        <barChart title="Sales" description="Q3" data=[{"label":"a","value":1}] />
 *        <pieChart>{"title": "…", "description": "…", "data": […]}</pieChart>
 *
 * This is the Node half of server-go/internal/turns/dsml.go. Markup is held
 * back while streaming, parsed when its block closes, and emitted as tool
 * calls ONLY when the call names a declared tool of the request. Prose that
 * merely starts like markup or quotes an unknown tool stays verbatim text.
 */
import type { LanguageModelV3Middleware, LanguageModelV3StreamPart } from '@ai-sdk/provider';
import { wrapLanguageModel } from 'ai';
import { jsonrepair } from 'jsonrepair';
import { resolveToolName, sanitizeRelaxedStringLiterals } from './tools/toolCallRepair';

const BARS = '[|｜]';
const OPEN = '[<＜]';
const CLOSE = '[>＞]';
const SEP = '[▁_]';

function tag(closing: boolean, name: string): string {
    return `${OPEN}\\s*${closing ? '/\\s*' : ''}${BARS}[|｜\\s]*DSML[|｜\\s]*${BARS}\\s*${name}`;
}

const CALLS_CLOSE = new RegExp(`${tag(true, '(?:function_)?calls')}\\s*${CLOSE}`);
const INVOKE = new RegExp(
    `${tag(false, 'invoke')}\\s+name\\s*=\\s*(?:"([^"]*)"|'([^']*)')\\s*${CLOSE}([\\s\\S]*?)${tag(true, 'invoke')}\\s*${CLOSE}`,
    'g'
);
const PARAM = new RegExp(
    `${tag(false, 'parameter')}\\s+name\\s*=\\s*(?:"([^"]*)"|'([^']*)')([^>＞]*)${CLOSE}([\\s\\S]*?)${tag(true, 'parameter')}\\s*${CLOSE}`,
    'g'
);
const STRING_ATTR = /string\s*=\s*["'](true|false)["']/;

const DS_CALLS_END = new RegExp(`${OPEN}\\s*${BARS}\\s*tool${SEP}calls${SEP}end\\s*${BARS}\\s*${CLOSE}`);
const DS_CALL_END = new RegExp(`${OPEN}\\s*${BARS}\\s*tool${SEP}call${SEP}end\\s*${BARS}\\s*${CLOSE}`);
const DS_TOKEN_CALL = new RegExp(
    `${OPEN}\\s*${BARS}\\s*tool${SEP}call${SEP}begin\\s*${BARS}\\s*${CLOSE}\\s*(?:function\\s*)?${OPEN}\\s*${BARS}\\s*tool${SEP}sep\\s*${BARS}\\s*${CLOSE}\\s*([^\\s<＜\`]+)([\\s\\S]*?)${OPEN}\\s*${BARS}\\s*tool${SEP}call${SEP}end\\s*${BARS}\\s*${CLOSE}`,
    'g'
);

const TOOL_CALL_OPEN = new RegExp(`^${OPEN}\\s*tool_call\\s*${CLOSE}`, 'i');
const TOOL_CALL_CLOSE = new RegExp(`${OPEN}\\s*/\\s*tool_call\\s*${CLOSE}`, 'i');
const TOOL_CALL_CLOSE_END = new RegExp(`${OPEN}\\s*/\\s*tool_call\\s*${CLOSE}$`, 'i');
/** `<tool_call name="Bash" arguments={…}></tool_call>`: the call in the tag's attributes. */
const TOOL_CALL_ATTR_OPEN = new RegExp(`^${OPEN}\\s*tool_call\\s+name\\s*=`, 'i');
/** A `</tool_call>` left over after a recovered call (models often close twice). */
const ORPHAN_TOOL_CALL_CLOSE = new RegExp(`^\\s*${OPEN}\\s*/\\s*tool_call\\s*${CLOSE}`, 'i');
const QWEN_FUNC = new RegExp(
    `${OPEN}\\s*function(?:\\s*=\\s*([^>＞\\s]+)|\\s+name\\s*=\\s*(?:"([^"]*)"|'([^']*)'))\\s*${CLOSE}([\\s\\S]*?)${OPEN}\\s*/\\s*function\\s*${CLOSE}`,
    'gi'
);
const QWEN_PARAM = new RegExp(
    `${OPEN}\\s*parameter(?:\\s*=\\s*([^>＞\\s]+)|\\s+name\\s*=\\s*(?:"([^"]*)"|'([^']*)'))\\s*${CLOSE}([\\s\\S]*?)${OPEN}\\s*/\\s*parameter\\s*${CLOSE}`,
    'gi'
);
const QWEN_PARAM_OPEN = new RegExp(`^${OPEN}\\s*parameter(?:\\s*=|\\s+name\\s*=)`, 'i');
const QWEN_PARAM_CLOSE = new RegExp(`${OPEN}\\s*/\\s*parameter\\s*${CLOSE}`, 'i');
/** Generative-UI tools a model may write as a tag of their name (Discord: WuSix). */
const GENUI_TAG_NAMES = ['barChart', 'pieChart', 'widgetRenderer'];
const GENUI_TAG_OPEN = new RegExp(`^${OPEN}\\s*(${GENUI_TAG_NAMES.join('|')})(?:\\s+[A-Za-z_][\\w-]*\\s*=|\\s*${CLOSE})`);
const genUITagClose = (name: string, anchored: boolean) =>
    new RegExp(`${anchored ? '^\\s*' : ''}${OPEN}\\s*/\\s*${name}\\s*${CLOSE}`);
const FENCE_RE = /^```(?:json|jsonc|json5)?[ \t]*\r?\n([\s\S]*?)\r?\n?```$/i;

/** How long a partial opener is held back. */
const OPENER_MAX = 64;
const KEYWORDS = ['calls', 'function_calls', 'invoke'];
const DS_TOKEN_KEYWORDS = ['tool_calls_begin', 'tool_call_begin'];

type BlockKind = 'dsml' | 'ds-calls' | 'ds-call' | 'tool-call' | 'genui-tag';

const isBar = (c: string) => c === '|' || c === '｜';
const isSpace = (c: string) => c === ' ' || c === '\t' || c === '\n' || c === '\r';
const isCloseBracket = (c: string) => c === '>' || c === '＞';
const isProtoKey = (k: string) => k === '__proto__' || k === 'constructor' || k === 'prototype';

function matchDsTokenOpener(rs: string[]): { kind?: 'ds-calls' | 'ds-call'; full: boolean; partial: boolean } {
    let i = 1;
    while (i < rs.length && isSpace(rs[i])) i++;
    if (i === rs.length) return { full: false, partial: rs.length < OPENER_MAX };
    if (!isBar(rs[i])) return { full: false, partial: false };
    i++;
    while (i < rs.length && isSpace(rs[i])) i++;
    if (i === rs.length) return { full: false, partial: rs.length < OPENER_MAX };

    let norm = '';
    while (i < rs.length && !isBar(rs[i]) && !isSpace(rs[i]) && norm.length < 24) {
        norm += rs[i] === '▁' ? '_' : rs[i];
        i++;
    }
    const exact = DS_TOKEN_KEYWORDS.find((kw) => kw === norm);
    if (!exact) {
        if (i === rs.length && DS_TOKEN_KEYWORDS.some((kw) => kw.startsWith(norm))) {
            return { full: false, partial: rs.length < OPENER_MAX };
        }
        return { full: false, partial: false };
    }
    while (i < rs.length && isSpace(rs[i])) i++;
    if (i === rs.length) return { full: false, partial: rs.length < OPENER_MAX };
    if (!isBar(rs[i])) return { full: false, partial: false };
    i++;
    while (i < rs.length && isSpace(rs[i])) i++;
    if (i === rs.length) return { full: false, partial: rs.length < OPENER_MAX };
    if (!isCloseBracket(rs[i])) return { full: false, partial: false };
    return { kind: exact === 'tool_calls_begin' ? 'ds-calls' : 'ds-call', full: true, partial: false };
}

function matchToolCallOpener(rs: string[]): { full: boolean; partial: boolean } {
    let i = 1;
    while (i < rs.length && isSpace(rs[i])) i++;
    if (i === rs.length) return { full: false, partial: rs.length < OPENER_MAX };
    const target = 'tool_call';
    for (let k = 0; k < target.length; k++) {
        if (i === rs.length) return { full: false, partial: rs.length < OPENER_MAX };
        if (rs[i].toLowerCase() !== target[k]) return { full: false, partial: false };
        i++;
    }
    let spaced = false;
    while (i < rs.length && isSpace(rs[i])) {
        i++;
        spaced = true;
    }
    if (i === rs.length) return { full: false, partial: rs.length < OPENER_MAX };
    if (isCloseBracket(rs[i])) return { full: true, partial: false };
    if (!spaced) return { full: false, partial: false };
    // <tool_call name=…: the attribute form.
    for (const c of 'name') {
        if (i === rs.length) return { full: false, partial: rs.length < OPENER_MAX };
        if (rs[i] !== c) return { full: false, partial: false };
        i++;
    }
    while (i < rs.length && isSpace(rs[i])) i++;
    if (i === rs.length) return { full: false, partial: rs.length < OPENER_MAX };
    return { full: rs[i] === '=', partial: false };
}

/** `<barChart attr=` or `<barChart>`. */
function matchGenUITagOpener(rs: string[]): { full: boolean; partial: boolean } {
    if (GENUI_TAG_OPEN.test(rs.join(''))) return { full: true, partial: false };
    if (rs.length >= OPENER_MAX) return { full: false, partial: false };
    let i = 1;
    while (i < rs.length && isSpace(rs[i])) i++;
    for (const name of GENUI_TAG_NAMES) {
        let j = i;
        let k = 0;
        while (k < name.length && j < rs.length && rs[j] === name[k]) {
            j++;
            k++;
        }
        if (j === rs.length) {
            if (k > 0 || i === rs.length) return { full: false, partial: true };
            continue;
        }
        if (k < name.length) continue;
        // The name; then an attribute up to its `=`, or nothing yet.
        if (!isSpace(rs[j])) continue;
        while (j < rs.length && isSpace(rs[j])) j++;
        while (j < rs.length && /[\p{L}\p{N}_-]/u.test(rs[j])) j++;
        while (j < rs.length && isSpace(rs[j])) j++;
        if (j === rs.length) return { full: false, partial: true };
    }
    return { full: false, partial: false };
}

/**
 * The offset just past the `>` of the opening tag of
 * `<tool_call name=… arguments={…}>`, stepping over quoted values and JSON
 * (whose strings may hold `>`); -1 while the tag is still open.
 */
function toolCallAttrTagEnd(block: string): { end: number; selfClosed: boolean } {
    let depth = 0;
    let quote = '';
    let escaped = false;
    let prev = block[0] ?? '';
    for (let i = 1; i < block.length; i++) {
        const r = block[i];
        if (escaped) escaped = false;
        else if (quote) {
            if (r === '\\') escaped = true;
            else if (r === quote) quote = '';
        } else if (r === '"' || (r === "'" && depth === 0)) quote = r;
        else if (r === '{' || r === '[') depth++;
        else if (r === '}' || r === ']') {
            if (depth > 0) depth--;
        } else if (depth === 0 && isCloseBracket(r)) return { end: i + 1, selfClosed: prev === '/' };
        if (!isSpace(r)) prev = r;
    }
    return { end: -1, selfClosed: false };
}

/** The attributes of a `<tool_call …>` tag; a quoted value is unescaped, a {…} or […] value kept as written. */
function toolCallAttrs(tag: string): Map<string, string> {
    const out = new Map<string, string>();
    const rs = Array.from(tag);
    let i = 1;
    while (i < rs.length && (isSpace(rs[i]) || rs[i] === '/')) i++;
    while (i < rs.length && !isSpace(rs[i]) && !isCloseBracket(rs[i])) i++;
    while (i < rs.length) {
        while (i < rs.length && isSpace(rs[i])) i++;
        if (i === rs.length || isCloseBracket(rs[i]) || rs[i] === '/') break;
        const k = i;
        while (i < rs.length && rs[i] !== '=' && !isSpace(rs[i]) && !isCloseBracket(rs[i])) i++;
        const key = rs.slice(k, i).join('').toLowerCase();
        while (i < rs.length && isSpace(rs[i])) i++;
        if (i === rs.length || rs[i] !== '=') {
            if (key === '') i++;
            continue;
        }
        i++;
        while (i < rs.length && isSpace(rs[i])) i++;
        if (i === rs.length) break;
        const v = i;
        const q = rs[i];
        if (q === '"' || q === "'") {
            i++;
            while (i < rs.length && rs[i] !== q) {
                if (rs[i] === '\\') i++;
                i++;
            }
            let raw = rs.slice(v + 1, Math.min(i, rs.length)).join('');
            if (q === '"') {
                try {
                    const un = JSON.parse(`"${raw}"`);
                    if (typeof un === 'string') raw = un;
                } catch {
                    /* kept as written */
                }
            }
            out.set(key, raw);
            i++;
        } else if (q === '{' || q === '[') {
            let depth = 0;
            let inStr = false;
            let esc = false;
            for (; i < rs.length; i++) {
                const c = rs[i];
                if (inStr) {
                    if (esc) esc = false;
                    else if (c === '\\') esc = true;
                    else if (c === '"') inStr = false;
                    continue;
                }
                if (c === '"') inStr = true;
                else if (c === '{' || c === '[') depth++;
                else if (c === '}' || c === ']') {
                    depth--;
                    if (depth === 0) {
                        i++;
                        break;
                    }
                }
            }
            out.set(key, rs.slice(v, i).join(''));
        } else {
            while (i < rs.length && !isSpace(rs[i]) && !isCloseBracket(rs[i])) i++;
            out.set(key, rs.slice(v, i).join('').replace(/\/$/, ''));
        }
    }
    return out;
}

/** How many leading chars of s are a stray `</tool_call>` to drop after a recovered call; partial when s could still become one. */
function orphanToolCallClose(s: string): { n: number; partial: boolean } {
    const m = ORPHAN_TOOL_CALL_CLOSE.exec(s);
    if (m) return { n: m[0].length, partial: false };
    const t = s.replace(/^[ \t\r\n]+/, '');
    if (t === '') return { n: 0, partial: false };
    const norm = t.toLowerCase().replace(/＜/g, '<').replace(/[ \t]/g, '');
    return { n: 0, partial: norm.length < '</tool_call>'.length && '</tool_call>'.startsWith(norm) };
}

function matchDsmlOnlyOpener(rs: string[]): { full: boolean; partial: boolean } {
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

function matchAnyOpener(s: string): { kind?: BlockKind; full: boolean; partial: boolean } {
    const rs = Array.from(s);
    const d = matchDsmlOnlyOpener(rs);
    if (d.full) return { kind: 'dsml', full: true, partial: false };
    const t = matchDsTokenOpener(rs);
    if (t.full) return { kind: t.kind, full: true, partial: false };
    const q = matchToolCallOpener(rs);
    if (q.full) return { kind: 'tool-call', full: true, partial: false };
    const g = matchGenUITagOpener(rs);
    if (g.full) return { kind: 'genui-tag', full: true, partial: false };
    return { full: false, partial: d.partial || t.partial || q.partial || g.partial };
}

/**
 * Reads s (starting with '<' or '＜') as a DSML block opener: full when it is
 * one, partial when s is too short to tell yet.
 */
export function dsmlOpener(s: string): { full: boolean; partial: boolean } {
    return matchDsmlOnlyOpener(Array.from(s));
}

function scanAnyOpener(s: string): { start: number; kind?: BlockKind; full: boolean } {
    for (let off = 0; off < s.length; ) {
        const a = s.indexOf('<', off);
        const b = s.indexOf('＜', off);
        const at = a < 0 ? b : b < 0 ? a : Math.min(a, b);
        if (at < 0) return { start: -1, full: false };
        const o = matchAnyOpener(s.slice(at));
        if (o.full) return { start: at, kind: o.kind, full: true };
        if (o.partial) return { start: at, full: false };
        off = at + 1;
    }
    return { start: -1, full: false };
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

export interface DsmlToolCallOptions {
    /**
     * When true (default, native function-calling mode), also recover Qwen /
     * Hermes JSON `<tool_call>{"name":…,"arguments":…}</tool_call>` blocks
     * leaked into plain text. Set to false when wrapping `hermesToolMiddleware`
     * so hermes retains exact ownership of JSON `<tool_call>` parsing.
     */
    allowJsonToolCall?: boolean;
}

function parseJsonSafe(raw: string): { ok: true; value: unknown } | { ok: false } {
    const parse = (text: string): { ok: true; value: unknown } | { ok: false } => {
        let sawProto = false;
        try {
            const value = JSON.parse(text, (key, v) => {
                if (isProtoKey(key)) {
                    sawProto = true;
                    return undefined;
                }
                return v;
            });
            return sawProto ? { ok: false } : { ok: true, value };
        } catch {
            return { ok: false };
        }
    };
    const trimmed = raw.trim();
    const fence = FENCE_RE.exec(trimmed);
    const body = fence ? fence[1].trim() : trimmed;
    const strict = parse(body);
    if (strict.ok) return strict;
    if (!body.startsWith('{') && !body.startsWith('[')) return { ok: false };
    const sanitized = sanitizeRelaxedStringLiterals(body);
    if (sanitized !== body) {
        const strictSanitized = parse(sanitized);
        if (strictSanitized.ok) return strictSanitized;
    }
    try {
        return parse(jsonrepair(sanitized));
    } catch {
        return { ok: false };
    }
}

function stripOuterSingleNewlines(raw: string): string {
    let s = raw;
    if (s.startsWith('\r\n')) s = s.slice(2);
    else if (s.startsWith('\n')) s = s.slice(1);
    if (s.endsWith('\r\n')) s = s.slice(0, -2);
    else if (s.endsWith('\n')) s = s.slice(0, -1);
    return s;
}

function findToolCallCloseEnd(block: string): number {
    if (TOOL_CALL_ATTR_OPEN.test(block)) {
        const { end: tagEnd, selfClosed } = toolCallAttrTagEnd(block);
        if (tagEnd < 0) return -1;
        if (selfClosed) return tagEnd;
        const rest = block.slice(tagEnd);
        const attrs = toolCallAttrs(block.slice(0, tagEnd));
        if (!attrs.has('arguments') && !attrs.has('parameters')) {
            // The arguments are the tag's body.
            const m = TOOL_CALL_CLOSE.exec(rest);
            return m ? tagEnd + m.index + m[0].length : -1;
        }
        const o = orphanToolCallClose(rest);
        if (o.n > 0) return tagEnd + o.n;
        if (o.partial || rest.trim() === '') return -1;
        return tagEnd;
    }
    const openMatch = TOOL_CALL_OPEN.exec(block);
    const bodyStart = openMatch ? openMatch[0].length : 0;
    let i = bodyStart;
    while (i < block.length && isSpace(block[i])) i++;
    if (i >= block.length) return -1;

    const first = block[i];
    if (first === '{' || first === '[') {
        let inStr = false;
        let escaped = false;
        for (; i < block.length; i++) {
            const c = block[i];
            if (inStr) {
                if (escaped) escaped = false;
                else if (c === '\\') escaped = true;
                else if (c === '"') inStr = false;
                continue;
            }
            if (c === '"') {
                inStr = true;
            } else if (c === '<' || c === '＜') {
                const m = TOOL_CALL_CLOSE.exec(block.slice(i));
                if (m && m.index === 0) return i + m[0].length;
            }
        }
        return -1;
    }

    if (first === '<' || first === '＜') {
        for (; i < block.length; i++) {
            const c = block[i];
            if (c !== '<' && c !== '＜') continue;
            const tail = block.slice(i);
            if (QWEN_PARAM_OPEN.test(tail)) {
                const pm = QWEN_PARAM_CLOSE.exec(tail);
                if (!pm) return -1;
                i += pm.index + pm[0].length - 1;
                continue;
            }
            const cm = TOOL_CALL_CLOSE.exec(tail);
            if (cm && cm.index === 0) return i + cm[0].length;
        }
        return -1;
    }

    const m = TOOL_CALL_CLOSE.exec(block.slice(bodyStart));
    return m ? bodyStart + m.index + m[0].length : -1;
}

function findBlockCloseEnd(kind: BlockKind, block: string): number {
    switch (kind) {
        case 'dsml': {
            const m = CALLS_CLOSE.exec(block);
            return m ? m.index + m[0].length : -1;
        }
        case 'ds-calls': {
            const m = DS_CALLS_END.exec(block);
            return m ? m.index + m[0].length : -1;
        }
        case 'ds-call': {
            const m = DS_CALL_END.exec(block);
            return m ? m.index + m[0].length : -1;
        }
        case 'tool-call':
            return findToolCallCloseEnd(block);
        case 'genui-tag':
            return findGenUITagEnd(block);
    }
}

/** The tag has no attributes, or is a widgetRenderer without an html one, so its body is part of the input. */
function genUITagBodyIsInput(name: string, attrs: Map<string, string>): boolean {
    if (attrs.size === 0) return true;
    return name === 'widgetRenderer' && !attrs.has('html');
}

function findGenUITagEnd(block: string): number {
    const m = GENUI_TAG_OPEN.exec(block);
    if (!m) return -1;
    const name = m[1];
    const { end: tagEnd, selfClosed } = toolCallAttrTagEnd(block);
    if (tagEnd < 0) return -1;
    if (selfClosed) return tagEnd;
    const rest = block.slice(tagEnd);
    if (genUITagBodyIsInput(name, toolCallAttrs(block.slice(0, tagEnd)))) {
        const c = genUITagClose(name, false).exec(rest);
        return c ? tagEnd + c.index + c[0].length : -1;
    }
    const c = genUITagClose(name, true).exec(rest);
    if (c) return tagEnd + c.index + c[0].length;
    const t = rest.replace(/^[ \t\r\n]+/, '');
    const norm = t.replace(/＜/g, '<').replace(/＞/g, '>').replace(/[ \t]/g, '');
    if (t === '' || `</${name}>`.startsWith(norm)) return -1; // its close may still come
    return tagEnd;
}

/** Reads `<barChart title="…" data=[…] />` and its kin. */
function parseGenUITagBlock(block: string, known: Known): DsmlCall[] {
    const m = GENUI_TAG_OPEN.exec(block);
    if (!m) return [];
    const name = m[1];
    if (known && !known(name)) return [];
    const { end: tagEnd, selfClosed } = toolCallAttrTagEnd(block);
    if (tagEnd < 0) return [];
    const attrs = toolCallAttrs(block.slice(0, tagEnd));
    let body = '';
    if (!selfClosed) {
        const rest = block.slice(tagEnd);
        const c = genUITagClose(name, false).exec(rest);
        if (c) body = rest.slice(0, c.index);
    }
    // No attributes: the body is the input's JSON; one arguments= is too.
    let raw = body;
    let wrapped = attrs.size === 0;
    for (const k of ['arguments', 'parameters']) {
        const v = attrs.get(k);
        if (v !== undefined && attrs.size === 1) {
            raw = v;
            wrapped = true;
        }
    }
    if (wrapped) {
        const parsed = parseJsonSafe(raw);
        if (!parsed.ok || !parsed.value || typeof parsed.value !== 'object' || Array.isArray(parsed.value)) return [];
        return [{ name, input: JSON.stringify(parsed.value) }];
    }
    const args: Record<string, unknown> = {};
    for (const [k, v] of attrs) {
        if (isProtoKey(k)) return [];
        const t = v.trim();
        if (t.startsWith('{') || t.startsWith('[')) {
            const parsed = parseJsonSafe(t);
            if (!parsed.ok) return [];
            args[k] = parsed.value;
            continue;
        }
        args[k] = v;
    }
    if (genUITagBodyIsInput(name, attrs) && body.trim() !== '') args.html = stripOuterSingleNewlines(body);
    return [{ name, input: JSON.stringify(args) }];
}

const WRAPPER_PARAM = new RegExp(
    `(${tag(false, 'parameter')}\\s+name\\s*=\\s*(?:"[^"]*"|'[^']*')[^>＞]*${CLOSE}\\s*)${tag(false, 'parameter')}`
);

/**
 * Drops a parameter that only wraps the others
 * (<parameter name="arguments"><parameter name="command">…), which the lazy
 * match would otherwise end at the first inner close.
 */
function unwrapDsmlParams(body: string): string {
    for (;;) {
        const m = WRAPPER_PARAM.exec(body);
        if (!m) return body;
        body = body.slice(0, m.index) + body.slice(m.index + m[1].length);
    }
}

/** Every complete DSML invoke in block that names a known tool. */
export function parseDsmlCalls(block: string, known: Known): DsmlCall[] {
    const calls: DsmlCall[] = [];
    for (const m of block.matchAll(INVOKE)) {
        const name = (m[1] ?? m[2] ?? '').trim();
        if (!name || (known && !known(name))) continue;
        let args: Record<string, unknown> = {};
        let sawProto = false;
        for (const pm of unwrapDsmlParams(m[3]).matchAll(PARAM)) {
            const pname = (pm[1] ?? pm[2] ?? '').trim();
            if (!pname) continue;
            if (isProtoKey(pname)) {
                sawProto = true;
                break;
            }
            const raw = pm[4];
            const sm = STRING_ATTR.exec(pm[3]);
            let v: unknown = raw;
            if (sm && sm[1] === 'false') {
                const parsed = parseJsonSafe(raw);
                v = parsed.ok ? parsed.value : raw;
            }
            args[pname] = v;
        }
        if (sawProto) continue;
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

function parseDsTokenCalls(block: string, known: Known): DsmlCall[] {
    const calls: DsmlCall[] = [];
    for (const m of block.matchAll(DS_TOKEN_CALL)) {
        const name = m[1].trim();
        if (!name || (known && !known(name))) continue;
        const body = m[2].trim();
        if (body === '') {
            calls.push({ name, input: '{}' });
            continue;
        }
        const parsed = parseJsonSafe(body);
        if (!parsed.ok || typeof parsed.value !== 'object' || parsed.value === null || Array.isArray(parsed.value)) {
            continue;
        }
        calls.push({ name, input: JSON.stringify(parsed.value) });
    }
    return calls;
}

function extractJsonCallObject(entry: unknown, known: Known): DsmlCall | null {
    if (!entry || typeof entry !== 'object' || Array.isArray(entry)) return null;
    const rec = entry as Record<string, unknown>;
    if (typeof rec.name !== 'string') return null;
    const name = rec.name.trim();
    if (!name || (known && !known(name))) return null;
    const rawArgs = rec.arguments !== undefined ? rec.arguments : rec.parameters;
    let argsObj: Record<string, unknown>;
    if (rawArgs === undefined || rawArgs === null || rawArgs === '') {
        argsObj = {};
    } else if (typeof rawArgs === 'string') {
        const parsed = parseJsonSafe(rawArgs);
        if (!parsed.ok || typeof parsed.value !== 'object' || parsed.value === null || Array.isArray(parsed.value)) {
            return null;
        }
        argsObj = parsed.value as Record<string, unknown>;
    } else if (typeof rawArgs === 'object' && !Array.isArray(rawArgs)) {
        argsObj = rawArgs as Record<string, unknown>;
    } else {
        return null;
    }
    return { name, input: JSON.stringify(argsObj) };
}

/** Reads `<tool_call name="Bash" arguments={…}></tool_call>`. */
function parseToolCallAttrBlock(block: string, known: Known): DsmlCall[] {
    let { end: tagEnd } = toolCallAttrTagEnd(block);
    if (tagEnd < 0) tagEnd = block.length;
    const attrs = toolCallAttrs(block.slice(0, tagEnd));
    const name = (attrs.get('name') ?? '').trim();
    if (!name || (known && !known(name))) return [];
    let raw = attrs.get('arguments') ?? attrs.get('parameters');
    if (raw === undefined) raw = block.slice(tagEnd).replace(TOOL_CALL_CLOSE_END, '');
    if (raw.trim() === '') return [{ name, input: '{}' }];
    const parsed = parseJsonSafe(raw);
    if (!parsed.ok || !parsed.value || typeof parsed.value !== 'object' || Array.isArray(parsed.value)) return [];
    return [{ name, input: JSON.stringify(parsed.value) }];
}

function parseToolCallBlock(block: string, known: Known, allowJson: boolean): DsmlCall[] {
    if (TOOL_CALL_ATTR_OPEN.test(block)) return parseToolCallAttrBlock(block, known);
    const inner = block.replace(TOOL_CALL_OPEN, '').replace(TOOL_CALL_CLOSE_END, '');

    // Qwen3-Coder XML format: <function=Name><parameter=k>v</parameter></function>
    const xmlCalls: DsmlCall[] = [];
    for (const fm of inner.matchAll(QWEN_FUNC)) {
        const name = (fm[1] ?? fm[2] ?? fm[3] ?? '').trim();
        if (!name || (known && !known(name))) continue;
        const args: Record<string, unknown> = {};
        let sawProto = false;
        for (const pm of fm[4].matchAll(QWEN_PARAM)) {
            const pname = (pm[1] ?? pm[2] ?? pm[3] ?? '').trim();
            if (!pname) continue;
            if (isProtoKey(pname)) {
                sawProto = true;
                break;
            }
            args[pname] = stripOuterSingleNewlines(pm[4]);
        }
        if (sawProto) continue;
        xmlCalls.push({ name, input: JSON.stringify(args) });
    }
    if (xmlCalls.length > 0) return xmlCalls;

    if (!allowJson) return [];

    // Qwen2.5 / Qwen3 JSON format: {"name": "Bash", "arguments": {...}}
    const parsed = parseJsonSafe(inner);
    if (!parsed.ok) return [];
    if (Array.isArray(parsed.value)) {
        const out: DsmlCall[] = [];
        for (const item of parsed.value) {
            const c = extractJsonCallObject(item, known);
            if (c) out.push(c);
        }
        return out;
    }
    const single = extractJsonCallObject(parsed.value, known);
    return single ? [single] : [];
}

function parseBlockCalls(kind: BlockKind, block: string, known: Known, allowJson: boolean): DsmlCall[] {
    switch (kind) {
        case 'dsml':
            return parseDsmlCalls(block, known);
        case 'ds-calls':
        case 'ds-call':
            return parseDsTokenCalls(block, known);
        case 'tool-call':
            return parseToolCallBlock(block, known, allowJson);
        case 'genui-tag':
            return parseGenUITagBlock(block, known);
    }
}

/** Splits a finished text around its leaked tool-call blocks; null when none hold a call. */
export function splitDsmlText(
    text: string,
    known: Known,
    options?: DsmlToolCallOptions
): { before: string; after: string; calls: DsmlCall[] } | null {
    const allowJson = options?.allowJsonToolCall !== false;
    const calls: DsmlCall[] = [];
    let before = '';
    let after = '';
    let rest = text;
    let foundFirst = false;

    while (rest.length > 0) {
        const { start, kind, full } = scanAnyOpener(rest);
        if (start < 0 || !full || !kind) {
            if (foundFirst) after += rest;
            break;
        }
        const tail = rest.slice(start);
        const closeEnd = findBlockCloseEnd(kind, tail);
        let end = closeEnd >= 0 ? closeEnd : tail.length;
        const parsed = parseBlockCalls(kind, tail.slice(0, end), known, allowJson);
        if (parsed.length > 0) {
            if (!foundFirst) {
                before += rest.slice(0, start);
                foundFirst = true;
            } else if (rest.slice(0, start).trim() !== '') {
                after += rest.slice(0, start);
            }
            calls.push(...parsed);
            for (;;) {
                const o = orphanToolCallClose(tail.slice(end));
                if (o.n === 0) break;
                end += o.n;
            }
        } else {
            const chunk = rest.slice(0, start + end);
            if (foundFirst) after += chunk;
            else before += chunk;
        }
        rest = tail.slice(end);
    }

    if (calls.length === 0) return null;
    return { before, after, calls };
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

/**
 * A DSML or DeepSeek-token call the stream ended inside, with a second tag
 * past its opener: a call's markup broken off, never prose (Discord: WuSix).
 * It is dropped, not shown; the Go runner (dsml.go) also has the call issued
 * again.
 */
function dropsBrokenLeak(kind: BlockKind, block: string): boolean {
    if (kind === 'dsml') return block.split('DSML').length - 1 >= 2;
    if (kind === 'ds-calls' || kind === 'ds-call') return block.split('｜').length - 1 >= 4;
    return false;
}

interface TextState {
    pending: string;
    block: string;
    kind: BlockKind | null;
    calls: DsmlCall[];
}

/** A TransformStream converting leaked DeepSeek/Qwen markup in text parts to tool calls. */
export function dsmlTransform(
    known: Known,
    options?: DsmlToolCallOptions & { canonicalize?: (name: string) => string; onBrokenCall?: () => void }
): TransformStream<Part, Part> {
    const allowJson = options?.allowJsonToolCall !== false;
    const canonicalize = options?.canonicalize;
    const states = new Map<string, TextState>();
    let converted = 0;
    type Ctl = TransformStreamDefaultController<Part>;
    const text = (ctl: Ctl, id: string, s: string) => {
        if (s) ctl.enqueue({ type: 'text-delta', id, delta: s } as Part);
    };
    const feed = (ctl: Ctl, id: string, st: TextState, s: string, final: boolean): void => {
        if (st.kind) {
            st.block += s;
            const closeEnd = findBlockCloseEnd(st.kind, st.block);
            if (closeEnd < 0 && !final) return;
            const end = closeEnd >= 0 ? closeEnd : st.block.length;
            const kind = st.kind;
            const block = st.block.slice(0, end);
            const rest = st.block.slice(end);
            st.block = '';
            st.kind = null;
            const calls = parseBlockCalls(kind, block, known, allowJson);
            if (calls.length > 0) st.calls.push(...calls);
            else if (closeEnd < 0 && dropsBrokenLeak(kind, block)) options?.onBrokenCall?.();
            else text(ctl, id, block);
            if (rest) feed(ctl, id, st, rest, final);
            return;
        }
        let buf = st.pending + s;
        st.pending = '';
        while (st.calls.length > 0) {
            const o = orphanToolCallClose(buf);
            if (o.n > 0) {
                buf = buf.slice(o.n);
                continue;
            }
            if (o.partial && !final) {
                st.pending = buf;
                return;
            }
            break;
        }
        const { start, kind, full } = scanAnyOpener(buf);
        if (start < 0) {
            // After a recovered block, hold whitespace-only tails back.
            if (st.calls.length > 0 && buf.trim() === '') st.pending = buf;
            else text(ctl, id, buf);
            return;
        }
        if (full && kind) {
            if (st.calls.length === 0 || buf.slice(0, start).trim() !== '') {
                text(ctl, id, buf.slice(0, start));
            }
            st.kind = kind;
            feed(ctl, id, st, buf.slice(start), final);
            return;
        }
        if (final) {
            text(ctl, id, buf);
            return;
        }
        if (st.calls.length === 0 || buf.slice(0, start).trim() !== '') {
            text(ctl, id, buf.slice(0, start));
        }
        st.pending = buf.slice(start);
    };
    const finishText = (ctl: Ctl, id: string, st: TextState) => {
        feed(ctl, id, st, '', true);
        if (st.calls.length === 0 && st.pending.trim() !== '') text(ctl, id, st.pending);
        st.pending = '';
    };
    const emitCalls = (ctl: Ctl, st: TextState) => {
        for (const c of st.calls) {
            const call = canonicalize ? { ...c, name: canonicalize(c.name) } : c;
            for (const p of callParts(call)) ctl.enqueue(p);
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
    const fresh = (): TextState => ({ pending: '', block: '', kind: null, calls: [] });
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

function knownToolsResolver(tools: ReadonlyArray<{ name?: string }> | undefined): {
    known: Known;
    canonicalize: (name: string) => string;
} {
    const nameList = (tools ?? []).map((t) => t.name ?? '').filter(Boolean);
    const names = new Set(nameList);
    const canonicalize = (name: string): string => {
        if (!name || names.has(name)) return name;
        return resolveToolName(name, nameList) ?? name;
    };
    const known: Known = (name) => !!name && (names.has(name) || resolveToolName(name, nameList) !== null);
    return { known, canonicalize };
}

export function createDsmlToolCallMiddleware(options?: DsmlToolCallOptions): LanguageModelV3Middleware {
    return {
        specificationVersion: 'v3',
        wrapGenerate: async ({ doGenerate, params }) => {
            const result = await doGenerate();
            if (!params.tools?.length) return result;
            const { known, canonicalize } = knownToolsResolver(params.tools as Array<{ name?: string }>);
            const content: typeof result.content = [];
            let converted = 0;
            for (const part of result.content) {
                if (part.type !== 'text') {
                    content.push(part);
                    continue;
                }
                const split = splitDsmlText(part.text, known, options);
                if (!split) {
                    content.push(part);
                    continue;
                }
                if ((split.before + split.after).trim() !== '') content.push({ ...part, text: split.before.trim() + split.after });
                for (const c of split.calls) {
                    content.push({ type: 'tool-call', toolCallId: callId(), toolName: canonicalize(c.name), input: c.input } as (typeof content)[number]);
                    converted++;
                }
            }
            if (converted === 0) return result;
            return { ...result, content, finishReason: asToolCalls(result.finishReason) };
        },
        wrapStream: async ({ doStream, params }) => {
            const result = await doStream();
            if (!params.tools?.length) return result;
            const { known, canonicalize } = knownToolsResolver(params.tools as Array<{ name?: string }>);
            return { ...result, stream: result.stream.pipeThrough(dsmlTransform(known, { ...options, canonicalize })) };
        },
    };
}

/** Wraps a v3 or v4 model so DeepSeek/Qwen tool calls leaked as text run as tools. */
export function withDsmlToolCalls<T>(model: T, options?: DsmlToolCallOptions): T {
    const version = (model as { specificationVersion?: string } | null | undefined)?.specificationVersion;
    if (version !== 'v3' && version !== 'v4') return model;
    return wrapLanguageModel({ model: model as never, middleware: createDsmlToolCallMiddleware(options) as never }) as unknown as T;
}
