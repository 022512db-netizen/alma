import { execSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import * as pty from 'node-pty';
import type {
    JSONValue,
    LanguageModelV3,
    LanguageModelV3CallOptions,
    LanguageModelV3Content,
    LanguageModelV3FinishReason,
    LanguageModelV3Prompt,
    LanguageModelV3StreamPart,
    LanguageModelV3Usage,
    SharedV3Warning,
} from '@ai-sdk/provider';
import { MCP_SERVER_NAME, writeMcpBridgeScript } from './claude-mcp-bridge';

/**
 * Claude Subscription provider backed by the local `claude` CLI binary, driven
 * INTERACTIVELY inside a PTY.
 *
 * Why interactive (not `claude -p`): from 2026-06-15 Anthropic bills programmatic
 * usage (`claude -p`, the Agent SDK, GitHub Actions) against a separate
 * "dedicated monthly credit for programmatic usage", NOT the main Pro/Max
 * subscription quota. Only genuine interactive sessions draw from the main
 * subscription. So we drive the real interactive TUI (the approach demonstrated
 * by github.com/smithersai/claude-p).
 *
 * Streaming: the response is scraped LIVE from the Ink TUI via a minimal VT screen
 * emulator and emitted as text-deltas (token-ish streaming). The key trick that makes
 * the scrape CLEAN: the ENTIRE conversation (system + every turn) is passed via
 * `--system-prompt` (a CLI arg) and the TUI is typed only a one-line trigger
 * ("Respond now."). Typing the real 30k-token prompt would make the input box render
 * across many rows whose redraw overlaps the response area in the VT grid, interleaving
 * the answer with input-box text (garbled). A one-line input keeps the box tiny so the
 * scraped `⏺` block is the clean answer. TRADE-OFF: the streamed text is the TUI's
 * RENDERED form — Markdown emphasis markers (`**bold**`) are lost and code blocks/tables
 * are decorated; prose + lists reconstruct well. Token usage + completion come from the
 * Stop hook + transcript JSONL (also a clean fallback if the scrape yields nothing).
 *
 * Multimodal: image/PDF parts are written to a per-request temp dir and their absolute
 * paths are appended to the trigger; the `Read` tool (enabled only when attachments are
 * present) loads them. Text content is otherwise tool-free.
 */

const PROVIDER = 'claude-subscription';

/** Replaces the heavyweight default Claude Code persona (keeps behaviour + tokens minimal). */
const DEFAULT_SYSTEM_PROMPT = 'You are Claude, a helpful AI assistant.';

// PTY geometry. Wide cols reduce hard-wrapping of the scraped response; tall rows
// keep the response from scrolling out of the emulated screen.
const PTY_COLS = 400;
const PTY_ROWS = 1000;

// A stable, empty working dir trusted once by `claude` (no project CLAUDE.md to
// inherit). Per-request artifacts live in throwaway subdirs beneath it.
const STABLE_CWD = path.join(os.homedir(), '.alma', 'claude-subscription-runtime');

/** Locate the `claude` binary. Inlined (not imported from agentExecutor) to avoid a circular import via ai-model. */
export function findClaudeBinary(): string | null {
    const candidates = [
        path.join(os.homedir(), '.local/bin/claude'),
        '/usr/local/bin/claude',
        '/opt/homebrew/bin/claude',
        path.join(os.homedir(), '.local/share/mise/installs/node/22.22.0/bin/claude'),
    ];
    for (const c of candidates) {
        try {
            if (fs.existsSync(c)) return c;
        } catch {
            /* skip */
        }
    }
    try {
        const p = execSync('which claude', { encoding: 'utf-8' }).trim();
        return p || null;
    } catch {
        return null;
    }
}

/** Augment PATH so the spawned `claude` (and its node runtime) resolve under a stripped GUI Electron environment. */
function buildPath(): string {
    const extraDirs = [
        path.join(os.homedir(), '.local', 'bin'),
        '/usr/local/bin',
        '/opt/homebrew/bin',
        '/opt/homebrew/sbin',
        path.join(os.homedir(), '.bun', 'bin'),
        path.join(os.homedir(), '.cargo', 'bin'),
    ];
    const current = process.env.PATH || '';
    const toAdd = extraDirs.filter(d => !current.split(path.delimiter).includes(d));
    return toAdd.length ? `${toAdd.join(path.delimiter)}${path.delimiter}${current}` : current;
}

// ---------------------------------------------------------------------------
// Minimal VT screen emulator — reconstructs the on-screen text from the PTY byte
// stream so the response region can be scraped/diffed for streaming, and so the
// trust dialog + submit state can be detected.
// ---------------------------------------------------------------------------
interface Screen {
    feed(s: string): void;
    text(): string;
}

function createScreen(rows: number, cols: number): Screen {
    const grid: string[][] = Array.from({ length: rows }, () => new Array<string>(cols).fill(' '));
    let cr = 0;
    let cc = 0;
    let buf = '';

    const scroll = () => {
        grid.shift();
        grid.push(new Array<string>(cols).fill(' '));
        cr = rows - 1;
    };
    const put = (ch: string) => {
        if (cc >= cols) {
            cc = 0;
            cr++;
        }
        if (cr >= rows) scroll();
        grid[cr][cc] = ch;
        cc++;
    };
    const eraseLine = (m: number | undefined) => {
        const r = grid[cr];
        if (m === 0 || m === undefined) for (let i = cc; i < cols; i++) r[i] = ' ';
        else if (m === 1) for (let i = 0; i <= cc; i++) r[i] = ' ';
        else if (m === 2) r.fill(' ');
    };
    const eraseDisp = (m: number | undefined) => {
        if (m === 0 || m === undefined) {
            eraseLine(0);
            for (let r = cr + 1; r < rows; r++) grid[r].fill(' ');
        } else if (m === 1) {
            for (let r = 0; r < cr; r++) grid[r].fill(' ');
            eraseLine(1);
        } else if (m === 2) {
            grid.forEach(r => r.fill(' '));
            cr = 0;
            cc = 0;
        }
    };

    function feed(s: string): void {
        buf += s;
        let i = 0;
        while (i < buf.length) {
            const c = buf[i];
            if (c === '\x1b') {
                const n = buf[i + 1];
                if (n === '[') {
                    // CSI: params 0x30-0x3f, intermediates 0x20-0x2f, final 0x40-0x7e
                    let j = i + 2;
                    while (j < buf.length && buf.charCodeAt(j) >= 0x30 && buf.charCodeAt(j) <= 0x3f) j++;
                    while (j < buf.length && buf.charCodeAt(j) >= 0x20 && buf.charCodeAt(j) <= 0x2f) j++;
                    if (j >= buf.length) return; // incomplete — wait for more
                    const fin = buf[j];
                    const ps = buf
                        .slice(i + 2, j)
                        .replace(/[<>=?]/g, '')
                        .split(';')
                        .map(x => (x === '' ? undefined : parseInt(x, 10)));
                    const a = ps[0];
                    const b = ps[1];
                    if (fin === 'H' || fin === 'f') {
                        cr = Math.min(rows - 1, (a || 1) - 1);
                        cc = Math.min(cols - 1, (b || 1) - 1);
                    } else if (fin === 'A') cr = Math.max(0, cr - (a || 1));
                    else if (fin === 'B') cr = Math.min(rows - 1, cr + (a || 1));
                    else if (fin === 'C') cc = Math.min(cols - 1, cc + (a || 1));
                    else if (fin === 'D') cc = Math.max(0, cc - (a || 1));
                    else if (fin === 'G') cc = Math.min(cols - 1, (a || 1) - 1);
                    else if (fin === 'd') cr = Math.min(rows - 1, (a || 1) - 1);
                    else if (fin === 'E') {
                        cr = Math.min(rows - 1, cr + (a || 1));
                        cc = 0;
                    } else if (fin === 'F') {
                        cr = Math.max(0, cr - (a || 1));
                        cc = 0;
                    } else if (fin === 'J') eraseDisp(a);
                    else if (fin === 'K') eraseLine(a);
                    i = j + 1;
                    continue;
                } else if (n === ']') {
                    // OSC: terminated by BEL or ST
                    let j = i + 2;
                    while (j < buf.length && buf[j] !== '\x07' && !(buf[j] === '\x1b' && buf[j + 1] === '\\')) j++;
                    if (j >= buf.length) return;
                    i = buf[j] === '\x07' ? j + 1 : j + 2;
                    continue;
                } else if (n === 'P' || n === 'X' || n === '^' || n === '_') {
                    // DCS/SOS/PM/APC: terminated by ST
                    let j = i + 2;
                    while (j < buf.length && !(buf[j] === '\x1b' && buf[j + 1] === '\\')) j++;
                    if (j >= buf.length) return;
                    i = j + 2;
                    continue;
                } else if (n === undefined) {
                    return; // lone ESC at end — wait
                } else {
                    i += 2; // ESC + single byte (e.g. ESC=, ESC>) — ignore
                    continue;
                }
            }
            if (c === '\r') {
                cc = 0;
                i++;
                continue;
            }
            if (c === '\n') {
                cr++;
                if (cr >= rows) scroll();
                i++;
                continue;
            }
            if (c === '\b') {
                cc = Math.max(0, cc - 1);
                i++;
                continue;
            }
            if (c === '\x07') {
                i++;
                continue;
            }
            if (c >= ' ') {
                put(c);
                i++;
                continue;
            }
            i++; // other control char
        }
        buf = '';
    }

    const text = () =>
        grid
            .map(r => r.join('').replace(/\s+$/, ''))
            .join('\n')
            .replace(/^\n+|\n+$/g, '');

    return { feed, text };
}

// The assistant-answer marker in claude's TUI.
const RESPONSE_MARKER = '⏺';

// A line that is TUI chrome (input box, status spinner, tool-result gutter) rather
// than response content. Detected by content so the rotating spinner glyph and the
// resting status line are both caught; the bullet "•" is NEVER matched.
function isChromeLine(l: string): boolean {
    return (
        /^\s*[─━╭╮╰╯│┌┐└┘]/.test(l) ||
        /^\s*❯/.test(l) ||
        /^\s*⎿/.test(l) ||
        l.includes('Claude in Chrome') ||
        l.includes('Resume this session') ||
        /for agents\s*$/.test(l) ||
        // bottom-bar indicators: effort selector ("◉ xhigh · /effort"), permission mode
        /^\s*◉/.test(l) ||
        /·\s*\/effort\b/.test(l) ||
        /\bbypass permissions\b/i.test(l) ||
        /⏵⏵/.test(l) ||
        // status / spinner line (rotating glyph + content signals)
        /^\s*[✻✽✺✶✷✸✢✳✦✣✤✥❉❋✲∗*]\s/u.test(l) ||
        /\bfor \d+s\b/.test(l) ||
        /running stop hook/i.test(l) ||
        /esc to interrupt/i.test(l) ||
        /\(\s*\d+s\s*·/.test(l) ||
        /·\s*↓?\s*\d[\d.,]*\s*tokens/i.test(l) ||
        /\w+…\s*\(/.test(l)
    );
}

const TOOL_VERB =
    /^(Read|Reading|Search|Searching|Bash|Run|Running|Fetch|Fetching|Write|Writing|Edit|Editing|List|Listing|Glob|Globbing|Grep|Grepping|Update|Updating|Create|Creating|Web|Task|Launch|Launching)\b/;

/**
 * Extract the last assistant *text* block from the reconstructed screen and de-wrap
 * it. Because the typed input is only a one-line trigger (the whole conversation is
 * in --system-prompt), the input box no longer overlaps the response, so the `⏺`
 * block is the clean answer.
 */
function extractResponse(screenText: string): string {
    const lines = screenText.split('\n');
    const blocks: string[][] = [];
    let cur: string[] | null = null;
    for (const l of lines) {
        if (l.startsWith(RESPONSE_MARKER)) {
            if (cur) blocks.push(cur);
            cur = [l];
            continue;
        }
        if (cur) {
            if (isChromeLine(l)) {
                blocks.push(cur);
                cur = null;
                continue;
            }
            cur.push(l);
        }
    }
    if (cur) blocks.push(cur);

    const textBlocks = blocks.filter(b => {
        const first = b[0].replace(new RegExp(`^${RESPONSE_MARKER}\\s?`), '').trim();
        if (/^[A-Z][\w-]*\(/.test(first)) return false; // ToolName(...)
        if (TOOL_VERB.test(first)) return false; // tool status verb
        if (/…\s*$/.test(first) && first.length < 45) return false; // short "…" status
        return true;
    });
    const chosen = textBlocks[textBlocks.length - 1];
    if (!chosen) return '';

    const norm = chosen.map((l, i) => (i === 0 ? l.replace(new RegExp(`^${RESPONSE_MARKER}\\s?`), '') : l.replace(/^\s{0,2}/, '')));
    const isNewBlock = (t: string) => /^([•‣◦]|\d+[.)]|[-*])\s/.test(t) || /^#{1,6}\s/.test(t) || /^>\s/.test(t);
    const result: string[] = [];
    for (const l of norm) {
        const t = l.trim();
        if (t === '') {
            if (result.length && result[result.length - 1] !== '') result.push('');
            continue;
        }
        const prev = result[result.length - 1];
        if (result.length === 0 || prev === '' || isNewBlock(t)) result.push(t);
        else result[result.length - 1] = `${prev} ${t}`;
    }
    return result
        .join('\n')
        .replace(/[^\S\n]{3,}/g, ' ') // collapse 3+ spaces (TUI alignment padding artifacts)
        .replace(/\n{3,}/g, '\n\n')
        .trim();
}

// ---------------------------------------------------------------------------
// Prompt rendering: history → system prompt, latest turn typed; write image/PDF
// attachments to disk and inline their absolute paths.
// ---------------------------------------------------------------------------
interface RenderedPrompt {
    system: string;
    promptText: string;
    hasAttachments: boolean;
    warnings: SharedV3Warning[];
}

function dataToBuffer(data: unknown): Buffer | null {
    if (data instanceof Uint8Array) return Buffer.from(data);
    if (typeof data === 'string') {
        if (data.startsWith('data:')) {
            const comma = data.indexOf(',');
            if (comma >= 0) return Buffer.from(data.slice(comma + 1), 'base64');
        }
        // assume bare base64
        try {
            return Buffer.from(data, 'base64');
        } catch {
            return null;
        }
    }
    return null;
}

function extForMedia(mediaType: string): string {
    if (mediaType === 'application/pdf') return 'pdf';
    const m = /^image\/([a-z0-9.+-]+)/i.exec(mediaType);
    if (m) return m[1] === 'jpeg' ? 'jpg' : m[1];
    return 'bin';
}

function renderPrompt(prompt: LanguageModelV3Prompt, attachDir: string): RenderedPrompt {
    const systemParts: string[] = [];
    const warnings: SharedV3Warning[] = [];
    let attachIdx = 0;
    let hasAttachments = false;

    const conv = prompt.filter(m => m.role !== 'system');
    for (const m of prompt) {
        if (m.role === 'system' && m.content) systemParts.push(m.content);
    }

    type ConvMsg = (typeof conv)[number];
    // Render one message to plain text. `writeAttachments` controls whether file
    // parts are written to disk + referenced for the Read tool (only for the typed
    // turn) vs. summarised as a placeholder (for history that goes into the prompt).
    const renderMessage = (msg: ConvMsg, writeAttachments: boolean): string => {
        const seg: string[] = [];
        if (msg.role === 'tool') {
            const text = msg.content
                .map(p => {
                    const output = p.type === 'tool-result' ? (p.output as { type?: string; value?: unknown } | undefined) : undefined;
                    const value = output && 'value' in output ? output.value : output;
                    return typeof value === 'string' ? value : JSON.stringify(value);
                })
                .join('\n');
            seg.push(`[tool result] ${text}`);
        } else {
            for (const part of msg.content) {
                if (part.type === 'text' && typeof part.text === 'string') {
                    seg.push(part.text);
                } else if (part.type === 'reasoning' && typeof part.text === 'string') {
                    seg.push(part.text);
                } else if (part.type === 'file') {
                    const mediaType = (part as { mediaType?: string }).mediaType || '';
                    const isImage = mediaType.startsWith('image/');
                    const isPdf = mediaType === 'application/pdf';
                    if (!isImage && !isPdf) {
                        if (writeAttachments)
                            warnings.push({
                                type: 'unsupported',
                                feature: 'attachment',
                                details: `Attachment (${mediaType || 'unknown type'}) is not supported and was skipped.`,
                            });
                        continue;
                    }
                    if (!writeAttachments) {
                        // Prior-turn attachment — reference as context, don't re-Read it.
                        seg.push(`[${isPdf ? 'PDF' : 'image'} attachment]`);
                        continue;
                    }
                    const buf = dataToBuffer((part as { data?: unknown }).data);
                    if (!buf) {
                        warnings.push({
                            type: 'unsupported',
                            feature: 'attachment',
                            details: `Could not read attachment data (${mediaType}); it was skipped.`,
                        });
                        continue;
                    }
                    const file = path.join(attachDir, `att-${attachIdx++}.${extForMedia(mediaType)}`);
                    try {
                        fs.writeFileSync(file, buf);
                        // A natural "read the file at <path>" reliably triggers the Read
                        // tool; a bracketed "[Attached: path]" does not and can hang the turn.
                        seg.push(`(Read the ${isPdf ? 'PDF document' : 'image'} file at this path to view it: ${file})`);
                        hasAttachments = true;
                    } catch {
                        warnings.push({ type: 'unsupported', feature: 'attachment', details: `Failed to write attachment to disk; it was skipped.` });
                    }
                }
            }
        }
        return seg.join('\n').trim();
    };

    const label = (m: ConvMsg) => (m.role === 'assistant' ? 'Assistant' : 'Human');

    // CRITICAL: the ENTIRE conversation (system + every turn) goes via `--system-prompt`
    // (a CLI arg); the TUI is fed only a one-line trigger ("Respond now."). Typing the
    // real (often 30k-token) prompt makes the input box render across many rows whose
    // redraw OVERLAPS the response area in the VT grid, interleaving the answer with
    // input-box text (garbled scrape). A one-line input keeps the box tiny so the
    // scraped response stays clean. Attachments are written from the last turn and
    // their Read-paths appended to the trigger so the model loads them.
    let lastUserIdx = -1;
    for (let i = 0; i < conv.length; i++) if (conv[i].role === 'user') lastUserIdx = i;
    if (lastUserIdx < 0) lastUserIdx = conv.length - 1;

    // Render every turn into the conversation transcript. The last turn writes its
    // attachments to disk (writeAttachments=true) so we can reference their paths.
    const convText = conv
        .map((m, i) => {
            const t = renderMessage(m, i === lastUserIdx);
            return t ? `${label(m)}: ${t}` : '';
        })
        .filter(Boolean)
        .join('\n\n');

    let system = systemParts.join('\n\n');
    if (convText) {
        const lastLabel = label(conv[lastUserIdx]);
        system = `${system}${system ? '\n\n' : ''}# Conversation\n${convText}\n\nRespond to the most recent ${lastLabel} message above. Output only your reply, nothing else.`;
    }

    // The typed trigger. Append attachment Read-paths so the model loads them.
    const attachRefs = hasAttachments ? (convText.match(/\(Read the[^)]*\)/g) || []).join(' ') : '';
    const promptText = attachRefs ? `Respond now. ${attachRefs}` : 'Respond now.';

    return { system: system || DEFAULT_SYSTEM_PROMPT, promptText, hasAttachments, warnings };
}

function mapFinishReason(stopReason: string | null | undefined, subtype?: string): LanguageModelV3FinishReason {
    let unified: LanguageModelV3FinishReason['unified'];
    if (subtype && subtype.startsWith('error')) {
        unified = subtype.includes('max_turns') ? 'length' : 'error';
    } else {
        switch (stopReason) {
            case 'max_tokens':
                unified = 'length';
                break;
            case 'tool_use':
                unified = 'tool-calls';
                break;
            case 'refusal':
                unified = 'content-filter';
                break;
            case 'end_turn':
            case 'stop_sequence':
            default:
                unified = 'stop';
                break;
        }
    }
    return { unified, raw: stopReason ?? subtype ?? undefined };
}

interface ClaudeUsage {
    input_tokens?: number;
    output_tokens?: number;
    cache_read_input_tokens?: number;
    cache_creation_input_tokens?: number;
}

function mapUsage(u: ClaudeUsage | undefined): LanguageModelV3Usage {
    const noCache = u?.input_tokens ?? 0;
    const cacheRead = u?.cache_read_input_tokens ?? 0;
    const cacheWrite = u?.cache_creation_input_tokens ?? 0;
    const output = u?.output_tokens ?? 0;
    return {
        inputTokens: { total: noCache + cacheRead + cacheWrite, noCache, cacheRead, cacheWrite },
        outputTokens: { total: output, text: output, reasoning: undefined },
    };
}

/** A provider-executed tool call recovered from the transcript (claude ran the whole loop in-session). */
interface TranscriptToolCall {
    toolCallId: string;
    toolName: string; // the bare Alma tool name (mcp__alma__ prefix stripped)
    input: unknown;
    result: NonNullable<JSONValue>;
    isError: boolean;
}

/** Best-effort: parse a JSON string back to a value, else return the raw string. */
function coerceJson(s: string): JSONValue {
    try {
        return JSON.parse(s) as JSONValue;
    } catch {
        return s;
    }
}

/** Extract a tool_result's payload (string or `[{type:'text',text}]`) into a JSONValue. */
function extractToolResult(content: unknown): NonNullable<JSONValue> {
    if (typeof content === 'string') return content ? (coerceJson(content) ?? content) : '';
    if (Array.isArray(content)) {
        const text = content
            .filter(
                (c): c is { type: string; text: string } =>
                    !!c && (c as { type?: string }).type === 'text' && typeof (c as { text?: unknown }).text === 'string'
            )
            .map(c => c.text)
            .join('');
        const v = coerceJson(text);
        return v ?? '';
    }
    return (content as JSONValue) ?? '';
}

/** Parse the session transcript for the final assistant text + usage + provider-executed tool calls. */
function parseTranscript(transcriptPath: string): { text: string; usage: LanguageModelV3Usage; stopReason?: string; toolCalls: TranscriptToolCall[] } | null {
    let raw: string;
    try {
        raw = fs.readFileSync(transcriptPath, 'utf8');
    } catch {
        return null;
    }
    let text = '';
    let inTok = 0;
    let outTok = 0;
    let cacheRead = 0;
    let cacheWrite = 0;
    let stopReason: string | undefined;
    const toolCalls: TranscriptToolCall[] = [];
    const byId = new Map<string, TranscriptToolCall>();
    const MCP_PREFIX = `mcp__${MCP_SERVER_NAME}__`;
    for (const line of raw.split('\n')) {
        const t = line.trim();
        if (!t) continue;
        try {
            const o = JSON.parse(t) as {
                type?: string;
                message?: {
                    content?: Array<{
                        type?: string;
                        text?: string;
                        id?: string;
                        name?: string;
                        input?: unknown;
                        tool_use_id?: string;
                        content?: unknown;
                        is_error?: boolean;
                    }>;
                    usage?: ClaudeUsage;
                    stop_reason?: string | null;
                };
                stop_reason?: string | null;
            };
            if (o.type === 'assistant' && o.message) {
                const blocks = o.message.content || [];
                const txt = blocks
                    .filter(c => c.type === 'text' && c.text)
                    .map(c => c.text as string)
                    .join('');
                if (txt) text = txt; // last assistant text wins
                // Provider-executed tool calls (only our MCP-bridged tools; skip claude's own Read for attachments).
                for (const c of blocks) {
                    if (c.type === 'tool_use' && c.id && typeof c.name === 'string' && c.name.startsWith(MCP_PREFIX)) {
                        const tc: TranscriptToolCall = {
                            toolCallId: c.id,
                            toolName: c.name.slice(MCP_PREFIX.length),
                            input: c.input ?? {},
                            result: '',
                            isError: false,
                        };
                        toolCalls.push(tc);
                        byId.set(c.id, tc);
                    }
                }
                const u = o.message.usage;
                if (u) {
                    inTok += u.input_tokens ?? 0;
                    outTok += u.output_tokens ?? 0;
                    cacheRead += u.cache_read_input_tokens ?? 0;
                    cacheWrite += u.cache_creation_input_tokens ?? 0;
                }
                if (o.message.stop_reason) stopReason = o.message.stop_reason;
            } else if (o.type === 'user' && o.message && Array.isArray(o.message.content)) {
                for (const c of o.message.content) {
                    if (c.type === 'tool_result' && c.tool_use_id) {
                        const tc = byId.get(c.tool_use_id);
                        if (tc) {
                            tc.result = extractToolResult(c.content);
                            tc.isError = !!c.is_error;
                        }
                    }
                }
            } else if (o.type === 'result') {
                if (o.stop_reason) stopReason = o.stop_reason;
            }
        } catch {
            /* skip */
        }
    }
    return {
        text,
        usage: mapUsage({ input_tokens: inTok, output_tokens: outTok, cache_read_input_tokens: cacheRead, cache_creation_input_tokens: cacheWrite }),
        stopReason,
        toolCalls,
    };
}

// Terminal-capability query responder (so Ink starts) — exact replies validated
// against claude 2.1.160.
function terminalReplies(data: string): string {
    /* eslint-disable no-control-regex */
    const r: string[] = [];
    if (/\x1b\[(0)?c/.test(data)) r.push('\x1b[?1;2c'); // DA1
    if (/\x1b\[>(0)?c/.test(data)) r.push('\x1b[>0;0;0c'); // DA2
    if (/\x1b\[6n/.test(data)) r.push('\x1b[1;1R'); // DSR cursor
    if (/\x1b\[5n/.test(data)) r.push('\x1b[0n'); // DSR status
    if (/\x1b\[>(0)?q/.test(data)) r.push('\x1bP>|alma\x1b\\'); // XTVERSION
    if (/\x1b\[18t/.test(data)) r.push(`\x1b[8;${PTY_ROWS};${PTY_COLS}t`); // window size
    return r.join('');
    /* eslint-enable no-control-regex */
}

interface ToolBridge {
    scriptPath: string; // the stdio MCP server script (writeMcpBridgeScript)
    toolsFile: string; // JSON file with [{name, description, inputSchema}]
    threadId: string; // loopback execution context
}

function buildArgs(modelId: string, system: string, settings: string, hasAttachments: boolean, toolBridge: ToolBridge | null): string[] {
    let mcpConfig = '{"mcpServers":{}}';
    // Only the Read tool (for image/PDF attachments); otherwise a pure chat model.
    let allowedTools = hasAttachments ? 'Read' : '';
    if (toolBridge) {
        // Expose Alma's selected tools as a stdio MCP server. claude calls them
        // natively (`mcp__alma__<tool>`); the bridge proxies to Alma's loopback.
        mcpConfig = JSON.stringify({
            mcpServers: {
                [MCP_SERVER_NAME]: {
                    command: process.execPath,
                    args: [toolBridge.scriptPath],
                    env: {
                        // Run the Electron binary as plain Node so it executes the script.
                        ELECTRON_RUN_AS_NODE: '1',
                        ALMA_API_URL: `http://127.0.0.1:${process.env.ALMA_API_PORT || '23001'}`,
                        ALMA_TOOLS_FILE: toolBridge.toolsFile,
                        ALMA_THREAD_ID: toolBridge.threadId,
                    },
                },
            },
        });
        // Allow every tool from the alma MCP server (+ Read when attachments present).
        const allow = [`mcp__${MCP_SERVER_NAME}`];
        if (hasAttachments) allow.push('Read');
        allowedTools = allow.join(' ');
    }
    return [
        '--settings',
        settings,
        '--model',
        modelId,
        '--dangerously-skip-permissions',
        '--system-prompt',
        system,
        '--strict-mcp-config',
        '--mcp-config',
        mcpConfig,
        '--setting-sources',
        '',
        '--allowedTools',
        allowedTools,
    ];
}

const SUBMIT_QUIESCENT_MS = 800;
const STARTUP_TIMEOUT_MS = 60_000;
const STOP_TIMEOUT_MS = 300_000;

/**
 * Drive interactive `claude` in a PTY and translate the streaming response into
 * AI SDK stream parts.
 */
function runClaude(modelId: string, options: LanguageModelV3CallOptions, cliOpts: { threadId?: string } = {}): ReadableStream<LanguageModelV3StreamPart> {
    return new ReadableStream<LanguageModelV3StreamPart>({
        start(controller) {
            const claudePath = findClaudeBinary();
            if (!claudePath) {
                controller.enqueue({ type: 'stream-start', warnings: [] });
                controller.enqueue({
                    type: 'error',
                    error: new Error('The `claude` CLI was not found. Install Claude Code and log in (run `claude`) to use the Claude Subscription provider.'),
                });
                controller.close();
                return;
            }

            // Per-request artifacts live under the stable, trusted cwd.
            fs.mkdirSync(STABLE_CWD, { recursive: true });
            // Self-heal: sweep req- dirs orphaned by a prior crash (cleanup didn't run).
            try {
                const cutoff = Date.now() - 10 * 60 * 1000;
                for (const name of fs.readdirSync(STABLE_CWD)) {
                    if (!name.startsWith('req-')) continue;
                    const p = path.join(STABLE_CWD, name);
                    try {
                        if (fs.statSync(p).mtimeMs < cutoff) fs.rmSync(p, { recursive: true, force: true });
                    } catch {
                        /* ignore */
                    }
                }
            } catch {
                /* ignore */
            }
            const reqDir = fs.mkdtempSync(path.join(STABLE_CWD, 'req-'));
            const eventsFile = path.join(reqDir, 'events.log');
            const hookSh = path.join(reqDir, 'hook.sh');
            fs.writeFileSync(eventsFile, '');
            fs.writeFileSync(
                hookSh,
                ['#!/bin/sh', 'set -eu', 'event="$1"', 'payload="$(cat)"', 'printf \'%s\\t%s\\n\' "$event" "$payload" >> "$ALMA_EVENTS"', 'exit 0', ''].join(
                    '\n'
                ),
                { mode: 0o755 }
            );
            const settings = JSON.stringify({
                hooks: {
                    SessionStart: [{ matcher: '*', hooks: [{ type: 'command', command: `${hookSh} SessionStart` }] }],
                    Stop: [{ matcher: '*', hooks: [{ type: 'command', command: `${hookSh} Stop` }] }],
                },
            });

            const { system, promptText, hasAttachments, warnings } = renderPrompt(options.prompt, reqDir);

            // Tool calling: expose the caller's function tools as a stdio MCP server so
            // claude can invoke them natively and run the whole tool loop inside its own
            // session. The tools execute via Alma's loopback (POST /api/tools/invoke).
            const functionTools = (options.tools || []).filter((t): t is Extract<typeof t, { type: 'function' }> => t.type === 'function');
            const toolNames = new Set(functionTools.map(t => t.name));
            let toolBridge: ToolBridge | null = null;
            const toolsEnabled = functionTools.length > 0;
            if (toolsEnabled) {
                try {
                    const toolsFile = path.join(reqDir, 'tools.json');
                    fs.writeFileSync(
                        toolsFile,
                        JSON.stringify(
                            functionTools.map(t => ({
                                name: t.name,
                                description: t.description || '',
                                inputSchema: t.inputSchema && (t.inputSchema as { type?: string }).type ? t.inputSchema : { type: 'object', properties: {} },
                            }))
                        )
                    );
                    const scriptPath = writeMcpBridgeScript(reqDir);
                    toolBridge = { scriptPath, toolsFile, threadId: cliOpts.threadId || 'claude-subscription' };
                } catch (e) {
                    warnings.push({
                        type: 'unsupported',
                        feature: 'tools',
                        details: `Failed to set up the Alma tool bridge: ${e instanceof Error ? e.message : String(e)}. Tools will be unavailable for this turn.`,
                    });
                    toolBridge = null;
                }
            }

            const screen = createScreen(PTY_ROWS, PTY_COLS);
            const child = pty.spawn(claudePath, buildArgs(modelId, system, settings, hasAttachments, toolBridge), {
                name: 'xterm-256color',
                cols: PTY_COLS,
                rows: PTY_ROWS,
                cwd: STABLE_CWD,
                env: { ...process.env, PATH: buildPath(), TERM: 'xterm-256color', ALMA_EVENTS: eventsFile } as Record<string, string>,
            });

            let finished = false;
            let textOpen = false;
            let emitted = '';
            let rawSeen = '';
            let trustAnswered = false;
            let lastDataTs = Date.now();
            let typed = false;
            let typedAt = 0;
            let genStarted = false; // the model has begun responding (spinner/answer marker seen)
            let submitRetries = 0;
            let stopping = false; // Stop hook fired; draining the final TUI render before finalizing
            let stopTp: string | null = null;
            let sessionId: string | null = null;
            const textId = 'txt-0';
            const startTs = Date.now();
            const promptProbe = promptText.replace(/\s+/g, ' ').trim().slice(0, 18);
            // The model is actively responding once a status spinner / answer marker shows.
            const genActive = (s: string, names: string[]) =>
                s.includes(RESPONSE_MARKER) || /esc to interrupt|running stop hook|\(\s*\d+s\s*·/.test(s) || names.includes('Stop');
            // The just-typed prompt is still sitting unsent in the input box (caret line).
            const promptStillInBox = (s: string) => !!promptProbe && s.split('\n').some(l => /^\s*❯/.test(l) && l.replace(/\s+/g, ' ').includes(promptProbe));

            const cleanup = () => {
                try {
                    child.kill();
                } catch {
                    /* ignore */
                }
                try {
                    fs.rmSync(reqDir, { recursive: true, force: true });
                } catch {
                    /* ignore */
                }
                if (options.abortSignal) options.abortSignal.removeEventListener('abort', onAbort);
                clearInterval(poll);
            };

            const fail = (err: unknown) => {
                if (finished) return;
                finished = true;
                if (textOpen) controller.enqueue({ type: 'text-end', id: textId });
                controller.enqueue({ type: 'error', error: err instanceof Error ? err : new Error(String(err)) });
                controller.close();
                cleanup();
            };

            const onAbort = () => fail(new Error('aborted'));
            if (options.abortSignal) {
                if (options.abortSignal.aborted) {
                    onAbort();
                    return;
                }
                options.abortSignal.addEventListener('abort', onAbort, { once: true });
            }

            controller.enqueue({ type: 'stream-start', warnings });

            // Stream the response by scraping the TUI. Because the typed input is only a
            // one-line trigger (the whole conversation is in --system-prompt), the input
            // box does NOT overlap the response, so the scraped `⏺` block is clean. We
            // emit the growing suffix (common-prefix diff) as text-deltas — live token-ish
            // streaming. TRADE-OFF: the text is the TUI's rendered form (Markdown emphasis
            // markers lost, code blocks/tables decorated); prose + lists reconstruct well.
            const pumpResponse = () => {
                if (finished) return;
                // With tools, claude renders tool-call/result blocks interleaved with prose;
                // scraping that cleanly is unreliable. Instead we stay quiet during the turn
                // and emit ordered tool-call/tool-result + final text from the transcript at
                // finalize (correct ordering: tools first, then the answer).
                if (toolBridge) return;
                const full = extractResponse(screen.text());
                if (!full || !full.startsWith(emitted)) return; // wait for stable growth
                const delta = full.slice(emitted.length);
                if (!delta) return;
                if (!textOpen) {
                    controller.enqueue({ type: 'text-start', id: textId });
                    textOpen = true;
                }
                controller.enqueue({ type: 'text-delta', id: textId, delta });
                emitted = full;
            };

            // Fallback: stream the clean transcript text once (used only if the scrape
            // produced nothing).
            const emitClean = (text: string) => {
                if (!text || emitted) return;
                if (!textOpen) {
                    controller.enqueue({ type: 'text-start', id: textId });
                    textOpen = true;
                }
                for (const chunk of text.match(/[\s\S]{1,48}/g) || [text]) {
                    controller.enqueue({ type: 'text-delta', id: textId, delta: chunk });
                }
                emitted = text;
            };

            // Emit recovered tool calls as provider-executed V3 parts. `providerExecuted:true`
            // tells the AI SDK NOT to re-run them (claude already executed them in-session);
            // `dynamic:true` marks them as runtime/MCP tools. UI shows tool cards without
            // double execution. Emitted before the final text so cards precede the answer.
            const emitToolParts = (calls: TranscriptToolCall[]) => {
                for (const tc of calls) {
                    controller.enqueue({
                        type: 'tool-call',
                        toolCallId: tc.toolCallId,
                        toolName: tc.toolName,
                        input: JSON.stringify(tc.input ?? {}),
                        providerExecuted: true,
                        dynamic: !toolNames.has(tc.toolName),
                    });
                    controller.enqueue({
                        type: 'tool-result',
                        toolCallId: tc.toolCallId,
                        toolName: tc.toolName,
                        result: tc.result,
                        isError: tc.isError || undefined,
                        dynamic: !toolNames.has(tc.toolName),
                    });
                }
            };

            const readEvents = (): { event: string; payload: string }[] => {
                try {
                    return fs
                        .readFileSync(eventsFile, 'utf8')
                        .split('\n')
                        .filter(Boolean)
                        .map(l => {
                            const i = l.indexOf('\t');
                            return { event: l.slice(0, i), payload: l.slice(i + 1) };
                        });
                } catch {
                    return [];
                }
            };

            child.onData(d => {
                rawSeen += d;
                if (rawSeen.length > 200_000) rawSeen = rawSeen.slice(-100_000);
                lastDataTs = Date.now();
                screen.feed(d);
                const replies = terminalReplies(d);
                if (replies) child.write(replies);
                // Auto-confirm the workspace-trust dialog (only before the session starts).
                if (!trustAnswered && !typed && /trust/i.test(rawSeen) && /Yes,/i.test(rawSeen)) {
                    trustAnswered = true;
                    setTimeout(() => {
                        try {
                            child.write('\r');
                        } catch {
                            /* ignore */
                        }
                    }, 300);
                }
                if (typed) pumpResponse();
            });

            child.onExit(() => {
                if (finished) return;
                // Exited (with or without a Stop) — finalize with whatever we have.
                finalize(stopTp);
            });

            const finalize = (transcriptPath: string | null) => {
                if (finished) return;
                pumpResponse(); // flush any last scraped delta
                let usage: LanguageModelV3Usage = mapUsage(undefined);
                let stopReason: string | undefined;
                if (transcriptPath) {
                    // Retry: the transcript flushes slightly after the Stop hook fires.
                    for (let attempt = 0; attempt < 40; attempt++) {
                        const parsed = parseTranscript(transcriptPath);
                        if (parsed && (parsed.text || parsed.toolCalls.length > 0)) {
                            usage = parsed.usage;
                            stopReason = parsed.stopReason;
                            // Surface provider-executed tool calls (cards) before the final text.
                            if (parsed.toolCalls.length > 0) emitToolParts(parsed.toolCalls);
                            // Reconcile the live scrape against the authoritative transcript.
                            // The scrape can stall on LONG responses (the `⏺` block scrolls
                            // off the emulated screen, so the diff diverges) — leaving only
                            // the first part streamed. If what was streamed is a prefix of the
                            // clean transcript (ignoring whitespace — the scrape de-wraps and
                            // the transcript keeps exact newlines), emit the transcript's tail
                            // to complete it without duplicating.
                            if (!emitted) {
                                emitClean(parsed.text);
                            } else {
                                // Compare ignoring whitespace AND markdown markers: the scrape
                                // is the TUI's RENDERED form (e.g. `**bold**` → plain, headings
                                // lose `#`), while the transcript keeps raw markdown. Strip both
                                // of `* _ ` ~ # >` + whitespace before the prefix check.
                                const INSIG = /[\s*_`~#>]/;
                                const strip = (s: string) => s.replace(/[\s*_`~#>]/g, '');
                                const emittedSig = strip(emitted);
                                const fullSig = strip(parsed.text);
                                if (fullSig.length > emittedSig.length && fullSig.startsWith(emittedSig)) {
                                    // walk the raw transcript past `emittedSig.length` significant chars
                                    let sig = 0;
                                    let pos = 0;
                                    while (pos < parsed.text.length && sig < emittedSig.length) {
                                        if (!INSIG.test(parsed.text[pos])) sig++;
                                        pos++;
                                    }
                                    const tail = parsed.text.slice(pos).replace(/^[*_`~]+/, ''); // drop stray closing markers
                                    if (tail.trim()) {
                                        if (!textOpen) {
                                            controller.enqueue({ type: 'text-start', id: textId });
                                            textOpen = true;
                                        }
                                        controller.enqueue({ type: 'text-delta', id: textId, delta: tail });
                                        emitted = parsed.text;
                                    }
                                }
                            }
                            break;
                        }
                        const until = Date.now() + 50;
                        while (Date.now() < until) {
                            /* brief synchronous backoff */
                        }
                    }
                }
                finished = true;
                if (textOpen) controller.enqueue({ type: 'text-end', id: textId });
                controller.enqueue({ type: 'finish', finishReason: mapFinishReason(stopReason), usage });
                controller.close();
                cleanup();
            };

            const poll = setInterval(() => {
                if (finished) return;
                const evs = readEvents();
                const names = evs.map(e => e.event);
                if (!sessionId) {
                    const ss = evs.find(e => e.event === 'SessionStart');
                    if (ss) {
                        try {
                            sessionId = (JSON.parse(ss.payload) as { session_id?: string }).session_id || null;
                        } catch {
                            /* ignore */
                        }
                    }
                }
                // Submit the prompt once the session has started and Ink is quiescent.
                if (!typed && names.includes('SessionStart') && Date.now() - lastDataTs > SUBMIT_QUIESCENT_MS) {
                    typed = true;
                    typedAt = Date.now();
                    // Bracketed paste preserves multi-line prompts (a bare newline would submit early).
                    child.write(`\x1b[200~${promptText}\x1b[201~`);
                    setTimeout(() => {
                        try {
                            child.write('\r');
                        } catch {
                            /* ignore */
                        }
                    }, 250);
                }
                // Submit watchdog: PTY submission is occasionally dropped. Re-press Enter
                // ONLY while the prompt is still unsent in the input box — never blindly,
                // or an empty Enter queues a spurious extra turn.
                if (typed && !genStarted && !finished) {
                    const s = screen.text();
                    if (genActive(s, names) || !promptStillInBox(s)) {
                        genStarted = true;
                    } else if (Date.now() - typedAt > 2500 && submitRetries < 3) {
                        submitRetries++;
                        typedAt = Date.now();
                        try {
                            child.write('\r');
                        } catch {
                            /* ignore */
                        }
                    }
                }
                // Completion: the Stop hook fires when the model finishes, but the TUI may
                // still be flushing the final render — drain until the PTY goes quiet.
                if (typed && !stopping && names.includes('Stop')) {
                    stopping = true;
                    const stop = evs.find(e => e.event === 'Stop');
                    try {
                        stopTp = stop ? (JSON.parse(stop.payload) as { transcript_path?: string }).transcript_path || null : null;
                    } catch {
                        /* ignore */
                    }
                }
                if (stopping) {
                    pumpResponse();
                    // Finalize once the PTY has been quiet for a beat (transcript flushed).
                    if (Date.now() - lastDataTs > 400) {
                        finalize(stopTp);
                        return;
                    }
                }
                // Timeouts.
                const elapsed = Date.now() - startTs;
                if (!typed && elapsed > STARTUP_TIMEOUT_MS) fail(new Error('Timed out waiting for the claude session to start.'));
                else if (elapsed > STOP_TIMEOUT_MS) fail(new Error('Timed out waiting for the claude response to finish.'));
            }, 100);
        },
    });
}

/**
 * Create an AI SDK LanguageModelV3 backed by the local interactive `claude` CLI.
 * Returned by getAIModel()'s `claude-subscription` case; downstream
 * streamText/generateText consume it unchanged.
 */
export function createClaudeCliModel(modelId: string, opts: { threadId?: string } = {}): LanguageModelV3 {
    return {
        specificationVersion: 'v3',
        provider: PROVIDER,
        modelId,
        supportedUrls: {},

        async doStream(options: LanguageModelV3CallOptions) {
            return { stream: runClaude(modelId, options, opts) };
        },

        async doGenerate(options: LanguageModelV3CallOptions) {
            const stream = runClaude(modelId, options, opts);
            const reader = stream.getReader();

            let text = '';
            const warnings: SharedV3Warning[] = [];
            const toolParts: LanguageModelV3Content[] = [];
            let finishReason: LanguageModelV3FinishReason = mapFinishReason('end_turn');
            let usage: LanguageModelV3Usage = mapUsage(undefined);
            let streamError: unknown;

            for (;;) {
                const { done, value } = await reader.read();
                if (done) break;
                switch (value.type) {
                    case 'stream-start':
                        warnings.push(...value.warnings);
                        break;
                    case 'text-delta':
                        text += value.delta;
                        break;
                    case 'tool-call':
                        toolParts.push({
                            type: 'tool-call',
                            toolCallId: value.toolCallId,
                            toolName: value.toolName,
                            input: value.input,
                            providerExecuted: value.providerExecuted,
                            dynamic: value.dynamic,
                        });
                        break;
                    case 'tool-result':
                        toolParts.push({
                            type: 'tool-result',
                            toolCallId: value.toolCallId,
                            toolName: value.toolName,
                            result: value.result,
                            isError: value.isError,
                            dynamic: value.dynamic,
                        });
                        break;
                    case 'finish':
                        finishReason = value.finishReason;
                        usage = value.usage;
                        break;
                    case 'error':
                        streamError = value.error;
                        break;
                    default:
                        break;
                }
            }

            if (streamError) throw streamError;

            // Tool parts first (they precede the answer), then the final text.
            const content: LanguageModelV3Content[] = [...toolParts, { type: 'text', text }];
            return { content, finishReason, usage, warnings };
        },
    };
}
