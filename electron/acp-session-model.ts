/**
 * Apply the model picked in Alma's UI to a live ACP agent session.
 *
 * ACP has two ways to switch a session's model:
 *   - the legacy, unstable `session/set_model` (advertised via `models.availableModels`
 *     in the session/new response) — what `@mcpc-tech/acp-ai-provider`'s `setModel()` wraps;
 *   - a `session/set_config_option` select whose category is "model" (advertised via
 *     `configOptions` in the session/new response).
 *
 * Current Claude Code adapters (acp-extension-claude, Zed's claude-agent-acp) only implement
 * the config-option path: they no longer return `models` and no longer register a
 * `session/set_model` handler. Calling the provider's `setModel()` against them fails with
 * "Method not found", so the model picker silently did nothing and every prompt ran the
 * agent's default model. Worse, a model id handed to `languageModel(id)` is replayed through
 * `session/set_model` whenever the provider opens a new session (lazy reconnect, or the fresh
 * session it opens when client-side MCP tools are first attached), which then fails.
 *
 * So: prefer the advertised model config option, fall back to `session/set_model` only for
 * agents that still advertise the legacy `models` block, and re-apply the pinned model each
 * time the provider opens a new session.
 */

interface AcpSelectValue {
    value?: unknown;
    options?: Array<{ value?: unknown }>;
}

export interface AcpConfigOption {
    id?: unknown;
    category?: unknown;
    type?: unknown;
    currentValue?: unknown;
    options?: AcpSelectValue[];
}

export interface AcpSessionResponseLike {
    sessionId?: string;
    models?: { currentModelId?: string; availableModels?: Array<{ modelId?: string }> } | null;
    configOptions?: AcpConfigOption[] | null;
}

/** The parts of `ACPLanguageModel` (acp-ai-provider) this module relies on. */
export interface AcpLanguageModelLike {
    sessionId?: string | null;
    sessionResponse?: AcpSessionResponseLike | null;
    currentModelId?: string | null;
    connection?: {
        setSessionConfigOption?: (params: { sessionId: string; configId: string; value: string }) => Promise<unknown>;
    } | null;
    setModel?: (modelId: string) => Promise<void>;
    startSession?: (...args: unknown[]) => Promise<void>;
}

export type AcpModelApplyMethod = 'config_option' | 'set_model' | 'skipped';

/** The agent's model selector config option (category "model", or id "model"), if advertised. */
export function findModelConfigOption(sessionResponse: AcpSessionResponseLike | null | undefined): AcpConfigOption | undefined {
    const options = sessionResponse?.configOptions;
    if (!Array.isArray(options)) return undefined;
    const isSelect = (o: AcpConfigOption) => o && typeof o.id === 'string' && (o.type === undefined || o.type === 'select');
    return options.find(o => isSelect(o) && o.category === 'model') ?? options.find(o => isSelect(o) && o.id === 'model');
}

function optionValues(option: AcpConfigOption): string[] {
    return (option.options ?? [])
        .flatMap(o => (Array.isArray(o?.options) ? o.options : [o]))
        .map(o => o?.value)
        .filter((v): v is string => typeof v === 'string');
}

/** True when the session switches models via `session/set_config_option` rather than `session/set_model`. */
export function usesModelConfigOption(model: AcpLanguageModelLike): boolean {
    return findModelConfigOption(model.sessionResponse) !== undefined;
}

/** The model the agent reports as current for this session, if known. */
export function getAcpCurrentModel(model: AcpLanguageModelLike): string | undefined {
    const option = findModelConfigOption(model.sessionResponse);
    if (option && typeof option.currentValue === 'string') return option.currentValue;
    return model.sessionResponse?.models?.currentModelId ?? model.currentModelId ?? undefined;
}

/**
 * Push `modelId` to the agent's live session. Throws when the agent rejects it.
 * "default" means "let the agent choose": it is only sent when the agent lists a
 * "default" option of its own (Claude Code does), otherwise nothing is sent.
 */
export async function applyAcpSessionModel(model: AcpLanguageModelLike, modelId: string): Promise<AcpModelApplyMethod> {
    const option = findModelConfigOption(model.sessionResponse);
    if (option) {
        if (modelId === 'default' && !optionValues(option).includes('default')) return 'skipped';
        const connection = model.connection;
        const sessionId = model.sessionId;
        if (!connection || typeof connection.setSessionConfigOption !== 'function' || !sessionId) {
            throw new Error('ACP session/set_config_option unavailable: no live session connection');
        }
        const configId = option.id as string;
        const result = (await connection.setSessionConfigOption({ sessionId, configId, value: modelId })) as
            | { configOptions?: AcpConfigOption[] }
            | null
            | undefined;
        // Keep the cached session response in step with the agent, so later lookups
        // (current model, the option's id) see what the agent actually runs.
        if (model.sessionResponse) {
            if (Array.isArray(result?.configOptions)) {
                model.sessionResponse.configOptions = result.configOptions;
            } else {
                option.currentValue = modelId;
            }
        }
        model.currentModelId = getAcpCurrentModel(model) ?? modelId;
        return 'config_option';
    }

    const legacyModels = model.sessionResponse?.models?.availableModels;
    if (modelId === 'default' && !legacyModels?.some(m => m?.modelId === 'default')) return 'skipped';
    if (typeof model.setModel !== 'function') throw new Error('ACP language model has no setModel()');
    await model.setModel(modelId);
    return 'set_model';
}

interface PinState {
    modelId?: string;
    appliedSessionId?: string | null;
}

const pins = new WeakMap<object, PinState>();

/**
 * Remember `modelId` as this language model's model and apply it to the live session now.
 * The first call also hooks the provider's `startSession()`, so a session the provider
 * opens later (lazy reconnect, a fresh session for newly attached client tools) gets the
 * same model before its first prompt instead of silently falling back to the agent default.
 */
export async function syncAcpSessionModel(model: AcpLanguageModelLike, modelId: string): Promise<AcpModelApplyMethod> {
    let state = pins.get(model);
    if (!state) {
        state = {};
        pins.set(model, state);
        const original = model.startSession;
        if (typeof original === 'function') {
            model.startSession = async (...args: unknown[]) => {
                await original.apply(model, args);
                const pin = pins.get(model);
                if (!pin?.modelId || !model.sessionId || model.sessionId === pin.appliedSessionId) return;
                // The provider's own fresh-session path already applied a legacy set_model.
                if (!usesModelConfigOption(model) && model.currentModelId === pin.modelId) {
                    pin.appliedSessionId = model.sessionId;
                    return;
                }
                try {
                    await applyAcpSessionModel(model, pin.modelId);
                    pin.appliedSessionId = model.sessionId;
                } catch (error) {
                    console.warn(`[ACP] Could not re-apply model "${pin.modelId}" to new session ${model.sessionId}:`, error);
                }
            };
        }
    }
    state.modelId = modelId;
    try {
        return await applyAcpSessionModel(model, modelId);
    } finally {
        // Also on rejection: retrying the same id on every prompt cannot succeed.
        state.appliedSessionId = model.sessionId ?? null;
    }
}
