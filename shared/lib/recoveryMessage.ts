/**
 * Startup recovery (postmortem 096) resumes an interrupted turn by injecting a
 * role:user message the user never wrote. The model needs it; people must
 * never see it: clients draw one compaction-style chip in its place, and it
 * stays out of search, titles and the user's own activity.
 *
 * Rows written since 0.4.1278 carry `metadata.isRecoveryInjected`. Older ones
 * have `metadata.source === 'recovery'` (since 2026-09) or nothing at all
 * (2026-02 to 2026-09); the server's fixed envelope identifies those.
 *
 * Mirrors: desktop-native/internal/app/recovery_chip.go,
 * ios-native/Alma/Chat/RecoveryMessage.swift,
 * android-native/.../chat/RecoveryMessage.kt,
 * server-go/internal/msgindex (FTS text).
 */

/** The envelopes server.ts's resumeInterruptedTask has written. */
export const RECOVERY_TEXT_PREFIXES = ['[System: The app was restarted while you were in the middle of a task', '[System: The app was restarted mid-task'];

export function isRecoveryText(text: unknown): boolean {
    return typeof text === 'string' && RECOVERY_TEXT_PREFIXES.some(prefix => text.startsWith(prefix));
}

interface RecoveryCandidate {
    role?: unknown;
    parts?: unknown;
    content?: unknown;
}

function firstText(message: RecoveryCandidate): unknown {
    const parts = Array.isArray(message.parts) ? message.parts : Array.isArray(message.content) ? message.content : typeof message.content === 'string' ? [{ type: 'text', text: message.content }] : [];
    return (parts as Array<{ type?: unknown; text?: unknown }>).find(part => part && part.type === 'text')?.text;
}

/** True for a startup-recovery injection: by its mark, its source, or (old rows) its envelope. */
export function isRecoveryInjected(message: RecoveryCandidate | null | undefined, metadata?: Record<string, unknown> | null): boolean {
    if (!message || message.role !== 'user') return false;
    if (metadata?.isRecoveryInjected === true || metadata?.source === 'recovery') return true;
    return isRecoveryText(firstText(message));
}
