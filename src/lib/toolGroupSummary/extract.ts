import { getToolDescriptor } from './toolRegistry';
import type { NormalizedToolCall, SummaryStatus, ToolAtom } from './types';

const MAX_OBJECT_LEN_ZH = 16;
const MAX_OBJECT_LEN_EN_WORDS = 6;

// AI SDK v5 tool part states.
const RUNNING_STATES = new Set(['input-streaming', 'input-available']);
const WAITING_STATES = new Set(['approval-requested']);
const CANCELLED_STATES = new Set(['output-denied']);

/** Contains CJK characters (compress by char-count instead of word-count). */
function hasCJK(text: string): boolean {
    return /[一-鿿぀-ヿ]/.test(text);
}

/** Path -> basename. */
function compressPath(value: string): string {
    const cleaned = value.replace(/[\\/]+$/, '');
    const parts = cleaned.split(/[\\/]/);
    return parts[parts.length - 1] || cleaned;
}

/** URL -> host. */
function compressUrl(value: string): string {
    const match = value.match(/^[a-zA-Z][a-zA-Z0-9+.-]*:\/\/([^/?#]+)/);
    if (match) return match[1];
    const domainMatch = value.match(/^([\w.-]+\.[a-zA-Z]{2,})(?:[/?#]|$)/);
    return domainMatch ? domainMatch[1] : value;
}

/** Truncate long text (by char for CJK, by word for latin). */
export function truncateObject(value: string): string {
    const text = value.trim();
    if (hasCJK(text)) return text.length > MAX_OBJECT_LEN_ZH ? `${text.slice(0, MAX_OBJECT_LEN_ZH)}…` : text;
    const words = text.split(/\s+/);
    return words.length > MAX_OBJECT_LEN_EN_WORDS ? `${words.slice(0, MAX_OBJECT_LEN_EN_WORDS).join(' ')}…` : text;
}

/** Compress a display object: path->basename, url->host, else truncate. */
export function compressObject(raw: unknown): string | undefined {
    if (raw == null) return undefined;
    let value = typeof raw === 'string' ? raw : String(raw);
    value = value.trim();
    if (!value) return undefined;
    if (/^[a-zA-Z][a-zA-Z0-9+.-]*:\/\//.test(value)) value = compressUrl(value);
    else if (/[\\/]/.test(value) && !/\s/.test(value)) value = compressPath(value);
    return truncateObject(value);
}

/** Pull the first non-empty value from `input` across the descriptor's fields. */
function extractRawObject(input: unknown, fields: string[]): unknown {
    if (!input || typeof input !== 'object') return undefined;
    const rec = input as Record<string, unknown>;
    for (const field of fields) {
        const v = rec[field];
        if (v != null && String(v).trim() !== '') return v;
    }
    return undefined;
}

/**
 * Resolve a single tool's status. Deliberately no "failed": failed tools count
 * as done so one failure doesn't drag the whole group summary to "task failed".
 */
function resolveStatus(state: string | undefined, category: string, isStreaming: boolean): SummaryStatus {
    const s = typeof state === 'string' ? state : '';
    if (WAITING_STATES.has(s) || category === 'user_question' || category === 'plan_exit') {
        // For question/plan-exit tools an unsettled state means "awaiting user".
        if (WAITING_STATES.has(s)) return 'waiting';
        if (category === 'user_question' && (s === '' || RUNNING_STATES.has(s))) return 'waiting';
        if (category === 'plan_exit' && RUNNING_STATES.has(s)) return 'waiting';
    }
    if (CANCELLED_STATES.has(s)) return 'cancelled';
    if (RUNNING_STATES.has(s)) return isStreaming ? 'running' : 'success';
    return 'success';
}

/** Reduce a normalized tool call to a summariser atom. */
export function extractAtom(tool: NormalizedToolCall, isStreaming: boolean): ToolAtom {
    const desc = getToolDescriptor(tool.name);
    let object: string | undefined;
    // Command objects (full shell lines) are noisy — omit, like the original.
    if (desc.category !== 'command' && desc.objectFields.length > 0) {
        object = compressObject(extractRawObject(tool.input, desc.objectFields));
    }
    return {
        toolName: desc.canonical,
        category: desc.category,
        group: desc.group,
        actionKey: desc.actionKey,
        object,
        noObjectKey: desc.noObjectKey,
        status: resolveStatus(tool.state, desc.category, isStreaming),
    };
}
