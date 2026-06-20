import { networkFetch } from './network';

/**
 * OpenCode Zen ("OpenCode Go") provider.
 *
 * Auth is a plain API key (the documented `OPENCODE_API_KEY` — models.dev declares the
 * `opencode` provider with `env: ["OPENCODE_API_KEY"]` and no oauth method). The user mints
 * a key in the OpenCode console and Alma sends it as `Authorization: Bearer <key>` to the
 * OpenAI-compatible Zen gateway at https://opencode.ai/zen/v1. The model catalog comes from
 * models.dev's `opencode` entry.
 *
 * (An earlier device-code OAuth flow against console.opencode.ai was removed: that logs into
 * the OpenCode *account*, whose token is not the Zen credential — Zen auth goes through the
 * account's integration/connection which stores an API key, so the raw account token doesn't
 * authorize zen/v1 requests.)
 */
const CONFIG = {
    ZEN_BASE_URL: 'https://opencode.ai/zen/v1',
    CONSOLE_URL: 'https://console.opencode.ai',
    MODELS_DEV_URL: 'https://models.dev/api.json',
} as const;

export interface OpencodeModel {
    id: string;
    name: string;
    contextLength?: number;
    maxOutputTokens?: number;
    supportsVision?: boolean;
    supportsTools?: boolean;
    supportsReasoning?: boolean;
}

interface RawModelsDevModel {
    id: string;
    name?: string;
    limit?: { context?: number; output?: number };
    modalities?: { input?: string[]; output?: string[] };
    tool_call?: boolean;
    reasoning?: boolean;
}

class OpencodeZenService {
    get zenBaseUrl(): string {
        return CONFIG.ZEN_BASE_URL;
    }

    get consoleUrl(): string {
        return CONFIG.CONSOLE_URL;
    }

    /** Fetch the OpenCode Zen model catalog from models.dev (the `opencode` provider entry). */
    async fetchAvailableModels(): Promise<OpencodeModel[]> {
        try {
            const resp = await networkFetch(CONFIG.MODELS_DEV_URL, { headers: { 'User-Agent': 'alma' } });
            if (!resp.ok) throw new Error(`models.dev HTTP ${resp.status}`);
            const all = (await resp.json()) as Record<string, { models?: Record<string, RawModelsDevModel> }>;
            const models = all.opencode?.models ?? {};
            return Object.values(models)
                .map(m => ({
                    id: m.id,
                    name: m.name || m.id,
                    contextLength: m.limit?.context,
                    maxOutputTokens: m.limit?.output,
                    supportsVision: Array.isArray(m.modalities?.input) ? m.modalities!.input.includes('image') : undefined,
                    supportsTools: m.tool_call,
                    supportsReasoning: m.reasoning,
                }))
                .sort((a, b) => a.id.localeCompare(b.id));
        } catch (err) {
            console.error('[OpencodeZen] Failed to fetch models:', err);
            return [];
        }
    }
}

export const opencodeSubscriptionService = new OpencodeZenService();
