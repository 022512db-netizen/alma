import { atom } from 'jotai';

/**
 * One-shot "jump to where this crew work is happening" signal.
 *
 * Set by AgentCrewPanel when a mission/sprint/run/contract card is clicked;
 * consumed by Chat.tsx once the target thread's messages are loaded. The
 * monotonic token lets an identical target re-fire (same card clicked twice)
 * — mirrors the composerPrefillAtom handshake.
 */
export interface CrewJumpTarget {
    token: number;
    threadId: string;
    /** Agent run's task id — resolved to its parent message via the subagent map. */
    taskId?: string;
    /** Direct anchor (mission root message) — the fallback when taskId can't resolve. */
    messageId?: string;
}

export const crewJumpAtom = atom<CrewJumpTarget | null>(null);
