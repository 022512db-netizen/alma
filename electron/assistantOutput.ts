import type { UIMessage } from 'ai';

function hasNonEmptyString(value: unknown): boolean {
    return typeof value === 'string' && value.trim().length > 0;
}

/**
 * Whether an assistant message contains an actual user-facing answer.
 * Reasoning and ordinary tool traces are deliberately excluded: providers can
 * emit those and then stop without ever returning a reply.
 */
export function hasUserVisibleAssistantOutput(message: Pick<UIMessage, 'parts'> | null | undefined): boolean {
    if (!Array.isArray(message?.parts)) return false;

    return message.parts.some(part => {
        const candidate = part as unknown as Record<string, unknown>;
        const type = candidate.type;

        if ((type === 'text' || type === 'output_text') && hasNonEmptyString(candidate.text)) return true;

        // AttemptCompletion is rendered as the final response rather than as an
        // implementation-detail tool trace.
        if (type === 'tool-AttemptCompletion') {
            const output = candidate.output as Record<string, unknown> | undefined;
            const input = candidate.input as Record<string, unknown> | undefined;
            return hasNonEmptyString(output?.result) || hasNonEmptyString(input?.result);
        }

        // Image/file output is also a real answer even when there is no text.
        if (type === 'file' || type === 'image' || type === 'output_image') {
            return hasNonEmptyString(candidate.url) || hasNonEmptyString(candidate.data) || candidate.image != null;
        }

        return false;
    });
}

/**
 * Whether the turn actually ran tools. A model can do real work through tools
 * and end without a closing text reply; that turn is finished, not empty —
 * discarding and re-running it repeats every tool side effect.
 */
export function hasExecutedToolWork(message: Pick<UIMessage, 'parts'> | null | undefined): boolean {
    if (!Array.isArray(message?.parts)) return false;
    return message.parts.some(part => {
        const candidate = part as unknown as Record<string, unknown>;
        const type = candidate.type;
        const isTool = type === 'dynamic-tool' || (typeof type === 'string' && type.startsWith('tool-'));
        return isTool && (candidate.state === 'output-available' || candidate.state === 'output-error');
    });
}

/**
 * The deliverable text of an assistant message: its text parts, plus the
 * AttemptCompletion result when the model ended the turn through that tool
 * (common for agentic models — the final answer then lives only in the tool
 * input/output, not in any text part).
 */
export function getAssistantResponseText(message: Pick<UIMessage, 'parts'> | null | undefined): string {
    if (!Array.isArray(message?.parts)) return '';
    const texts: string[] = [];
    let completion = '';
    for (const part of message.parts) {
        const candidate = part as unknown as Record<string, unknown>;
        if (candidate.type === 'text' && typeof candidate.text === 'string') {
            texts.push(candidate.text);
        } else if (candidate.type === 'tool-AttemptCompletion') {
            const output = candidate.output as Record<string, unknown> | undefined;
            const input = candidate.input as Record<string, unknown> | undefined;
            const result = hasNonEmptyString(output?.result) ? output?.result : input?.result;
            if (hasNonEmptyString(result)) completion = (result as string).trim();
        }
    }
    const text = texts.join('\n').trim();
    if (!completion || text.includes(completion)) return text;
    return text ? `${text}\n\n${completion}` : completion;
}
