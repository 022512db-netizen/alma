/**
 * The two hooks that rewrite a chat turn's request: chat.system.transform
 * (its system prompt) and chat.params.transform (its sampling parameters and
 * output limit). Both were declared, documented and offered in Settings →
 * Hooks, and nothing ever called them (Discord: xinmm, postmortem 485).
 *
 * Several handlers run one after another, and each sees what the one before
 * it left: `input` reads the current value, so two plugins that each append
 * a line both get theirs in. A handler that throws or answers something of
 * the wrong type changes nothing; the turn goes on with what it had.
 */
import { pluginHooks, type ChatParamsTransformInput, type ChatParamsTransformOutput, type ChatSystemTransformOutput } from './hooks';

export type TurnParams = ChatParamsTransformInput['params'];

const isPrompt = (v: unknown): v is string => typeof v === 'string' && v.trim() !== '';

/** The system prompt after every chat.system.transform handler. */
export async function transformSystemPrompt(turn: { threadId: string; model: string; providerId?: string }, systemPrompt: string): Promise<string> {
    if (pluginHooks.getHooks('chat.system.transform').length === 0) return systemPrompt;
    let current = systemPrompt;
    const output: ChatSystemTransformOutput = {
        get systemPrompt() {
            return current;
        },
        set systemPrompt(v: string | undefined) {
            if (isPrompt(v)) current = v;
        },
    };
    const input = {
        ...turn,
        get systemPrompt() {
            return current;
        },
    };
    await pluginHooks.trigger('chat.system.transform', input, output);
    return current;
}

/** Whether a handler wants a turn's parameters (what they are is only worked out then). */
export const wantsTurnParams = (): boolean => pluginHooks.getHooks('chat.params.transform').length > 0;

const LIMITS: Record<keyof TurnParams, (v: number) => boolean> = {
    temperature: v => v >= 0,
    topP: v => v >= 0 && v <= 1,
    topK: v => Number.isInteger(v) && v >= 1,
    maxTokens: v => Number.isInteger(v) && v >= 1,
};

/** What of `v` can be sent, over `was`; a key left out keeps its value. */
function mergeParams(was: TurnParams, v: unknown): TurnParams {
    if (!v || typeof v !== 'object') return was;
    const next = { ...was };
    for (const key of Object.keys(LIMITS) as (keyof TurnParams)[]) {
        const n = (v as Record<string, unknown>)[key];
        if (typeof n === 'number' && Number.isFinite(n) && LIMITS[key](n)) next[key] = n;
    }
    return next;
}

/** The turn's parameters after every chat.params.transform handler. */
export async function transformTurnParams(turn: { threadId: string; model: string; providerId?: string }, params: TurnParams): Promise<TurnParams> {
    if (!wantsTurnParams()) return params;
    let current = { ...params };
    // A handler may answer a new object (output.params = {…}) or write into
    // the one it was given (output.params.temperature = 0.2): each read hands
    // out a copy, and what was written into it is taken up before the next.
    let lent: TurnParams | undefined;
    const settle = () => {
        if (lent) current = mergeParams(current, lent);
        lent = undefined;
        return current;
    };
    const output: ChatParamsTransformOutput = {
        get params() {
            settle();
            lent = { ...current };
            return lent;
        },
        set params(v: TurnParams | undefined) {
            settle();
            current = mergeParams(current, v);
        },
    };
    const input = {
        ...turn,
        get params() {
            return { ...settle() };
        },
    };
    await pluginHooks.trigger('chat.params.transform', input, output);
    return settle();
}
