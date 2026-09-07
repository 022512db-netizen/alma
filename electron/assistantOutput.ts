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
