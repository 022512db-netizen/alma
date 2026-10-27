/**
 * Which threads startup recovery resumes.
 *
 * Recovery used to resume a thread only when its newest assistant message had
 * a tool call cut off by the restart. A turn killed anywhere else — while the
 * model was streaming text, or between steps after every tool call had already
 * finished (the common case for a long agentic task) — left nothing
 * "interrupted" behind, so after an update the user had to tell each thread to
 * continue by hand (Discord #bug-report: 8ugMak1r). A thread still flagged
 * isGenerating at startup was mid-turn when the app died, whatever its newest
 * message looks like, so that flag alone is enough to resume it.
 */

/** Interrupted tool calls only count when the thread was touched this recently. */
export const INTERRUPTED_TOOL_WINDOW_MS = 30 * 60 * 1000;
/** A thread left generating resumes within this window; older ones only get the flag cleared. */
export const STUCK_GENERATION_WINDOW_MS = 2 * 60 * 60 * 1000;

type Part = Record<string, unknown>;

export function hasInterruptedToolCall(parts: Part[] | undefined): boolean {
    return (parts ?? []).some(
        p =>
            typeof p.type === 'string' &&
            (p.type.startsWith('tool-') || p.type === 'dynamic-tool') &&
            (p.state === 'input-available' || p.state === 'input-streaming' || (p.state === 'output-error' && p.errorText === 'Interrupted (app restarted)'))
    );
}

export function shouldResumeAfterRestart(args: {
    wasGenerating: boolean;
    updatedAtMs: number;
    nowMs: number;
    lastMessage: { role?: string; parts?: Part[] } | null | undefined;
}): boolean {
    const { wasGenerating, updatedAtMs, nowMs, lastMessage } = args;
    if (!lastMessage) return false;
    const age = nowMs - updatedAtMs;
    if (wasGenerating && age <= STUCK_GENERATION_WINDOW_MS && (lastMessage.role === 'assistant' || lastMessage.role === 'user')) return true;
    if (age > INTERRUPTED_TOOL_WINDOW_MS) return false;
    return lastMessage.role === 'assistant' && hasInterruptedToolCall(lastMessage.parts);
}
