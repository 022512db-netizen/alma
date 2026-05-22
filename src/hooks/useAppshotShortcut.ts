import { useEffect } from 'react';
import { useSetAtom } from 'jotai';
import { appshotPhaseAtom, nextAppshotToken, pendingAppshotAtom } from '@/atoms/appshot';

/**
 * Wire the main-process Appshots IPC channels to renderer state. Mount once
 * at the app root; all chat pages then subscribe to `pendingAppshotAtom`
 * to surface the capture in their composer.
 *
 * IPC topics (defined in electron/services/appshotService.ts):
 *   appshot-shortcut-starting  → phase = 'starting'
 *   appshot-shortcut-fired     → phase = 'success' + payload
 *   appshot-shortcut-failed    → phase = 'failed'  + reason
 */
export function useAppshotShortcut(): void {
    const setPhase = useSetAtom(appshotPhaseAtom);
    const setPending = useSetAtom(pendingAppshotAtom);

    useEffect(() => {
        if (!window.appshots) return;

        const offStarting = window.appshots.onStarting(({ requestId }) => {
            setPhase({ phase: 'starting', requestId });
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
            // Auto-clear after 4s so the status pill goes away on its own.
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
