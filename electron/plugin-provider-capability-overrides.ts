/**
 * User capability overrides for PLUGIN provider models.
 *
 * Database providers keep the user's Model Options edits (Context Window, Max
 * Output Tokens, Vision, …) on the stored model row as `capabilityOverrides`.
 * Plugin providers have no DB row — their models come from the plugin's live
 * catalog — so until now their limits could not be adjusted at all, and the
 * Codex plugin's 272K default was final even for users whose account accepts
 * far more. These overrides live in app settings under one key per provider,
 * mirroring how the enabled-model list is stored (`plugin-provider-models:<id>`).
 *
 * Read side is here (pure settings read, no lock) so both the canonical resolver
 * and the API listings can use it; the write side needs the settings lock and
 * lives in server.ts (`savePluginProviderCapabilityOverrides`).
 */

import { databaseService } from './database-sqlite';
import type { ModelCapabilities } from './model-capabilities';

/** The Model Options dialog edits exactly these; anything else is not an override. */
const OVERRIDABLE_BOOLEAN_KEYS = ['vision', 'imageOutput', 'functionCalling', 'reasoning', 'embedding'] as const;
const OVERRIDABLE_NUMBER_KEYS = ['contextWindow', 'maxOutputTokens'] as const;
/** Unit prices in USD per million tokens; 0 is meaningful (a plan that includes the tokens). */
const OVERRIDABLE_PRICING_KEYS = ['input', 'output', 'cacheRead', 'cacheWrite'] as const;

export type PluginProviderCapabilityOverrides = Record<string, ModelCapabilities>;

export function getPluginProviderCapabilityOverridesKey(providerId: string): string {
    return `plugin-provider-capability-overrides:${providerId}`;
}

/**
 * Keep only the keys the dialog can set, with sane types. Returns null when
 * nothing survives so callers can treat "no overrides" uniformly.
 */
export function sanitizeCapabilityOverrides(raw: unknown): ModelCapabilities | null {
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null;
    const source = raw as Record<string, unknown>;
    const result: Record<string, boolean | number | Record<string, number>> = {};
    for (const key of OVERRIDABLE_BOOLEAN_KEYS) {
        if (typeof source[key] === 'boolean') result[key] = source[key] as boolean;
    }
    for (const key of OVERRIDABLE_NUMBER_KEYS) {
        const value = source[key];
        if (typeof value === 'number' && Number.isFinite(value) && value > 0) result[key] = Math.floor(value);
    }
    const pricing = sanitizePricingOverride(source.pricing);
    if (pricing) result.pricing = pricing;
    return Object.keys(result).length > 0 ? (result as ModelCapabilities) : null;
}

function sanitizePricingOverride(raw: unknown): Record<string, number> | null {
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null;
    const source = raw as Record<string, unknown>;
    const result: Record<string, number> = {};
    for (const key of OVERRIDABLE_PRICING_KEYS) {
        const value = source[key];
        if (typeof value === 'number' && Number.isFinite(value) && value >= 0) result[key] = value;
    }
    return Object.keys(result).length > 0 ? result : null;
}

/** All per-model overrides stored for a plugin provider (modelId → overrides). */
export function getPluginProviderCapabilityOverrides(providerId: string): PluginProviderCapabilityOverrides {
    try {
        const settings = databaseService.getSettings();
        if (!settings?.settingsData) return {};
        const parsed = JSON.parse(settings.settingsData);
        const stored = parsed[getPluginProviderCapabilityOverridesKey(providerId)];
        if (!stored || typeof stored !== 'object' || Array.isArray(stored)) return {};
        const result: PluginProviderCapabilityOverrides = {};
        for (const [modelId, raw] of Object.entries(stored as Record<string, unknown>)) {
            const sanitized = sanitizeCapabilityOverrides(raw);
            if (sanitized) result[modelId] = sanitized;
        }
        return result;
    } catch (error) {
        console.error(`Failed to read capability overrides for plugin provider ${providerId}:`, error);
        return {};
    }
}

export function getPluginModelCapabilityOverrides(providerId: string, modelId: string): ModelCapabilities | undefined {
    return getPluginProviderCapabilityOverrides(providerId)[modelId];
}
