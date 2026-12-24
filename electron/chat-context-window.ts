/**
 * The context windows set for ONE chat, per model it runs on, in the thread's
 * metadata: {"<providerId>:<modelId>": tokens}. 0 is automatic for this chat,
 * whatever the model itself is set to (Discord: tangcuyu).
 * server-go/internal/providers/chatwindow.go is the Go twin.
 */

import type { StoredModelCapabilities } from './database-schema';

export const CHAT_WINDOWS_KEY = 'contextWindows';

const CHAT_WINDOW_MAX = 100_000_000;

/** The window metadata sets for the model; undefined when it sets none. */
export function chatContextWindow(metadata: unknown, providerId: string, modelId: string): number | undefined {
    const all = (metadata as Record<string, unknown> | null | undefined)?.[CHAT_WINDOWS_KEY];
    if (!all || typeof all !== 'object' || Array.isArray(all)) return undefined;
    const n = (all as Record<string, unknown>)[`${providerId}:${modelId}`];
    return typeof n === 'number' && Number.isInteger(n) && n >= 0 && n <= CHAT_WINDOW_MAX ? n : undefined;
}

type ModelEntry = { id: string; capabilityOverrides?: StoredModelCapabilities };

/**
 * A provider row as a chat with its own window for the model sees it: the
 * model's Context Window override replaced by the chat's, or removed when that
 * is 0. The row given is not changed.
 */
export function withChatContextWindow<P extends { availableModels?: unknown }>(provider: P, modelId: string, window: number): P {
    const edit = (m: ModelEntry): ModelEntry => {
        const { contextWindow: _own, ...rest } = m.capabilityOverrides ?? {};
        return { ...m, capabilityOverrides: window > 0 ? { ...rest, contextWindow: window } : rest };
    };
    const models = (Array.isArray(provider.availableModels) ? provider.availableModels : []) as ModelEntry[];
    const at = models.findIndex(m => m?.id === modelId);
    const next = at < 0 ? [...models, edit({ id: modelId })] : models.map((m, i) => (i === at ? edit(m) : m));
    return { ...provider, availableModels: next };
}

/** provider as the chat with this metadata sees it: itself unless the chat has its own window. */
export function providerForChat<P extends { availableModels?: unknown }>(provider: P, metadata: unknown, providerId: string, modelId: string): P {
    const window = chatContextWindow(metadata, providerId, modelId);
    return window === undefined ? provider : withChatContextWindow(provider, modelId, window);
}
