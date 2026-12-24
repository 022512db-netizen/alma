/**
 * Canonical model-capability resolver — the SINGLE entry point for
 * "given a provider + model, what are its EFFECTIVE capabilities".
 *
 * Effective = auto-detected capabilities (models.dev / the provider's own /models
 * catalog) merged with the user's per-model `capabilityOverrides` (Context Window,
 * Max Output Tokens, Vision, Tool Calling, Reasoning, … set in the Model Options
 * dialog).
 *
 * WHY THIS EXISTS (read before adding a capability lookup):
 *   The low-level `getModelCapabilities()` / `getModelCapabilitiesForApi()` helpers
 *   are AUTO-DETECT ONLY — they do NOT know about user overrides. Historically,
 *   call sites that had a providerId in hand reached for those out of habit and
 *   silently dropped the user's overrides (context window reverting to a default,
 *   the tool-calling toggle ignored, …). That bug shipped over and over.
 *
 *   This resolver makes the correct path the EASY path: pass `(providerId, modelId)`
 *   and overrides are ALWAYS applied — no caller ever has to remember to look up the
 *   stored provider model and thread `capabilityOverrides` through by hand. It also
 *   folds in the DB-vs-plugin branching that every call site used to reimplement.
 *
 *   Prefer this everywhere you have provider context. An ESLint guardrail
 *   (`no-restricted-syntax` in .eslintrc.cjs) bans the raw `getModelCapabilities`
 *   outside the small set of files that genuinely have no provider context.
 */

import { isClaudeCodeAcp, resolveAcpContextWindow } from './acp-context-window';
import { providerForChat } from './chat-context-window';
import { databaseService } from './database-sqlite';
import { isMagpieProvider } from './gateway-model-hints';
import { getModelById, type StoredProviderModel } from './database-schema';
import { providerRegistry } from './plugins/providerRegistry';
import {
    acpCatalogCapabilities,
    getModelCapabilities,
    getModelCapabilitiesForApi,
    getModelCapabilitiesForApiSync,
    getModelCapabilitiesSync,
    getModelCapabilitiesWithOverrides,
    getModelCapabilitiesWithOverridesSync,
    type ModelCapabilities,
} from './model-capabilities';
import { parseModelString } from './model-utils';
import { getPluginModelCapabilityOverrides } from './plugin-provider-capability-overrides';

export interface ResolveCapabilitiesOptions {
    /** Include the `functionCallingViaXml` flag for API responses (default: false). */
    forApiResponse?: boolean;
    /** The chat asking: a context window set for that chat comes before the model's own. */
    threadId?: string;
}

/**
 * Merge a plugin provider's authoritative catalog fields (contextWindow /
 * maxOutputTokens) on top of the auto-detected base. The plugin's numeric
 * limits win when present: models.dev describes the vendor's public API, while
 * the plugin describes the endpoint it actually talks to (the Codex plugin's
 * gpt-5.6 is 272K, not the 1.05M models.dev lists for the OpenAI API).
 */
/** The slice of a plugin catalog entry that feeds capabilities. */
type PluginCatalogModel = { contextWindow?: number; maxOutputTokens?: number; capabilities?: { reasoningLevels?: string[] } };

function applyPluginCatalogOverrides(base: ModelCapabilities, pluginModel: PluginCatalogModel | undefined): ModelCapabilities {
    if (!pluginModel) return base;
    // The catalog's thinking levels ride along too: GET /api/models already
    // forwards them, and the settings pickers (subagent model + effort) read
    // GET /api/providers/:id/models, which came through here without them —
    // so a gpt-5.6 subagent topped out at xhigh while the composer offered max.
    const reasoningLevels = pluginModel.capabilities?.reasoningLevels;
    return {
        ...base,
        ...(pluginModel.contextWindow != null ? { contextWindow: pluginModel.contextWindow } : {}),
        ...(pluginModel.maxOutputTokens != null ? { maxOutputTokens: pluginModel.maxOutputTokens } : {}),
        ...(Array.isArray(reasoningLevels) && reasoningLevels.length > 0 ? { reasoningLevels: [...reasoningLevels] } : {}),
    };
}

