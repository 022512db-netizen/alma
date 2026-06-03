import { execSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import * as pty from 'node-pty';
import type {
    LanguageModelV3,
    LanguageModelV3CallOptions,
    LanguageModelV3Content,
    LanguageModelV3FinishReason,
    LanguageModelV3Prompt,
    LanguageModelV3StreamPart,
    LanguageModelV3Usage,
    SharedV3Warning,
} from '@ai-sdk/provider';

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
 * Response TEXT comes from the clean transcript JSONL that claude writes to
 * ~/.claude/projects/<cwd>/<session>.jsonl — NOT from scraping the TUI. (Scraping
 * the rendered screen interleaves the answer with system-prompt / panel content on
 * overlapping screen cells and is impossible to reliably de-interleave; the
 * transcript is the model's exact output.) TRADE-OFF: the transcript is written
 * once when the turn completes, so this is per-MESSAGE, not per-token — the reply
 * appears, clean and complete, after generation finishes. A minimal VT emulator is
 * still run, but only to detect the workspace-trust dialog and whether the prompt
 * was submitted (the submit watchdog).
 *
 * To keep the typed TUI input small (the whole 30k-token conversation would be slow
 * to type and unreliable to submit), the system prompt + prior turns are passed via
 * `--system-prompt` (a CLI arg) and only the latest user turn is typed.
 *
 * Multimodal: image/PDF parts are written to a per-request temp dir and their
 * absolute paths are inlined into the typed turn; the `Read` tool (enabled only
 * when attachments are present) loads them. Text content is otherwise tool-free.
 */

const PROVIDER = 'claude-subscription';

/** Replaces the heavyweight default Claude Code persona (keeps behaviour + tokens minimal). */
const DEFAULT_SYSTEM_PROMPT = 'You are Claude, a helpful AI assistant.';

// PTY geometry. Text comes from the transcript, so this only affects the VT used
// for trust/submit detection; a roomy size keeps the input box recognisable.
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
// stream. Used only to detect the trust dialog and whether the typed prompt was
// submitted (the submit watchdog); response text comes from the transcript.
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

// The assistant-answer marker in claude's TUI. Used only to detect that generation
// has started (response TEXT itself comes from the clean transcript, not the screen).
const RESPONSE_MARKER = '⏺';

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

    // Only the final user turn is TYPED into the TUI; all prior turns + the system
    // prompt go via `--system-prompt` (a CLI arg). Typing the whole (often 30k-token)
    // conversation would be slow and unreliable to submit. Response TEXT comes from the
    // clean transcript JSONL, not the scraped TUI, so the typed input size no longer
    // affects correctness — it just needs to carry the latest turn + attachment paths.
    let lastUserIdx = -1;
    for (let i = 0; i < conv.length; i++) if (conv[i].role === 'user') lastUserIdx = i;
    if (lastUserIdx < 0) lastUserIdx = conv.length - 1;

    const historyMsgs = conv.slice(0, lastUserIdx);
    const typedMsgs = conv.slice(lastUserIdx);

    const historyText = historyMsgs
        .map(m => {
            const t = renderMessage(m, false);
            return t ? `${label(m)}: ${t}` : '';
        })
        .filter(Boolean)
        .join('\n\n');

    const typedText = typedMsgs
        .map(m => {
            const t = renderMessage(m, true);
            if (!t) return '';
            return typedMsgs.length > 1 ? `${label(m)}: ${t}` : t;
        })
        .filter(Boolean)
        .join('\n\n');

    let system = systemParts.join('\n\n');
    if (historyText) system = `${system}${system ? '\n\n' : ''}# Conversation so far\n${historyText}`;

    return { system: system || DEFAULT_SYSTEM_PROMPT, promptText: typedText || 'Respond now.', hasAttachments, warnings };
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

/** Parse the session transcript for the final assistant text + aggregated usage. */
function parseTranscript(transcriptPath: string): { text: string; usage: LanguageModelV3Usage; stopReason?: string } | null {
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
    for (const line of raw.split('\n')) {
        const t = line.trim();
        if (!t) continue;
        try {
            const o = JSON.parse(t) as {
                type?: string;
                message?: { content?: Array<{ type?: string; text?: string }>; usage?: ClaudeUsage; stop_reason?: string | null };
                stop_reason?: string | null;
            };
            if (o.type === 'assistant' && o.message) {
                const txt = (o.message.content || [])
                    .filter(c => c.type === 'text' && c.text)
                    .map(c => c.text as string)
                    .join('');
                if (txt) text = txt; // last assistant text wins
                const u = o.message.usage;
                if (u) {
                    inTok += u.input_tokens ?? 0;
                    outTok += u.output_tokens ?? 0;
                    cacheRead += u.cache_read_input_tokens ?? 0;
                    cacheWrite += u.cache_creation_input_tokens ?? 0;
                }
                if (o.message.stop_reason) stopReason = o.message.stop_reason;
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

function buildArgs(modelId: string, system: string, settings: string, hasAttachments: boolean): string[] {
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
        '{"mcpServers":{}}',
        '--setting-sources',
        '',
        // Only the Read tool (for image/PDF attachments); otherwise a pure chat model.
        '--allowedTools',
        hasAttachments ? 'Read' : '',
    ];
}

const SUBMIT_QUIESCENT_MS = 800;
const STARTUP_TIMEOUT_MS = 60_000;
const STOP_TIMEOUT_MS = 300_000;

/**
 * Drive interactive `claude` in a PTY and translate the streaming response into
 * AI SDK stream parts.
 */
function runClaude(modelId: string, options: LanguageModelV3CallOptions): ReadableStream<LanguageModelV3StreamPart> {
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
            if (options.tools && options.tools.length > 0) {
                warnings.push({
                    type: 'unsupported',
                    feature: 'tools',
                    details: `Claude Subscription (CLI) runs as a chat model; ${options.tools.length} caller tool definition(s) are ignored.`,
                });
            }

            const screen = createScreen(PTY_ROWS, PTY_COLS);
            const child = pty.spawn(claudePath, buildArgs(modelId, system, settings, hasAttachments), {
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

            // Response TEXT comes from the clean transcript JSONL — NOT the scraped TUI.
            // The TUI render interleaves the response with system-prompt / panel content
            // on overlapping screen cells, which is impossible to reliably de-interleave;
            // the transcript is the model's exact output. Emit it in small chunks at the
            // end for a streaming feel (the transcript is written once, when complete).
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
            });

            child.onExit(() => {
                if (finished) return;
                // Exited (with or without a Stop) — finalize with whatever we have.
                finalize(stopTp);
            });

            const finalize = (transcriptPath: string | null) => {
                if (finished) return;
                let usage: LanguageModelV3Usage = mapUsage(undefined);
                let stopReason: string | undefined;
                if (transcriptPath) {
                    // Retry: the transcript flushes slightly after the Stop hook fires.
                    for (let attempt = 0; attempt < 40; attempt++) {
                        const parsed = parseTranscript(transcriptPath);
                        if (parsed && parsed.text) {
                            usage = parsed.usage;
                            stopReason = parsed.stopReason;
                            emitClean(parsed.text);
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
export function createClaudeCliModel(modelId: string): LanguageModelV3 {
    return {
        specificationVersion: 'v3',
        provider: PROVIDER,
        modelId,
        supportedUrls: {},

        async doStream(options: LanguageModelV3CallOptions) {
            return { stream: runClaude(modelId, options) };
        },

        async doGenerate(options: LanguageModelV3CallOptions) {
            const stream = runClaude(modelId, options);
            const reader = stream.getReader();

            let text = '';
            const warnings: SharedV3Warning[] = [];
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

            const content: LanguageModelV3Content[] = [{ type: 'text', text }];
            return { content, finishReason, usage, warnings };
        },
    };
}
