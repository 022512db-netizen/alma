/**
 * Block-accurate transcript rendering for `@thread` / `@message` expansion.
 *
 * A single assistant turn is not one piece of prose. It is a sequence of
 * separately-sourced blocks: the model's own reply, a Task tool call, whatever
 * a subagent reported back, another stretch of reply. The old renderer kept
 * only `type === 'text'` parts, joined them with a bare "\n", and put ONE
 * `### assistant` header on the result — so three blocks with three different
 * origins arrived as one undelimited paragraph, and every tool block vanished
 * without leaving so much as a seam where it had been.
 *
 * A reader given that text cannot tell which sentence came from where, and the
 * failure that follows is not hallucination in the usual sense: it is a correct
 * inference over a format that fused the evidence. "FakePaidAdapter is in this
 * phase" (the model's reply) plus "PaidAdapter lives in paid.py" (a subagent's
 * finding) reads as one claim about one file once the boundary is gone.
 *
 * So: one labeled, numbered block per part, tool blocks kept rather than
 * dropped, and a stated rule that a claim may not be assembled across blocks.
 * Leaf module — no service imports, so etests can use it directly.
 */
import type { UIMessage } from 'ai';
import { uiMessageText } from './messageText';

export interface TranscriptBlock {
    /** 1-based position within its message. Stable enough to cite. */
    index: number;
    /** Where this block came from: 'reply', 'tool Read', 'subagent Explore', … */
    label: string;
    /** Rendered content, already clipped. */
    text: string;
}

const MAX_TOOL_INPUT_CHARS = 600;
const MAX_TOOL_OUTPUT_CHARS = 2000;

function clip(text: string, max: number): string {
    const t = text.trim();
    if (t.length <= max) return t;
    return `${t.slice(0, max)}… [${t.length - max} more chars]`;
}

function stringifyPayload(value: unknown): string {
    if (value == null) return '';
    if (typeof value === 'string') return value;
    try {
        return JSON.stringify(value);
    } catch {
        return String(value);
    }
}

/** The subagent's own summary, when a Task result carries one. */
function subagentReport(output: unknown): string {
    if (!output || typeof output !== 'object') return '';
    const rec = output as Record<string, unknown>;
    for (const key of ['result', 'summary', 'text', 'output', 'content']) {
        const v = rec[key];
        if (typeof v === 'string' && v.trim()) return v;
    }
    return '';
}

function toolLabel(part: Record<string, unknown>): string {
    const type = String(part.type ?? '');
    const name = String(part.toolName ?? part.name ?? (type.replace(/^tool-/, '') || 'tool'));
    if (name !== 'Task') return `tool ${name}`;
    // A Task part is a subagent's whole turn folded into one block. Naming the
    // subagent matters more than naming the tool: it is a different author.
    const input = part.input ?? part.args ?? null;
    const agent = input && typeof input === 'object' ? (input as Record<string, unknown>).subagent_type : null;
    const desc = input && typeof input === 'object' ? (input as Record<string, unknown>).description : null;
    const who = typeof agent === 'string' && agent ? agent : 'subagent';
    return typeof desc === 'string' && desc ? `subagent ${who} — ${desc}` : `subagent ${who}`;
}

/**
 * Split one message into its ordered, labeled blocks. Empty blocks are dropped;
 * everything that survives keeps its own origin.
 */
export function messageBlocks(message: UIMessage | null | undefined): TranscriptBlock[] {
    if (!message || !Array.isArray(message.parts)) return [];
    const blocks: TranscriptBlock[] = [];
    for (const raw of message.parts) {
        if (!raw || typeof raw !== 'object') continue;
        const part = raw as Record<string, unknown>;
        const type = String(part.type ?? '');

        if (type === 'text') {
            const text = String(part.text ?? '').trim();
            if (text) blocks.push({ index: blocks.length + 1, label: 'reply', text });
            continue;
        }

        if (type === 'reasoning') {
            // Thinking is the model's scratch work, not a claim it stood behind.
            continue;
        }

        if (type.startsWith('tool-') || type === 'dynamic-tool') {
            const label = toolLabel(part);
            const lines: string[] = [];
            const input = clip(stringifyPayload(part.input ?? part.args ?? part.arguments), MAX_TOOL_INPUT_CHARS);
            if (input) lines.push(`call: ${input}`);
            const report = subagentReport(part.output);
            const output = clip(report || stringifyPayload(part.output ?? part.result), MAX_TOOL_OUTPUT_CHARS);
            if (output) lines.push(`result: ${output}`);
            const err = part.errorText;
            if (typeof err === 'string' && err.trim()) lines.push(`error: ${clip(err, MAX_TOOL_INPUT_CHARS)}`);
            if (lines.length) blocks.push({ index: blocks.length + 1, label, text: lines.join('\n') });
            continue;
        }

        if (type === 'file') {
            const name = String(part.filename ?? part.name ?? part.url ?? '');
            blocks.push({ index: blocks.length + 1, label: 'file', text: name ? `[file: ${name}]` : '[file]' });
        }
    }
    return blocks;
}

/** Render one message's blocks under a single role header. */
export function renderMessage(role: string, createdAt: string, blocks: TranscriptBlock[], transform?: (text: string) => string): string {
    const head = `### ${role} — ${createdAt}`;
    if (!blocks.length) return head;
    const body = blocks.map(b => `[${b.index} · ${b.label}]\n${transform ? transform(b.text) : b.text}`).join('\n\n');
    return `${head}\n${body}`;
}

/**
 * The note that goes above a rendered transcript. Without it the block markers
 * are decoration; with it they are a rule the reader can follow.
 */
export const TRANSCRIPT_BLOCK_NOTE = [
    'Each turn below is split into numbered blocks. A block is one unit of evidence:',
    "a `reply` block is the assistant's own words, a `tool …` block is what a tool was",
    'asked and what it answered, and a `subagent …` block is a DIFFERENT author reporting back.',
    'Blocks are adjacent, not connected — do not combine a subject from one block with a',
    'location, attribute or conclusion from another. Any single claim must be supported by',
    'one block on its own; if it is not, say so rather than joining them.',
].join('\n');

export interface TranscriptMessage {
    message: UIMessage;
    createdAt: string;
}

/** Full transcript: the note, then every message rendered block by block. */
export function renderTranscript(messages: TranscriptMessage[], transform?: (text: string) => string): string {
    const rendered = messages.map(m => renderMessage(String(m.message.role ?? 'unknown'), m.createdAt, messageBlocks(m.message), transform)).filter(Boolean);
    return [TRANSCRIPT_BLOCK_NOTE, ...rendered].join('\n\n');
}

/**
 * Plain text of a message, for excerpts and titles where blocks are noise.
 * Kept here so callers do not reach past this module back to uiMessageText and
 * quietly reintroduce the fused-blocks format for transcripts.
 */
export function messagePlainText(message: UIMessage | null | undefined): string {
    return uiMessageText(message);
}
