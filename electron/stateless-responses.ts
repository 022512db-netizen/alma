import type { ModelMessage } from 'ai';

type ProviderData = Record<string, unknown>;

function stripItemIdFromProviderData(value: unknown, providerKeys: ReadonlySet<string>): unknown {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return value;

    const providerData = value as ProviderData;
    let changed = false;
    const next: ProviderData = { ...providerData };

    for (const key of providerKeys) {
        const options = providerData[key];
        if (!options || typeof options !== 'object' || Array.isArray(options) || !('itemId' in options)) continue;
        const { itemId: _discardedItemId, ...rest } = options as ProviderData;
        next[key] = rest;
        changed = true;
    }

    return changed ? next : value;
}

/**
 * Remove server-side Responses item IDs from replayable assistant content.
 *
 * `store=false` means those IDs were never persisted by the upstream API. The
 * OpenAI SDK correctly replays the text, but also keeps the old `msg_*` ID on
 * the replayed message; strict Responses implementations then try to resolve
 * that ID and reject round two with a 404. Removing the ID keeps the complete
 * local content while preventing an accidental item reference.
 *
 * Reasoning and compaction items are intentionally left alone: stateless
 * Responses replay needs their ID together with encrypted content.
 */
export function stripUnpersistedResponseItemIds(messages: ModelMessage[], providerOptionKeys: readonly string[]): ModelMessage[] {
    const providerKeys = new Set(providerOptionKeys);
    if (providerKeys.size === 0) return messages;

    let messagesChanged = false;
    const sanitized = messages.map(message => {
        if (message.role !== 'assistant' || !Array.isArray(message.content)) return message;

        let contentChanged = false;
        const content = message.content.map(part => {
            if (!part || typeof part !== 'object') return part;
            const typedPart = part as typeof part & {
                type?: string;
                kind?: string;
                providerOptions?: unknown;
                providerMetadata?: unknown;
            };

            // These are opaque encrypted replay items, not ordinary persisted
            // message/tool IDs. Their IDs are required to replay them intact.
            if (typedPart.type === 'reasoning' || (typedPart.type === 'custom' && typedPart.kind === 'openai.compaction')) return part;

            const providerOptions = stripItemIdFromProviderData(typedPart.providerOptions, providerKeys);
            const providerMetadata = stripItemIdFromProviderData(typedPart.providerMetadata, providerKeys);
            if (providerOptions === typedPart.providerOptions && providerMetadata === typedPart.providerMetadata) return part;

            contentChanged = true;
            return {
                ...typedPart,
                ...(typedPart.providerOptions !== undefined ? { providerOptions } : {}),
                ...(typedPart.providerMetadata !== undefined ? { providerMetadata } : {}),
            } as typeof part;
        });

        if (!contentChanged) return message;
        messagesChanged = true;
        return { ...message, content } as ModelMessage;
    });

    return messagesChanged ? sanitized : messages;
}

/** Return provider-option namespaces whose request explicitly uses store=false. */
export function getStatelessResponseProviderKeys(providerOptions: Record<string, unknown>): string[] {
    return Object.entries(providerOptions)
        .filter(([, value]) => !!value && typeof value === 'object' && !Array.isArray(value) && (value as ProviderData).store === false)
        .map(([key]) => key);
}
