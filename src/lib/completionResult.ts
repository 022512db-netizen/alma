import type { DynamicToolUIPart, ToolUIPart } from 'ai';

/**
 * Whether a tool name is AttemptCompletion. Gemini sometimes calls it with a
 * namespace ("default_api:AttemptCompletion"); without this the final answer
 * folded into a collapsed tool row (Discord #bug-report: SSNQ).
 */
export function isAttemptCompletionToolName(name: unknown): boolean {
    if (typeof name !== 'string') return false;
    return name === 'AttemptCompletion' || /[:.]AttemptCompletion$/.test(name);
}

/**
 * Extract the final answer an AttemptCompletion tool call carries: the
 * `result` argument it was called with, falling back to its output.
 */
export function getCompletionResult(part: ToolUIPart | DynamicToolUIPart): string | null {
    const input = 'input' in part ? part.input : undefined;
    if (typeof input === 'object' && input !== null) {
        const inputObj = input as Record<string, unknown>;
        if (typeof inputObj.result === 'string' && inputObj.result) {
            return inputObj.result;
        }
    }

    const output = 'output' in part ? part.output : undefined;
    if (typeof output === 'object' && output !== null) {
        const outputObj = output as Record<string, unknown>;
        if (typeof outputObj.result === 'string' && outputObj.result) {
            return outputObj.result;
        }
    }

    return null;
}

/**
 * The answer text of an AttemptCompletion part, or null for any other part.
 * A turn that ends through AttemptCompletion has no plain text part, so
 * copy / read-aloud / reference must read the answer from here.
 */
export function getCompletionPartText(part: unknown): string | null {
    if (typeof part !== 'object' || part === null) return null;
    const p = part as { type?: unknown; toolName?: unknown };
    const name =
        p.type === 'dynamic-tool'
            ? typeof p.toolName === 'object' && p.toolName !== null
                ? (p.toolName as { name?: unknown }).name
                : p.toolName
            : typeof p.type === 'string' && p.type.startsWith('tool-')
              ? p.type.slice(5)
              : undefined;
    if (!isAttemptCompletionToolName(name)) return null;
    return getCompletionResult(part as ToolUIPart | DynamicToolUIPart);
}