export interface PluginModelCapabilityViews {
    /** Auto-detected: models.dev base with the plugin catalog's limits applied. */
    autoDetected: ModelCapabilities;
    /** Auto-detected plus the user's Model Options overrides. */
    effective: ModelCapabilities;
    /** The user's overrides as stored, if any. */
    overrides?: ModelCapabilities;
}

/**
 * The ONE composition for a plugin provider's model capabilities, shared by the
 * canonical resolver (chat, gauge, compaction) and the Settings listings, so
 * the number the settings page shows is the number the compactor budgets
 * against. `base` is the auto-detected lookup the caller already did (sync or
 * async, `forApiResponse` matching `options.forApiResponse`).
 */
export function composePluginModelCapabilities(
    providerId: string,
    modelId: string,
    base: ModelCapabilities,
    pluginModel: PluginCatalogModel | undefined,
    options?: ResolveCapabilitiesOptions
): PluginModelCapabilityViews {
    const forApiResponse = options?.forApiResponse ?? false;
    const autoDetected = applyPluginCatalogOverrides(base, pluginModel);
    const overrides = getPluginModelCapabilityOverrides(providerId, modelId);
    if (!overrides) return { autoDetected, effective: autoDetected };
    const effective = getModelCapabilitiesWithOverridesSync(modelId, 'plugin', {
        userCapabilities: overrides,
        forApiResponse,
        autoCapabilities: autoDetected,
    });
    return { autoDetected, effective, overrides };
}

type AcpProviderFields = { type?: string | null; acpCommand?: string | null; acpArgs?: string[] | null };

/**
 * An ACP agent knows its model's window better than the catalog does (see
 * acp-context-window.ts): use what it reported, then its configuration, and
 * never override the user's own Context Window setting.
 */
function withAcpContextWindow(
    provider: AcpProviderFields | null | undefined,
    providerId: string,
    modelId: string,
    storedModel: StoredProviderModel | undefined,
    capabilities: ModelCapabilities
): ModelCapabilities {
    if (provider?.type?.trim().toLowerCase() !== 'acp') return capabilities;
    const isClaudeCode = isClaudeCodeAcp(provider.acpCommand, provider.acpArgs);
    // The stored window is what the catalog said when the list was fetched, for
    // the model the alias meant then: `haiku` was Haiku 4.5 (200K) under the
    // adapter's bundled Claude Code and is Haiku 5.5 (1M) under the user's own
    // (Discord: Kotori0629). The row's current name and description say which.
    const declared = (isClaudeCode && acpCatalogCapabilities(modelId, storedModel?.description, storedModel?.name).contextWindow) || capabilities.contextWindow;
    const contextWindow = resolveAcpContextWindow({
        providerId,
        modelId,
        description: storedModel?.description,
        isClaudeCode,
        declared,
        userOverride: storedModel?.capabilityOverrides?.contextWindow,
    });
    return contextWindow && contextWindow !== capabilities.contextWindow ? { ...capabilities, contextWindow } : capabilities;
}

/** The provider's row, as threadId's chat sees it (chat-context-window.ts). */
export function databaseProviderFor(providerId: string, modelId: string, threadId?: string) {
    const provider = databaseService.getProviderByIdFromDatabaseOnly(providerId);
    if (!provider || !threadId) return provider;
    return providerForChat(provider, databaseService.getThreadById(threadId)?.metadata, providerId, modelId);
}

/**
 * Resolve the EFFECTIVE capabilities of a model, honoring user overrides.
 *
 * Handles both database providers (user `capabilityOverrides` on the stored model)
 * and plugin providers (limits from the plugin's live catalog, then the user's
 * settings-stored overrides). Always safe to call with just `(providerId, modelId)`.
 */
