/**
 * Leaf helper (no service imports) so links.ts / recipes.ts / extraction.ts /
 * etests can read message text without dragging in the provider import chain
 * (skillsManager → electron app APIs, which crash under ELECTRON_RUN_AS_NODE).
 */
import type { UIMessage } from 'ai';

export function uiMessageText(message: UIMessage | null | undefined): string {
    if (!message || !Array.isArray(message.parts)) return '';
    return message.parts
        .map(p => (p && typeof p === 'object' && (p as { type?: string }).type === 'text' ? String((p as { text?: string }).text ?? '') : ''))
        .filter(Boolean)
        .join('\n');
}
