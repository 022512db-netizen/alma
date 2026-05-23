import { useEffect, useRef } from 'react';
import { useSetAtom } from 'jotai';
import { useLocation, useNavigate } from 'react-router-dom';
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
 * Routing: by default appshots open a NEW chat thread (matches Codex's
 * dedicated hotkey window). If the user has set appshots.target = 'current'
 * AND a thread is already open, the shot drops into that thread instead.
 */
export function useAppshotShortcut(): void {
    const setPhase = useSetAtom(appshotPhaseAtom);
    const setPending = useSetAtom(pendingAppshotAtom);
    const navigate = useNavigate();
    const location = useLocation();
    const { settings } = useSettings();
    // Keep latest target/location in refs so the once-per-mount IPC listeners
    // don't have to be rebuilt every time either changes.
    const targetRef = useRef<'new' | 'current'>('new');
    const locationRef = useRef(location);
    targetRef.current = settings?.appshots?.target ?? 'new';
    locationRef.current = location;

    useEffect(() => {
        if (!window.appshots) return;

        const offStarting = window.appshots.onStarting(({ requestId }) => {
            setPhase({ phase: 'starting', requestId });
        });
        const offFired = window.appshots.onFired(({ requestId, capture }) => {
            setPhase({ phase: 'success', requestId });
            // If routing target is 'new' and we're currently inside a
            // specific thread, hop to the new-chat hero first so the
            // shot lands on Main.tsx (which creates a fresh thread on
            // submit) rather than appending to whichever conversation
            // happened to be open. Same idea as Codex's hotkey window.
            const target = targetRef.current;
            const path = locationRef.current?.pathname ?? '';
            if (target === 'new' && path.startsWith('/chat/')) {
                navigate('/');
            }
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
    }, [setPhase, setPending, navigate]);
}
