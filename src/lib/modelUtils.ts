import type { ModelOption } from '@/components/ai-elements/prompt-input';
import type { ModelWithProvider } from '@/services';

/**
 * Some providers occasionally return a model object in fields that should
 * be plain strings (e.g. when the catalog hasn't been hydrated yet). This
 * defensive coercion keeps the UI from crashing on `name.toLowerCase()`.
 */
export function safeModelName(name: unknown, fallback: string): string {
    if (typeof name === 'string') return name;
    if (name && typeof name === 'object') {
        const obj = name as Record<string, unknown>;
        if (typeof obj.name === 'string') return obj.name;
        if (typeof obj.id === 'string') return obj.id;
    }
    return fallback;
}

/**
 * Build the option list consumed by SafePromptInputModelCombobox. Shared
 * between the chat page and the new-chat hero so model display stays
 * consistent everywhere.
 */
export function buildModelOptions(models: ModelWithProvider[] | undefined | null): ModelOption[] {
    if (!models) return [];
    return models.map(model => {
        const safeName = safeModelName(model.name, model.id);
        const safeId = safeModelName(model.id, '');
        const safeProviderName = safeModelName(model.providerName, model.providerId);
        return {
            value: `${model.providerId}:${safeId}`,
            label: safeName && safeName !== safeId ? safeName : safeId,
            modelId: safeId,
            description: typeof model.description === 'string' ? model.description : undefined,
            providerName: safeProviderName,
            providerType: model.providerType,
            providerIcon: model.providerIcon,
            capabilities: model.capabilities,
        };
    });
}

/**
 * The starred subset of `models`, in the order the user starred them. Pickers
 * render this as a「收藏」group above the provider groups; a starred model
 * still appears in its own provider group too.
 */
export function pickFavoriteModels<T extends { value: string }>(models: T[], favorites: readonly string[]): T[] {
    if (!favorites.length || !models.length) return [];
    const byValue = new Map(models.map(m => [m.value, m] as const));
    const out: T[] = [];
    for (const v of favorites) {
        const m = byValue.get(v);
        if (m) out.push(m);
    }
    return out;
}
