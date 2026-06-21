import { networkFetch } from './network';

/**
 * OpenCode Go provider.
 *
 * "OpenCode Go" is a distinct plan from "OpenCode Zen" — models.dev lists them as separate
 * providers: `opencode-go` (api https://opencode.ai/zen/go/v1, ~19 curated/open-weight coding
 * models) vs `opencode` (api .../zen/v1, the full premium catalog). Both are OpenAI-compatible
 * and authed with the same `OPENCODE_API_KEY` (a plain API key minted in the OpenCode console,
 * sent as `Authorization: Bearer <key>`).
 *
 * (An earlier device-code OAuth flow against console.opencode.ai was removed: that logs into
 * the OpenCode *account*, whose token is not the gateway credential.)
 */
const CONFIG = {
    GO_BASE_URL: 'https://opencode.ai/zen/go/v1',
    CONSOLE_URL: 'https://console.opencode.ai',
    MODELS_DEV_URL: 'https://models.dev/api.json',
    MODELS_DEV_PROVIDER: 'opencode-go',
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

class OpencodeGoService {
    get goBaseUrl(): string {
        return CONFIG.GO_BASE_URL;
    }

    get consoleUrl(): string {
        return CONFIG.CONSOLE_URL;
    }

    /** Fetch the OpenCode Go model catalog from models.dev (the `opencode-go` provider entry). */
    async fetchAvailableModels(): Promise<OpencodeModel[]> {
        try {
            const resp = await networkFetch(CONFIG.MODELS_DEV_URL, { headers: { 'User-Agent': 'alma' } });
            if (!resp.ok) throw new Error(`models.dev HTTP ${resp.status}`);
            const all = (await resp.json()) as Record<string, { models?: Record<string, RawModelsDevModel> }>;
            const models = all[CONFIG.MODELS_DEV_PROVIDER]?.models ?? {};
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
            console.error('[OpencodeGo] Failed to fetch models:', err);
            return [];
        }
    }
}

export const opencodeSubscriptionService = new OpencodeGoService();
