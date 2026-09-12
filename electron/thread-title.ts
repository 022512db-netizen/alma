import type { UIMessage } from 'ai';

/** Deterministic last-resort title; no provider call and no permanent New Chat. */
export function deriveThreadTitleFallback(messages: UIMessage[], maxLength = 48): string | null {
    const firstUserText = messages
        .find(message => message.role === 'user')
        ?.parts?.filter((part): part is { type: 'text'; text: string } => part.type === 'text' && typeof part.text === 'string')
        .map(part => part.text.trim())
        .filter(Boolean)
        .join(' ');
    if (!firstUserText) return null;
    return firstUserText.length > maxLength ? `${firstUserText.slice(0, maxLength)}…` : firstUserText;
}
