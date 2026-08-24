/**
 * A goal or loop set from the main page, before any thread exists.
 *
 * The goal control reads its thread from the route, so on the main page there
 * was nothing to attach to and the control simply hid itself — the feature was
 * unreachable exactly where a new piece of work usually starts. The intent is
 * held here instead and applied the moment the first message mints a thread.
 *
 * Module state, not a store: it is a single hand-off that lives for one
 * navigation, and it is CONSUMED (cleared) on read so a stale goal can never
 * leak into a later thread.
 */
export interface PendingGoal {
    kind: 'goal' | 'loop';
    text: string;
    model?: string;
}

let pending: PendingGoal | null = null;

export function setPendingGoal(next: PendingGoal | null): void {
    pending = next;
}

/** Peek without consuming — for the composer's own "already set" affordance. */
export function peekPendingGoal(): PendingGoal | null {
    return pending;
}

/** Read and clear. The caller owns applying it to the new thread. */
export function takePendingGoal(): PendingGoal | null {
    const value = pending;
    pending = null;
    return value;
}
