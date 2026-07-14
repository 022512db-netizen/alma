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

import { databaseService } from './database-sqlite';
import { getModelById } from './database-schema';
import { providerRegistry } from './plugins/providerRegistry';
import {
    getModelCapabilities,
    getModelCapabilitiesForApi,
    getModelCapabilitiesForApiSync,
    getModelCapabilitiesSync,
    getModelCapabilitiesWithOverrides,
    getModelCapabilitiesWithOverridesSync,
    type ModelCapabilities,
} from './model-capabilities';
import { parseModelString } from './model-utils';

export interface ResolveCapabilitiesOptions {
    /** Include the `functionCallingViaXml` flag for API responses (default: false). */
    forApiResponse?: boolean;
}

/**
 * Merge a plugin provider's authoritative catalog fields (contextWindow /
 * maxOutputTokens) on top of the auto-detected base. Plugin providers have no
 * DB-backed override store — their catalog IS the override, so the plugin's
 * numeric limits win when present. Mirrors the plugin branch of the
 * `getThreadContextUsage` endpoint (server.ts).
 */
function applyPluginCatalogOverrides(
    base: ModelCapabilities,
    pluginModel: { contextWindow?: number; maxOutputTokens?: number } | undefined
): ModelCapabilities {
    if (!pluginModel) return base;
    return {
        ...base,
        ...(pluginModel.contextWindow != null ? { contextWindow: pluginModel.contextWindow } : {}),
        ...(pluginModel.maxOutputTokens != null ? { maxOutputTokens: pluginModel.maxOutputTokens } : {}),
    };
}

/**
 * Resolve the EFFECTIVE capabilities of a model, honoring user overrides.
 *
 * Handles both database providers (user `capabilityOverrides` on the stored model)
 * and plugin providers (limits from the plugin's live catalog). Always safe to call
 * with just `(providerId, modelId)`.
 */
export async function resolveModelCapabilities(providerId: string, modelId: string, options?: ResolveCapabilitiesOptions): Promise<ModelCapabilities> {
    const forApiResponse = options?.forApiResponse ?? false;

    // Plugin providers: no DB override store — the plugin's catalog is authoritative.
    if (providerRegistry.isPluginProvider(providerId)) {
        const base = forApiResponse ? await getModelCapabilitiesForApi(modelId, 'plugin') : await getModelCapabilities(modelId, 'plugin');
        try {
            const pluginModels = await providerRegistry.getModels(providerId);
            const pluginModel = pluginModels.find(m => m.id === modelId);
            return applyPluginCatalogOverrides(base, pluginModel);
        } catch (err) {
            console.error(`[resolveModelCapabilities] plugin getModels failed for ${providerId}:`, err);
            return base;
        }
    }

    // Database providers: merge the user's capabilityOverrides over stored auto caps.
    const provider = databaseService.getProviderByIdFromDatabaseOnly(providerId);
    const storedModel = provider ? getModelById(modelId, provider.availableModels || []) : undefined;
    const storedAuto = storedModel?.capabilities;
    const hasStoredAuto = storedAuto && Object.keys(storedAuto).length > 0;

    return getModelCapabilitiesWithOverrides(modelId, provider?.type, {
        userCapabilities: storedModel?.capabilityOverrides,
        forApiResponse,
        autoCapabilities: hasStoredAuto ? storedAuto : undefined,
    });
}

/**
 * Sync variant of {@link resolveModelCapabilities}. Only use after
 * `ensureCacheLoaded()` has run. Plugin providers are resolved against auto caps
 * only (the plugin catalog fetch is async and unavailable here); DB-provider
 * overrides are fully applied.
 */
export function resolveModelCapabilitiesSync(providerId: string, modelId: string, options?: ResolveCapabilitiesOptions): ModelCapabilities {
    const forApiResponse = options?.forApiResponse ?? false;

    if (providerRegistry.isPluginProvider(providerId)) {
        return forApiResponse ? getModelCapabilitiesForApiSync(modelId, 'plugin') : getModelCapabilitiesSync(modelId, 'plugin');
    }

    const provider = databaseService.getProviderByIdFromDatabaseOnly(providerId);
    const storedModel = provider ? getModelById(modelId, provider.availableModels || []) : undefined;
    const storedAuto = storedModel?.capabilities;
    const hasStoredAuto = storedAuto && Object.keys(storedAuto).length > 0;

    return getModelCapabilitiesWithOverridesSync(modelId, provider?.type, {
        userCapabilities: storedModel?.capabilityOverrides,
        forApiResponse,
        autoCapabilities: hasStoredAuto ? storedAuto : undefined,
    });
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
