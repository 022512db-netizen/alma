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

/**
 * What the turn finally said: the text after its last tool call (or its
 * AttemptCompletion result). Narration between tool calls ("I'll check the
 * Slack tabs first.") is working out loud, not the message; posting it as
 * part of a reply someone reads makes the reply read like a log.
 * Falls back to the whole text when nothing follows the last tool call.
 */
export function getFinalResponseText(message: Pick<UIMessage, 'parts'> | null | undefined): string {
    if (!Array.isArray(message?.parts)) return '';
    let after: string[] = [];
    for (const part of message.parts) {
        const candidate = part as unknown as Record<string, unknown>;
        const type = candidate.type;
        if (type === 'text' && typeof candidate.text === 'string') after.push(candidate.text);
        else if (type === 'tool-AttemptCompletion') {
            const output = candidate.output as Record<string, unknown> | undefined;
            const input = candidate.input as Record<string, unknown> | undefined;
            const result = hasNonEmptyString(output?.result) ? output?.result : input?.result;
            after = hasNonEmptyString(result) ? [(result as string).trim()] : [];
        } else if (type === 'dynamic-tool' || (typeof type === 'string' && type.startsWith('tool-'))) after = [];
    }
    return after.join('\n').trim() || getAssistantResponseText(message);
}

const ROUTINE_CARD_TOOLS = new Set(['tool-widgetRenderer', 'tool-pieChart', 'tool-barChart']);

/**
 * The cards a turn drew: its finished widgetRenderer, pieChart and barChart
 * calls. A routine's reply carries them into its conversation along with
 * the final text; only the text went, so a cron job that drew a dashboard
 * delivered "done" and the card stayed in the hidden run thread (Discord:
 * ogremagi). The copy keeps what the card is drawn from (input, output)
 * and drops the provider's ids for the call, which belong to the run's own
 * request and would be sent back as references in the next turn there.
 */
export function getRoutineCardParts(message: Pick<UIMessage, 'parts'> | null | undefined): Record<string, unknown>[] {
    if (!Array.isArray(message?.parts)) return [];
    const cards: Record<string, unknown>[] = [];
    for (const part of message.parts) {
        const p = part as unknown as Record<string, unknown>;
        if (!p || typeof p.type !== 'string' || !ROUTINE_CARD_TOOLS.has(p.type)) continue;
        if (p.state !== 'output-available' || !p.input || typeof p.input !== 'object') continue;
        cards.push({ type: p.type, toolCallId: p.toolCallId, state: p.state, input: p.input, output: p.output });
    }
    return cards;
}

/** A routine reply's parts: the run's cards (only those that look like one), then its text if any. */
export function routineReplyParts(text: string, cards: unknown): Record<string, unknown>[] {
    const parts: Record<string, unknown>[] = Array.isArray(cards)
        ? (cards as unknown[]).filter((c): c is Record<string, unknown> => !!c && typeof c === 'object' && ROUTINE_CARD_TOOLS.has((c as { type?: unknown }).type as string))
        : [];
    if (text || parts.length === 0) parts.push({ type: 'text', text });
    return parts;
}

const TOOL_SELECTION_PAYLOAD_KEYS = new Set(['tools', 'mcpTools', 'reasoning']);

/**
 * Whether `text` is nothing but a tool-selection routing payload, e.g.
 * `{"tools": [], "reasoning": "…"}` — the private output format of the
 * pre-turn tool analysis. A main model that echoes that shape back (it sees
 * routing context and examples of it in some setups) has not answered the
 * user; showing the JSON as the reply is the bug users report as "the error
 * message is the router's reasoning". Fenced (```json) payloads count too.
 */
export function isToolSelectionPayloadText(text: string | null | undefined): boolean {
    if (typeof text !== 'string') return false;
    let body = text.trim();
    const fence = body.match(/^```(?:json)?\s*([\s\S]*?)\s*```$/i);
    if (fence) body = fence[1].trim();
    if (!body.startsWith('{') || !body.endsWith('}')) return false;
    let parsed: unknown;
    try {
        parsed = JSON.parse(body);
    } catch {
        return false;
    }
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return false;
    const record = parsed as Record<string, unknown>;
    const keys = Object.keys(record);
    if (!keys.includes('tools') || !keys.every(key => TOOL_SELECTION_PAYLOAD_KEYS.has(key))) return false;
    const isStringArray = (value: unknown) => Array.isArray(value) && value.every(item => typeof item === 'string');
    if (!isStringArray(record.tools)) return false;
    if ('mcpTools' in record && !isStringArray(record.mcpTools)) return false;
    if ('reasoning' in record && typeof record.reasoning !== 'string') return false;
    return true;
}
