import { useCallback } from 'react';
import { useLocation, useNavigate, type To } from 'react-router-dom';

/**
 * "Jumped here from another thread" — the breadcrumb a reference click
 * leaves behind so the destination can offer a way back.
 *
 * A link inside a conversation (reference chip, alma://thread/… card,
 * `alma ref open`) can land the user on a different thread without any
 * deliberate navigation on their part. Once there, nothing said where they
 * came from: the sidebar highlights the new thread, browser-style history is
 * invisible in a hash router. The origin rides in router state (not the URL,
 * so reloads and copied links do not carry it) and only when the jump really
 * crosses threads — opening a message in the thread you are already reading
 * is a scroll, not a jump, and must not grow a "back" control.
 */
export interface ThreadJumpOrigin {
    threadId: string;
}

export interface ThreadJumpState {
    threadJumpFrom: ThreadJumpOrigin;
}

const THREAD_ROUTE = /^\/chat\/([^/?#]+)/;

/** Thread id of a `/chat/:threadId` pathname, else null. */
export function currentThreadIdOf(pathname: string): string | null {
    const match = THREAD_ROUTE.exec(pathname);
    if (!match) return null;
    try {
        return decodeURIComponent(match[1]);
    } catch {
        return match[1];
    }
}

/** Router state for a navigation from `fromPathname` to `toRoute`, or undefined when it is not a cross-thread jump. */
export function threadJumpState(fromPathname: string, toRoute: string): ThreadJumpState | undefined {
    const from = currentThreadIdOf(fromPathname);
    if (!from) return undefined;
    const to = currentThreadIdOf(toRoute);
    if (!to || to === from) return undefined;
    return { threadJumpFrom: { threadId: from } };
}

/** The origin carried by a location's state, if this arrival was a thread jump. */
export function threadJumpOriginOf(state: unknown): ThreadJumpOrigin | null {
    if (!state || typeof state !== 'object') return null;
    const origin = (state as Partial<ThreadJumpState>).threadJumpFrom;
    if (!origin || typeof origin !== 'object' || typeof origin.threadId !== 'string' || !origin.threadId) return null;
    return { threadId: origin.threadId };
}

/**
 * `navigate` that records the thread it left. Use it for every navigation a
 * conversation can trigger by itself; deliberate moves (sidebar, palette)
 * keep the plain `navigate`.
 */
export function useThreadJump() {
    const navigate = useNavigate();
    const location = useLocation();
    return useCallback(
        (to: string) => {
            const state = threadJumpState(location.pathname, to);
            navigate(to as To, state ? { state } : undefined);
        },
        [navigate, location.pathname]
    );
}
