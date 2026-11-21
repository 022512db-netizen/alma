/**
 * The maxOutputTokens a chat turn sends: the "Set maxOutputTokens from model
 * capabilities" block at the end of prepareTurnRequest, as a pure function
 * of what that block read.
 *
 * go-bridge(turnmaxout): the Go server computes the same result; POST
 * /__alma_go/turn/max-output-tokens answers {"result": TurnMaxOutputTokens}
 * or {"fallback": reason}, and on a fallback (or a failed request) this
 * file's own computeTurnMaxOutputTokens runs. A capability value JSON would
 * not carry as it is (null, a string, a non-finite number) never leaves Node.
 * ALMA_NODE_TURN_MAX_OUTPUT_TOKENS=1 (on the Go server) keeps it all here.
 */

export interface TurnMaxOutputTokensRequest {
    modelId: string;
    /** A database provider (null for a plugin provider). */
    hasProvider: boolean;
    /** provider.type, null without one. */
    providerType: string | null;
    effectiveProviderType: string;
    /** enabledModel?.capabilityOverrides?.maxOutputTokens !== undefined */
    overrideSet: boolean;
    /** mergedModelCapabilities?.maxOutputTokens */
    capsMaxOutputTokens: unknown;
}

export interface TurnMaxOutputTokens {
    maxOutputTokens: unknown;
    explicit: boolean;
}

let goServer: { base: string; secret: string } | null = null;

export function useGoTurnMaxOutputTokens(base: string, secret: string): void {
    goServer = base && secret ? { base, secret } : null;
}

/** Whether the request survives JSON as it is (otherwise Go never sees it). */
export function turnMaxOutputTokensWireExact(req: TurnMaxOutputTokensRequest): boolean {
    const caps = req.capsMaxOutputTokens;
    return (
        typeof req.modelId === 'string' &&
        (req.providerType === null || typeof req.providerType === 'string') &&
        typeof req.effectiveProviderType === 'string' &&
        (caps === undefined || (typeof caps === 'number' && Number.isFinite(caps)))
    );
}

export async function buildTurnMaxOutputTokens(req: TurnMaxOutputTokensRequest): Promise<TurnMaxOutputTokens> {
    const server = goServer;
    if (server && turnMaxOutputTokensWireExact(req)) {
        try {
            const res = await fetch(server.base + '/__alma_go/turn/max-output-tokens', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': server.secret },
                body: JSON.stringify(req),
            });
            if (!res.ok) throw new Error(`HTTP ${res.status}`);
            const body = (await res.json()) as {
                result?: { maxOutputTokens?: number | null; explicit: boolean };
                fallback?: string;
            };
            if (body.result) {
                // null on the wire is undefined here (the request never carries a null).
                const m = body.result.maxOutputTokens;
                return { maxOutputTokens: typeof m === 'number' ? m : undefined, explicit: body.result.explicit === true };
            }
            console.warn('[GoTurnMaxOutputTokens] fallback:', body.fallback);
        } catch (err) {
            console.warn('[GoTurnMaxOutputTokens] bridge failed:', err instanceof Error ? err.message : err);
        }
    }
    return computeTurnMaxOutputTokens(req);
}

/** Node's own computation (moved verbatim from prepareTurnRequest). */
export function computeTurnMaxOutputTokens(req: TurnMaxOutputTokensRequest): TurnMaxOutputTokens {
    // Set maxOutputTokens from model capabilities to ensure full output
    // Claude 3.5+ requires explicit max_tokens for outputs > 4096 tokens
    // Use getModelCapabilitiesWithOverrides to merge auto-detected and user overrides
    // For plugin providers, use undefined (plugin handles this internally)
    // Only explicitly set maxOutputTokens for providers that require it
    // (Anthropic needs explicit max_tokens, others can manage it themselves)
    // For other providers, setting maxOutputTokens can cause "exceeds model's maximum" errors
    // when our cached capabilities are out of date or wrong
    const PROVIDERS_NEEDING_EXPLICIT_MAX_TOKENS = ['anthropic', 'claude-subscription'];

    // Only pass maxOutputTokens if it's a provider that strictly requires it,
    // OR if the user has explicitly set an override in the model settings (transparent pass-through switch)
    const shouldSetMaxOutputTokens = (req.hasProvider && PROVIDERS_NEEDING_EXPLICIT_MAX_TOKENS.includes(req.effectiveProviderType)) || req.overrideSet;
    let maxOutputTokens = shouldSetMaxOutputTokens ? req.capsMaxOutputTokens : undefined;

    // Match opencode copilot.ts chat.params hook: omit maxOutputTokens for Copilot GPT models
    if (req.providerType === 'copilot' && req.modelId.includes('gpt')) {
        maxOutputTokens = undefined;
    }
    return { maxOutputTokens, explicit: shouldSetMaxOutputTokens };
}
