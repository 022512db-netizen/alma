import { useEffect, useRef } from 'react';
import { useSetAtom } from 'jotai';
import { appshotPhaseAtom, nextAppshotToken, pendingAppshotAtom } from '@/atoms/appshot';
import { useSettings } from '@/hooks';

/**
 * Wire the main-process Appshots IPC channels to renderer state. Mount once
 * at the app root; all chat pages then subscribe to `pendingAppshotAtom`
 * to surface the capture in their composer.
 *
 * IPC topics (defined in electron/services/appshotService.ts):
 *   appshot-shortcut-starting  → phase = 'starting'
 *   appshot-shortcut-fired     → phase = 'success' + payload
 *   appshot-shortcut-failed    → phase = 'failed'  + reason
 *
 * Routing: by default appshots drop into the currently-open chat thread
 * (most users want to keep the conversation going about the same window).
 * If the user has set appshots.target = 'new', the hook hops to the
 * new-chat hero at '/' before pushing the capture so a fresh thread is
 * started — that's the Codex-style dedicated-hotkey-window experience.
 */
/** Read the current route from the hash router URL ('#/chat/<id>' → '/chat/<id>'). */
function currentRoutePath(): string {
    const h = typeof window !== 'undefined' ? window.location.hash : '';
    if (!h) return '/';
    const stripped = h.startsWith('#') ? h.slice(1) : h;
    return stripped || '/';
}

/** Hop the hash router to '/'. The hashchange event drives react-router-dom. */
function navigateToHashRoot(): void {
    if (typeof window === 'undefined') return;
    if (currentRoutePath() === '/') return;
    window.location.hash = '/';
}

export function useAppshotShortcut(): void {
    const setPhase = useSetAtom(appshotPhaseAtom);
    const setPending = useSetAtom(pendingAppshotAtom);
    const { settings } = useSettings();
    // Keep latest target in a ref so the once-per-mount IPC listeners
    // don't have to be rebuilt every time it changes. We deliberately
    // *don't* use useNavigate/useLocation here because this hook mounts
    // in AppContent which renders the <HashRouter> — so it sits one
    // level above the router context. Driving the hash directly works
    // for HashRouter and avoids the "useNavigate may only be used inside
    // a Router" runtime error.
    const targetRef = useRef<'new' | 'current'>('current');
    targetRef.current = settings?.appshots?.target ?? 'current';

    useEffect(() => {
        if (!window.appshots) return;

        const offStarting = window.appshots.onStarting(({ requestId }) => {
            setPhase({ phase: 'starting', requestId });
            // Hop to the new-chat hero as EARLY as possible — before the
            // daemon even finishes capturing — so that by the time the
            // main process measures the dest frame the composer on '/'
            // is already mounted in its final position.
            const target = targetRef.current;
            const path = currentRoutePath();
            if (target === 'new' && path.startsWith('/chat/')) {
                navigateToHashRoot();
            }
        });
        const offFired = window.appshots.onFired(({ requestId, capture }) => {
            setPhase({ phase: 'success', requestId });
            setPending({
                requestId,
                imagePath: capture.imagePath,
                width: capture.width,
                height: capture.height,
                scaleFactor: capture.scaleFactor,
                axText: capture.axText,
                app: {
                    bundleIdentifier: capture.app.bundleIdentifier,
                    name: capture.app.name,
                    pid: capture.app.pid,
                    windowId: capture.app.windowId,
                    windowTitle: capture.app.windowTitle,
                    windowFrame: capture.app.windowFrame,
                    iconDataURL: capture.app.iconDataURL,
                },
                token: nextAppshotToken(),
            });
        });
        const offFailed = window.appshots.onFailed(({ requestId, reason }) => {
            setPhase({ phase: 'failed', requestId, reason });
            window.setTimeout(() => {
                setPhase(prev => (prev.requestId === requestId ? { phase: 'idle', requestId: null } : prev));
            }, 4000);
        });

        return () => {
            offStarting();
            offFired();
            offFailed();
        };
    }, [setPhase, setPending]);
}
