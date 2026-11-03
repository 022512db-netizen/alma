import type { ModelMessage, UIMessage } from 'ai';

/**
 * ONE definition of "this assistant message carries something the provider
 * can accept as content".
 *
 * An assistant row can end up holding only a `step-start`, only reasoning, or
 * only blank text: a turn aborted or errored before its first token, a step
 * that produced reasoning and then died, a compaction boundary that sliced a
 * bubble down to its last (empty) step. The blank-text filter in
 * normalizeMessagesForConversion then leaves it with nothing to say, and
 * strict OpenAI-compatible endpoints reject the WHOLE request on every later
 * turn:
 *
 *     400 Invalid assistant message: content or tool_calls must be set
 *
 * so the thread is wedged until the user deletes or regenerates the row.
 * Reasoning alone does not count: chat-completions wires drop it, which is
 * exactly how such a message arrives upstream empty.
 */

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type AnyPart = { type?: unknown; text?: unknown } & Record<string, any>;

function isNonBlankText(value: unknown): boolean {
    return typeof value === 'string' && value.trim().length > 0;
}

/** A UIMessage part that survives conversion as real assistant content (text, file or tool step). */
export function isContentBearingUIPart(part: unknown): boolean {
    if (!part || typeof part !== 'object') return false;
    const { type, text } = part as AnyPart;
    if (typeof type !== 'string') return false;
    if (type === 'text') return isNonBlankText(text);
    if (type === 'file') return true;
    return type === 'dynamic-tool' || type.startsWith('tool-');
}

/** Whether a run of UIMessage parts holds at least one text / file / tool part. */
export function hasAssistantContentParts(parts: readonly unknown[] | undefined | null): boolean {
    return Array.isArray(parts) && parts.some(isContentBearingUIPart);
}

/** An assistant UIMessage that would reach the provider with neither content nor tool calls. */
export function isHollowAssistantUIMessage(message: Pick<UIMessage, 'role' | 'parts'>): boolean {
    return message.role === 'assistant' && !hasAssistantContentParts(message.parts);
}

/** An assistant ModelMessage with neither non-blank text nor any tool / file part (reasoning alone does not count). */
export function isHollowAssistantModelMessage(message: ModelMessage): boolean {
    if (message.role !== 'assistant') return false;
    const content = message.content as unknown;
    if (typeof content === 'string') return !isNonBlankText(content);
    if (!Array.isArray(content)) return true;
    return !content.some(part => {
        if (!part || typeof part !== 'object') return false;
        const { type, text } = part as AnyPart;
        if (type === 'text') return isNonBlankText(text);
        return type !== 'reasoning';
    });
}

/**
 * Drop assistant UIMessages that would go upstream hollow. Run AFTER blank
 * text parts were filtered, right before conversion — so threads that already
 * hold such rows send again without the user deleting or regenerating them.
 * Returns the same array when nothing was dropped.
 */
export function dropHollowAssistantUIMessages<T extends Pick<UIMessage, 'id' | 'role' | 'parts'>>(messages: T[]): T[] {
    const dropped: string[] = [];
    const kept = messages.filter(message => {
        if (!isHollowAssistantUIMessage(message)) return true;
        dropped.push(String(message.id));
        return false;
    });
    if (dropped.length === 0) return messages;
    console.warn(`[assistantContent] dropped ${dropped.length} hollow assistant message(s) (no text or tool part): ${dropped.join(', ')}`);
    return kept;
}

/**
 * ModelMessage-side twin of dropHollowAssistantUIMessages, for prompts that are
 * assembled from response messages (auto-continue, steering, completion
 * retries) and so never pass through the UIMessage normalizer.
 * Returns the same array when nothing was dropped.
 */
export function dropHollowAssistantModelMessages(messages: ModelMessage[]): ModelMessage[] {
    let dropped = 0;
    const kept = messages.filter(message => {
        if (!isHollowAssistantModelMessage(message)) return true;
        dropped++;
        return false;
    });
    if (dropped === 0) return messages;
    console.warn(`[assistantContent] dropped ${dropped} hollow assistant model message(s) (no text or tool call)`);
    return kept;
}