export async function resolveModelCapabilities(providerId: string, modelId: string, options?: ResolveCapabilitiesOptions): Promise<ModelCapabilities> {
    const forApiResponse = options?.forApiResponse ?? false;

    // Plugin providers: the plugin's catalog supplies the limits, the user's
    // settings-stored overrides sit on top (no DB row to hang them on).
    if (providerRegistry.isPluginProvider(providerId)) {
        const base = forApiResponse ? await getModelCapabilitiesForApi(modelId, 'plugin') : await getModelCapabilities(modelId, 'plugin');
        let pluginModel: PluginCatalogModel | undefined;
        try {
            const pluginModels = await providerRegistry.getModels(providerId);
            pluginModel = pluginModels.find(m => m.id === modelId);
        } catch (err) {
            console.error(`[resolveModelCapabilities] plugin getModels failed for ${providerId}:`, err);
        }
        return composePluginModelCapabilities(providerId, modelId, base, pluginModel, { forApiResponse }).effective;
    }

    // Database providers: merge the user's capabilityOverrides over stored auto caps.
    const provider = databaseProviderFor(providerId, modelId, options?.threadId);
    const storedModel = provider ? getModelById(modelId, provider.availableModels || []) : undefined;
    const storedAuto = storedModel?.capabilities;
    const hasStoredAuto = storedAuto && Object.keys(storedAuto).length > 0;

    const capabilities = await getModelCapabilitiesWithOverrides(modelId, provider?.type, {
        userCapabilities: storedModel?.capabilityOverrides,
        forApiResponse,
        autoCapabilities: hasStoredAuto ? storedAuto : undefined,
        gatewayTakesTools: isMagpieProvider(provider),
    });
    return withAcpContextWindow(provider, providerId, modelId, storedModel, capabilities);
}

/**
 * Sync variant of {@link resolveModelCapabilities}. Only use after
 * `ensureCacheLoaded()` has run. Plugin providers are resolved against auto caps
 * plus the user's overrides (the plugin catalog fetch is async and unavailable
 * here); DB-provider overrides are fully applied.
 */
export function resolveModelCapabilitiesSync(providerId: string, modelId: string, options?: ResolveCapabilitiesOptions): ModelCapabilities {
    const forApiResponse = options?.forApiResponse ?? false;

    if (providerRegistry.isPluginProvider(providerId)) {
        const base = forApiResponse ? getModelCapabilitiesForApiSync(modelId, 'plugin') : getModelCapabilitiesSync(modelId, 'plugin');
        return composePluginModelCapabilities(providerId, modelId, base, undefined, { forApiResponse }).effective;
    }

    const provider = databaseProviderFor(providerId, modelId, options?.threadId);
    const storedModel = provider ? getModelById(modelId, provider.availableModels || []) : undefined;
    const storedAuto = storedModel?.capabilities;
    const hasStoredAuto = storedAuto && Object.keys(storedAuto).length > 0;

    const capabilities = getModelCapabilitiesWithOverridesSync(modelId, provider?.type, {
        userCapabilities: storedModel?.capabilityOverrides,
        forApiResponse,
        autoCapabilities: hasStoredAuto ? storedAuto : undefined,
        gatewayTakesTools: isMagpieProvider(provider),
    });
    return withAcpContextWindow(provider, providerId, modelId, storedModel, capabilities);
}

/**
 * Convenience wrapper: resolve from a `"providerId:modelId"` model string.
 * Falls back to auto caps if the string can't be parsed.
 */
export async function resolveModelCapabilitiesFromString(modelString: string, options?: ResolveCapabilitiesOptions): Promise<ModelCapabilities> {
    const parsed = parseModelString(modelString);
    if (!parsed) {
        // Unparseable string: no provider context to honor overrides against.
        return options?.forApiResponse ? getModelCapabilitiesForApi(modelString) : getModelCapabilities(modelString);
    }
    return resolveModelCapabilities(parsed.providerId, parsed.modelId, options);
}
