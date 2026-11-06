/**
 * Bounds the history Alma hands an ACP agent on each turn.
 *
 * acp-ai-provider sends an ACP agent only the latest user message while its
 * session is live, but when the session is fresh (Alma restarted, the agent
 * process was recreated after a cwd / env / tool change, or it crashed) it
 * flattens the WHOLE Alma thread — system prompt, every reply, every tool
 * result JSON-stringified — into a single user prompt. On a long thread that
 * one prompt is bigger than the model's window: the request fails with
 * "Prompt is too long", Claude Code starts its reactive compaction, finds a
 * single message group it cannot split, and gives up with `too_few_groups`.
 * The giant message stays in the agent's transcript, so every later turn and
 * every automatic compaction fails the same way (Discord: ferock,
 * "Compacting failed: too_few_groupsPrompt is too long").
 *
 * The replay is therefore kept within a token budget: the latest user message
 * is never touched (a live session sends only that one), oversized parts of
 * older messages are clipped, and if that is still too much the oldest turns
 * are left out, cut at a user-message boundary so tool calls keep their
 * results.
 */

import type { ModelMessage } from 'ai';
import { estimateTokensFromText } from './token-counter';

/** Share of the model's context window the replayed history may take. */
export const ACP_REPLAY_WINDOW_SHARE = 0.5;
/** Window assumed when the model's is unknown (Claude Code's default). */
export const ACP_REPLAY_DEFAULT_WINDOW = 200_000;
/** Characters an older text / tool part keeps once the replay is over budget. */
export const ACP_REPLAY_PART_CHAR_CAP = 8_000;

export interface AcpReplayBudget {
    /** Token budget for the whole replay (messages only). */
    maxTokens: number;
    /** Character cap for one part of an older message once clipping starts. */
    partCharCap?: number;
}

export interface AcpReplayResult {
    messages: ModelMessage[];
    /** Messages left out from the front of the history. */
    omittedMessages: number;
    /** Older parts that were shortened or replaced by a placeholder. */
    clippedParts: number;
}

/** The replay budget for a model with this context window (undefined = unknown). */
export function acpReplayBudgetTokens(contextWindow: number | undefined): number {
    const window = contextWindow && contextWindow > 0 ? contextWindow : ACP_REPLAY_DEFAULT_WINDOW;
    return Math.floor(window * ACP_REPLAY_WINDOW_SHARE);
}

type AnyPart = { type?: string; [key: string]: unknown };

function messageTokens(message: ModelMessage): number {
    const content = message.content as unknown;
    if (typeof content === 'string') return estimateTokensFromText(content) + 4;
    return estimateTokensFromText(JSON.stringify(content) ?? '') + 4;
}

function clipText(text: string, cap: number): string {
    if (text.length <= cap) return text;
    const head = Math.floor(cap * 0.7);
    const tail = cap - head;
    return `${text.slice(0, head)}\n…[${text.length - cap} characters left out]…\n${text.slice(text.length - tail)}`;
}

/** The part shortened to `cap`, or the same part when it already fits. */
function clipPart(part: AnyPart, cap: number, role: ModelMessage['role']): AnyPart {
    switch (part.type) {
        case 'text':
        case 'reasoning': {
            const text = typeof part.text === 'string' ? part.text : '';
            return text.length > cap ? { ...part, text: clipText(text, cap) } : part;
        }
        case 'tool-call': {
            const input = JSON.stringify(part.input ?? null) ?? 'null';
            return input.length > cap ? { ...part, input: { truncated: clipText(input, cap) } } : part;
        }
        case 'tool-result': {
            const output = JSON.stringify(part.output ?? null) ?? 'null';
            return output.length > cap ? { ...part, output: { type: 'text', value: clipText(output, cap) } } : part;
        }
        case 'file':
        case 'image': {
            // Tool messages only carry tool results; a file elsewhere becomes a note.
            if (role === 'tool') return part;
            const mediaType = typeof part.mediaType === 'string' ? part.mediaType : typeof part.mimeType === 'string' ? part.mimeType : 'file';
            return { type: 'text', text: `[${mediaType} attachment left out of this replay]` };
        }
        default:
            return part;
    }
}

function clipMessage(message: ModelMessage, cap: number): { message: ModelMessage; clipped: number } {
    const content = message.content as unknown;
    if (typeof content === 'string') {
        if (content.length <= cap) return { message, clipped: 0 };
        return { message: { ...message, content: clipText(content, cap) } as ModelMessage, clipped: 1 };
    }
    if (!Array.isArray(content)) return { message, clipped: 0 };
    let clipped = 0;
    const next = (content as AnyPart[]).map(part => {
        if (!part || typeof part !== 'object') return part;
        const out = clipPart(part, cap, message.role);
        if (out !== part) clipped++;
        return out;
    });
    return clipped > 0 ? { message: { ...message, content: next } as ModelMessage, clipped } : { message, clipped: 0 };
}

/**
 * The history to hand an ACP agent, within `budget.maxTokens`. Returns the
 * input array itself when it already fits.
 */
export function boundAcpReplayMessages(messages: ModelMessage[], budget: AcpReplayBudget): AcpReplayResult {
    const unchanged: AcpReplayResult = { messages, omittedMessages: 0, clippedParts: 0 };
    const lastUser = messages.findLastIndex(m => m.role === 'user');
    if (lastUser < 0) return unchanged;

    const total = messages.reduce((sum, m) => sum + messageTokens(m), 0);
    if (total <= budget.maxTokens) return unchanged;

    const cap = budget.partCharCap ?? ACP_REPLAY_PART_CHAR_CAP;
    let clippedParts = 0;
    const clipped = messages.map((message, index) => {
        // The latest user message is the one a live session sends on its own: keep it whole.
        if (index === lastUser) return message;
        const out = clipMessage(message, cap);
        clippedParts += out.clipped;
        return out.message;
    });
    const sizes = clipped.map(messageTokens);
    const clippedTotal = sizes.reduce((sum, n) => sum + n, 0);
    if (clippedTotal <= budget.maxTokens) return { messages: clipped, omittedMessages: 0, clippedParts };

    // Still too big: leave out the oldest turns. Leading system messages and
    // everything from the latest user message on always stay.
    let leadingSystem = 0;
    while (leadingSystem < lastUser && clipped[leadingSystem].role === 'system') leadingSystem++;
    const fixed = sizes.slice(0, leadingSystem).reduce((s, n) => s + n, 0) + sizes.slice(lastUser).reduce((s, n) => s + n, 0);
    const note = (count: number): ModelMessage => ({
        role: 'user',
        content: `[The ${count} earliest messages of this conversation were left out to fit the context window.]`,
    });
    const remaining = budget.maxTokens - fixed - messageTokens(note(messages.length));

    // The earliest user message whose suffix (up to the latest user message) fits.
    let start = lastUser;
    let used = 0;
    for (let i = lastUser - 1; i >= leadingSystem; i--) {
        used += sizes[i];
        if (used > remaining) break;
        if (clipped[i].role === 'user') start = i;
    }
    const omittedMessages = start - leadingSystem;
    if (omittedMessages === 0) return { messages: clipped, omittedMessages: 0, clippedParts };
    return {
        messages: [...clipped.slice(0, leadingSystem), note(omittedMessages), ...clipped.slice(start)],
        omittedMessages,
        clippedParts,
    };
}
