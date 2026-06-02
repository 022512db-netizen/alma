import { spawn } from 'node:child_process';
import { execSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type {
    LanguageModelV2,
    LanguageModelV2CallOptions,
    LanguageModelV2CallWarning,
    LanguageModelV2Content,
    LanguageModelV2FinishReason,
    LanguageModelV2Prompt,
    LanguageModelV2StreamPart,
    LanguageModelV2Usage,
} from '@ai-sdk/provider';

/**
 * Claude Subscription provider backed by the local `claude` CLI binary.
 *
 * Why a CLI driver instead of HTTP: as of 2026-04-04 Anthropic deployed
 * client-identity checks that reject any request not coming from the genuine
 * Claude Code binary, billing HTTP "cloaking" proxies against the pay-as-you-go
 * bucket ("You're out of extra usage"). Driving the real binary is the only path
 * that bills against the Pro/Max subscription.
 *
 * Why pipes (child_process) and not a PTY: `claude -p --input-format stream-json`
 * REQUIRES piped stdin — under a TTY it errors with "Input must be provided
 * either through stdin or as a prompt argument", and the PTY line discipline
 * echoes the stdin back into stdout, corrupting the JSONL stream. A PTY also
 * provides zero billing benefit: plain piped `claude -p` already bills against
 * the subscription (the result stream reports `rateLimitType: "five_hour"`,
 * not the extra-usage bucket). So pipes are both the only workable and the
 * correct transport here.
 *
 * The CLI is run fully isolated (no user settings/hooks, no MCP, no tools, a
 * replaced system prompt, a throwaway cwd) so it behaves as a pure conversational
 * model and never inherits the user's project CLAUDE.md, skills, or hooks.
 */

const PROVIDER = 'claude-subscription';

/**
 * Minimal default system prompt. We ALWAYS pass `--system-prompt` because that
 * REPLACES the CLI's heavyweight default Claude Code persona (agentic tooling,
 * memory, skills framing). Without it an empty system prompt falls back to that
 * default, which both changes behaviour and balloons the input token count.
 */
const DEFAULT_SYSTEM_PROMPT = 'You are Claude, a helpful AI assistant.';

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
function buildEnv(): NodeJS.ProcessEnv {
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
    return {
        ...process.env,
        PATH: toAdd.length ? `${toAdd.join(path.delimiter)}${path.delimiter}${current}` : current,
    };
}

/** Anthropic Messages content block (the shape the CLI's stream-json input accepts). */
type ContentBlock =
    | { type: 'text'; text: string }
    | { type: 'image'; source: { type: 'base64'; media_type: string; data: string } | { type: 'url'; url: string } }
    | { type: 'document'; source: { type: 'base64'; media_type: string; data: string } | { type: 'url'; url: string } };

interface RenderedPrompt {
    system: string;
    content: ContentBlock[];
    warnings: LanguageModelV2CallWarning[];
}

/** Convert an AI SDK file part's data into a base64 string + (no URL), or a URL source. */
function fileToBlock(part: { data: unknown; mediaType: string; filename?: string }, warnings: LanguageModelV2CallWarning[]): ContentBlock | null {
    const mediaType = part.mediaType || '';
    const isImage = mediaType.startsWith('image/');
    const isPdf = mediaType === 'application/pdf';
    if (!isImage && !isPdf) {
        // text-like files are inlined as text upstream (processFilePartsToText); anything
        // else (audio, archives, …) cannot be embedded for a text/vision chat model.
        warnings.push({
            type: 'other',
            message: `Attachment ${part.filename ? `"${part.filename}" ` : ''}(${mediaType || 'unknown type'}) is not supported and was skipped.`,
        });
        return null;
    }

    let source: { type: 'base64'; media_type: string; data: string } | { type: 'url'; url: string } | null = null;
    const data = part.data;
    if (data instanceof URL) {
        source = { type: 'url', url: data.toString() };
    } else if (typeof data === 'string') {
        if (data.startsWith('data:')) {
            const comma = data.indexOf(',');
            const header = data.slice(0, comma);
            const b64 = data.slice(comma + 1);
            const mt = header.slice(5, header.indexOf(';') >= 0 ? header.indexOf(';') : header.length) || mediaType;
            source = { type: 'base64', media_type: mt, data: b64 };
        } else if (/^https?:\/\//i.test(data)) {
            source = { type: 'url', url: data };
        } else {
            // assume already base64-encoded
            source = { type: 'base64', media_type: mediaType, data };
        }
    } else if (data instanceof Uint8Array) {
        source = { type: 'base64', media_type: mediaType, data: Buffer.from(data).toString('base64') };
    }

    if (!source) {
        warnings.push({ type: 'other', message: `Could not read attachment data (${mediaType}); it was skipped.` });
        return null;
    }
    return isImage ? { type: 'image', source } : { type: 'document', source };
}

/**
 * Render the AI SDK prompt into the single-message form the CLI expects.
 *
 * `claude -p --input-format stream-json` treats EACH `user` line as a new turn
 * (making one API call per line) and ignores replayed `assistant` lines, so the
 * full conversation history is flattened into ONE user message whose `content`
 * is an ordered array of text + image/document blocks (verified to use exactly
 * one API call while preserving context). System blocks go to `--system-prompt`.
 */
function renderPrompt(prompt: LanguageModelV2Prompt): RenderedPrompt {
    const systemParts: string[] = [];
    const warnings: LanguageModelV2CallWarning[] = [];

    const conv = prompt.filter(m => m.role !== 'system');
    for (const m of prompt) {
        if (m.role === 'system' && m.content) systemParts.push(m.content);
    }
    const multiTurn = conv.length > 1;

    const blocks: ContentBlock[] = [];
    let textAccum = '';
    const pushText = (s: string) => {
        textAccum += s;
    };
    const flushText = () => {
        if (textAccum) {
            blocks.push({ type: 'text', text: textAccum });
            textAccum = '';
        }
    };

    let firstTurn = true;
    for (const msg of conv) {
        const label = msg.role === 'assistant' ? 'Assistant' : 'Human';
        if (multiTurn) {
            if (!firstTurn) pushText('\n\n');
            pushText(`${label}: `);
        }
        firstTurn = false;

        if (msg.role === 'tool') {
            const text = msg.content
                .map(p => {
                    const output = p.output as { type?: string; value?: unknown } | undefined;
                    const value = output && 'value' in output ? output.value : output;
                    return typeof value === 'string' ? value : JSON.stringify(value);
                })
                .join('\n');
            pushText(`[tool result] ${text}`);
            continue;
        }

        for (const part of msg.content) {
            if (part.type === 'text' && typeof part.text === 'string') {
                pushText(part.text);
            } else if (part.type === 'reasoning' && typeof part.text === 'string') {
                pushText(part.text);
            } else if (part.type === 'file') {
                const block = fileToBlock(part, warnings);
                if (block) {
                    flushText();
                    blocks.push(block);
                }
            }
            // assistant tool-call parts carry no user-visible content for a chat model — skip
        }
    }
    flushText();

    if (blocks.length === 0) blocks.push({ type: 'text', text: '' });

    return { system: systemParts.join('\n\n'), content: blocks, warnings };
}

function mapFinishReason(stopReason: string | null | undefined, subtype?: string): LanguageModelV2FinishReason {
    if (subtype && subtype.startsWith('error')) {
        return subtype.includes('max_turns') ? 'length' : 'error';
    }
    switch (stopReason) {
        case 'end_turn':
        case 'stop_sequence':
            return 'stop';
        case 'max_tokens':
            return 'length';
        case 'tool_use':
            return 'tool-calls';
        case 'refusal':
            return 'content-filter';
        default:
            return 'stop';
    }
}

interface ClaudeUsage {
    input_tokens?: number;
    output_tokens?: number;
    cache_read_input_tokens?: number;
    cache_creation_input_tokens?: number;
}

function mapUsage(u: ClaudeUsage | undefined): LanguageModelV2Usage {
    const input = u?.input_tokens ?? 0;
    const output = u?.output_tokens ?? 0;
    const cached = u?.cache_read_input_tokens;
    return {
        inputTokens: input,
        outputTokens: output,
        totalTokens: input + output,
        cachedInputTokens: cached,
    };
}

/** Build the CLI argv that fully isolates the run and emits partial-message stream-json. */
function buildArgs(modelId: string, system: string): string[] {
    const args = [
        '-p',
        '--output-format',
        'stream-json',
        '--input-format',
        'stream-json',
        '--include-partial-messages',
        '--verbose',
        '--model',
        modelId,
        // pure chat: disable all of the CLI's agentic tools
        '--tools',
        '',
        // isolation: no MCP, no user/project settings or hooks, no per-machine prompt sections
        '--strict-mcp-config',
        '--mcp-config',
        '{"mcpServers":{}}',
        '--setting-sources',
        '',
        '--exclude-dynamic-system-prompt-sections',
        // Always replace the default Claude Code persona with our own (or a minimal default).
        '--system-prompt',
        system || DEFAULT_SYSTEM_PROMPT,
    ];
    return args;
}

interface ClaudeEvent {
    type: string;
    subtype?: string;
    // result event
    result?: string;
    is_error?: boolean;
    stop_reason?: string | null;
    usage?: ClaudeUsage;
    total_cost_usd?: number;
    // stream_event
    event?: {
        type: string;
        index?: number;
        content_block?: { type?: string };
        delta?: { type?: string; text?: string; thinking?: string; stop_reason?: string | null };
        usage?: ClaudeUsage;
        message?: { stop_reason?: string | null };
    };
    // assistant fallback
    message?: { content?: Array<{ type?: string; text?: string }>; stop_reason?: string | null; usage?: ClaudeUsage };
}

/**
 * Spawn `claude` and translate its stream-json output into AI SDK stream parts.
 * Shared by doStream (live) and doGenerate (buffered).
 */
function runClaude(modelId: string, options: LanguageModelV2CallOptions): ReadableStream<LanguageModelV2StreamPart> {
    const { system, content, warnings } = renderPrompt(options.prompt);

    if (options.tools && options.tools.length > 0) {
        warnings.push({
            type: 'other',
            message: `Claude Subscription (CLI) runs as a pure chat model; ${options.tools.length} tool definition(s) from the caller are ignored.`,
        });
    }

    return new ReadableStream<LanguageModelV2StreamPart>({
        start(controller) {
            const claudePath = findClaudeBinary();
            if (!claudePath) {
                controller.enqueue({ type: 'stream-start', warnings });
                controller.enqueue({
                    type: 'error',
                    error: new Error('The `claude` CLI was not found. Install Claude Code and log in (run `claude`) to use the Claude Subscription provider.'),
                });
                controller.close();
                return;
            }

            const tmpCwd = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-claude-'));
            const child = spawn(claudePath, buildArgs(modelId, system), {
                cwd: tmpCwd,
                env: buildEnv(),
                stdio: ['pipe', 'pipe', 'pipe'],
            });

            let stdoutBuf = '';
            let stderrTail = '';
            let finished = false; // a `result` or error already terminated the stream
            let textOpen = false;
            let reasoningOpen = false;
            const textId = 'txt-0';
            const reasoningId = 'reason-0';
            let emittedText = '';
            let finalUsage: LanguageModelV2Usage | undefined;
            let finalStop: string | null | undefined;

            const cleanup = () => {
                try {
                    fs.rmSync(tmpCwd, { recursive: true, force: true });
                } catch {
                    /* ignore */
                }
            };

            const onAbort = () => {
                try {
                    child.kill('SIGTERM');
                } catch {
                    /* ignore */
                }
            };
            if (options.abortSignal) {
                if (options.abortSignal.aborted) onAbort();
                else options.abortSignal.addEventListener('abort', onAbort, { once: true });
            }

            controller.enqueue({ type: 'stream-start', warnings });

            const ensureTextClosed = () => {
                if (reasoningOpen) {
                    controller.enqueue({ type: 'reasoning-end', id: reasoningId });
                    reasoningOpen = false;
                }
                if (textOpen) {
                    controller.enqueue({ type: 'text-end', id: textId });
                    textOpen = false;
                }
            };

            const openText = () => {
                if (reasoningOpen) {
                    controller.enqueue({ type: 'reasoning-end', id: reasoningId });
                    reasoningOpen = false;
                }
                if (!textOpen) {
                    controller.enqueue({ type: 'text-start', id: textId });
                    textOpen = true;
                }
            };

            const openReasoning = () => {
                if (!reasoningOpen) {
                    controller.enqueue({ type: 'reasoning-start', id: reasoningId });
                    reasoningOpen = true;
                }
            };

            const finishWith = (reason: LanguageModelV2FinishReason, usage: LanguageModelV2Usage) => {
                if (finished) return;
                finished = true;
                ensureTextClosed();
                controller.enqueue({ type: 'finish', finishReason: reason, usage });
                controller.close();
            };

            const handleEvent = (evt: ClaudeEvent) => {
                if (finished) return;
                switch (evt.type) {
                    case 'stream_event': {
                        const e = evt.event;
                        if (!e) return;
                        if (e.type === 'content_block_delta') {
                            const d = e.delta;
                            if (d?.type === 'text_delta' && d.text) {
                                openText();
                                emittedText += d.text;
                                controller.enqueue({ type: 'text-delta', id: textId, delta: d.text });
                            } else if (d?.type === 'thinking_delta' && d.thinking) {
                                openReasoning();
                                controller.enqueue({ type: 'reasoning-delta', id: reasoningId, delta: d.thinking });
                            }
                        } else if (e.type === 'message_delta') {
                            if (e.delta?.stop_reason) finalStop = e.delta.stop_reason;
                            if (e.usage) finalUsage = mapUsage(e.usage);
                        }
                        return;
                    }
                    case 'assistant': {
                        // Fallback path if partial streaming produced no text deltas.
                        if (!emittedText && evt.message?.content) {
                            const text = evt.message.content
                                .filter(c => c.type === 'text' && c.text)
                                .map(c => c.text as string)
                                .join('');
                            if (text) {
                                openText();
                                emittedText += text;
                                controller.enqueue({ type: 'text-delta', id: textId, delta: text });
                            }
                        }
                        return;
                    }
                    case 'result': {
                        if (evt.is_error) {
                            if (!emittedText && typeof evt.result === 'string' && evt.result) {
                                openText();
                                controller.enqueue({ type: 'text-delta', id: textId, delta: evt.result });
                            }
                        } else if (!emittedText && typeof evt.result === 'string' && evt.result) {
                            openText();
                            controller.enqueue({ type: 'text-delta', id: textId, delta: evt.result });
                        }
                        const usage = mapUsage(evt.usage) ?? finalUsage;
                        finishWith(mapFinishReason(evt.stop_reason ?? finalStop, evt.subtype), usage);
                        return;
                    }
                    default:
                        // system/init, status, rate_limit_event, user echo — ignore
                        return;
                }
            };

            const processLine = (line: string) => {
                const trimmed = line.replace(/\r$/, '').trim();
                if (!trimmed) return;
                let evt: ClaudeEvent;
                try {
                    evt = JSON.parse(trimmed) as ClaudeEvent;
                } catch {
                    return; // non-JSON noise
                }
                handleEvent(evt);
            };

            child.stdout.on('data', (chunk: Buffer) => {
                stdoutBuf += chunk.toString('utf8');
                const lines = stdoutBuf.split('\n');
                stdoutBuf = lines.pop() || '';
                for (const line of lines) processLine(line);
            });

            child.stderr.on('data', (chunk: Buffer) => {
                stderrTail = (stderrTail + chunk.toString('utf8')).slice(-2000);
            });

            child.on('error', err => {
                if (finished) return;
                finished = true;
                ensureTextClosed();
                controller.enqueue({ type: 'error', error: err });
                controller.close();
                cleanup();
            });

            child.on('close', code => {
                if (stdoutBuf.trim()) processLine(stdoutBuf);
                if (!finished) {
                    if (code === 0 || emittedText) {
                        finishWith(mapFinishReason(finalStop), finalUsage ?? mapUsage(undefined));
                    } else {
                        finished = true;
                        ensureTextClosed();
                        controller.enqueue({
                            type: 'error',
                            error: new Error(`claude CLI exited with code ${code}.${stderrTail ? ` ${stderrTail.trim()}` : ''}`),
                        });
                        controller.close();
                    }
                }
                if (options.abortSignal) options.abortSignal.removeEventListener('abort', onAbort);
                cleanup();
            });

            // Feed the single rendered user message, then close stdin.
            const inputLine = JSON.stringify({ type: 'user', message: { role: 'user', content } }) + '\n';
            child.stdin.write(inputLine);
            child.stdin.end();
        },
    });
}

/**
 * Create an AI SDK LanguageModelV2 backed by the local `claude` CLI.
 * Returned by getAIModel()'s `claude-subscription` case; downstream
 * streamText/generateText consume it unchanged.
 */
export function createClaudeCliModel(modelId: string): LanguageModelV2 {
    return {
        specificationVersion: 'v2',
        provider: PROVIDER,
        modelId,
        supportedUrls: {},

        async doStream(options: LanguageModelV2CallOptions) {
            return { stream: runClaude(modelId, options) };
        },

        async doGenerate(options: LanguageModelV2CallOptions) {
            const stream = runClaude(modelId, options);
            const reader = stream.getReader();

            let text = '';
            let reasoning = '';
            const warnings: LanguageModelV2CallWarning[] = [];
            let finishReason: LanguageModelV2FinishReason = 'stop';
            let usage: LanguageModelV2Usage = mapUsage(undefined);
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
                    case 'reasoning-delta':
                        reasoning += value.delta;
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

            const content: LanguageModelV2Content[] = [];
            if (reasoning) content.push({ type: 'reasoning', text: reasoning });
            content.push({ type: 'text', text });

            return { content, finishReason, usage, warnings };
        },
    };
}
