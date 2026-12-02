/**
 * A gateway that drops the stream in the middle of a tool call's arguments
 * (long Bash commands, big Write contents) leaves the SDK with an open
 * tool-input it never turns into a tool call: the step finishes as 'other'
 * (or 'tool-calls' with zero calls), nothing runs, and the turn used to end
 * silently with a half-written card. Detect that shape from the streamed
 * message so the caller can resume the turn.
 */
type StreamedPart = { type: string; state?: string; toolName?: string; toolCallId?: string };

/** Name of the tool whose input was still streaming when the message ended, else null. */
export function findCutOffToolInput(parts: readonly StreamedPart[] | undefined): string | null {
    if (!parts) return null;
    for (let i = parts.length - 1; i >= 0; i--) {
        const part = parts[i];
        if (part.type === 'step-start') continue;
        const isTool = part.type === 'dynamic-tool' || part.type.startsWith('tool-');
        if (!isTool || part.state !== 'input-streaming') return null;
        return part.type === 'dynamic-tool' ? (part.toolName ?? 'tool') : part.type.slice('tool-'.length);
    }
    return null;
}

/** The id of the tool call findCutOffToolInput names, else null. */
export function findCutOffToolCallId(parts: readonly StreamedPart[] | undefined): string | null {
    if (!parts || !findCutOffToolInput(parts)) return null;
    for (let i = parts.length - 1; i >= 0; i--) {
        if (parts[i].type !== 'step-start') return parts[i].toolCallId ?? null;
    }
    return null;
}
