import type { ReasoningEffort } from '../database-schema';

export const VALID_REASONING_EFFORTS: readonly ReasoningEffort[] = ['off', 'low', 'medium', 'high', 'xhigh', 'max', 'ultra', 'persistent'];

const EFFORT_SET = new Set<string>(VALID_REASONING_EFFORTS);

export function normalizeReasoningEffort(raw: unknown): ReasoningEffort | undefined {
    if (typeof raw !== 'string') return undefined;
    const trimmed = raw.trim();
    return EFFORT_SET.has(trimmed) ? (trimmed as ReasoningEffort) : undefined;
}

/**
 * Extracts `chat.newChatReasoningEffort` from serialized `app_settings.settings_data`.
 */
export function parseNewChatReasoningEffort(settingsData: string | null | undefined): ReasoningEffort | undefined {
    if (!settingsData) return undefined;
    try {
        const parsed: unknown = JSON.parse(settingsData);
        if (!parsed || typeof parsed !== 'object' || !('chat' in parsed)) return undefined;
        const chat = parsed.chat;
        if (!chat || typeof chat !== 'object' || !('newChatReasoningEffort' in chat)) return undefined;
        return normalizeReasoningEffort(chat.newChatReasoningEffort);
    } catch {
        return undefined;
    }
}

/**
 * Resolves initial reasoningEffort for `POST /api/threads`:
 *   project default -> explicit request effort -> global `chat.newChatReasoningEffort` -> undefined (DB default `'medium'`).
 */
export function resolveNewThreadReasoningEffort(opts: {
    projectEffort?: unknown;
    requestEffort?: unknown;
    globalNewChatEffort?: unknown;
}): ReasoningEffort | undefined {
    // Keep existing exact-match semantics for requestEffort (no trim on requestEffort, matching Go `efforts[effortIn]`)
    // and projectEffort (already cleaned by parseProjectConfig).
    const project = typeof opts.projectEffort === 'string' && opts.projectEffort ? (opts.projectEffort as ReasoningEffort) : undefined;
    const req = typeof opts.requestEffort === 'string' && EFFORT_SET.has(opts.requestEffort) ? (opts.requestEffort as ReasoningEffort) : undefined;
    const global = normalizeReasoningEffort(opts.globalNewChatEffort);
    return project ?? req ?? global;
}

/**
 * Resolves initial reasoningEffort for a Personal Agent work thread:
 *   explicit dispatch effort -> project default -> global `chat.newChatReasoningEffort` -> parent/main thread effort -> undefined (DB default `'medium'`).
 */
export function resolvePersonalThreadReasoningEffort(opts: {
    explicitEffort?: unknown;
    projectEffort?: unknown;
    globalNewChatEffort?: unknown;
    parentThreadEffort?: unknown;
}): ReasoningEffort | undefined {
    return (
        normalizeReasoningEffort(opts.explicitEffort) ??
        normalizeReasoningEffort(opts.projectEffort) ??
        normalizeReasoningEffort(opts.globalNewChatEffort) ??
        normalizeReasoningEffort(opts.parentThreadEffort)
    );
}
