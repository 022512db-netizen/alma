import { atom } from 'jotai';

// One-shot signal carrying text to drop into the chat composer. Set by
// AlmaLink when the user clicks an `alma://compose?...` deep link, consumed
// once by Chat.tsx and immediately cleared so navigating elsewhere and
// back doesn't refill stale text.
export interface ComposerPrefill {
    text: string;
    // Monotonic token so Chat.tsx can detect a fresh signal even when the
    // text payload happens to match the previous one.
    token: number;
    // When true, the consumer submits the message immediately instead of just
    // dropping the text into the composer for the user to review/send. Used by
    // the preview panel's "Fix with AI" button so the fix request fires right
    // away rather than waiting for a manual send.
    autoSubmit?: boolean;
}

export const composerPrefillAtom = atom<ComposerPrefill | null>(null);

let nextToken = 1;
export function makeComposerPrefill(text: string, autoSubmit = false): ComposerPrefill {
    return { text, token: nextToken++, autoSubmit };
}
