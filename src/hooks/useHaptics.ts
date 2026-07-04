import { useCallback } from 'react';

/**
 * UIKit-style haptic feedback that no-ops on non-iOS platforms.
 *
 * The iOS shim layer (ios/src/electron-shim/install.ts) installs the real
 * `window.almaHaptics`; everywhere else this hook returns no-op callbacks so
 * call sites can fire-and-forget without platform branching.
 */
export function useHaptics() {
    const impact = useCallback((intensity: 'light' | 'medium' | 'heavy' = 'light') => {
        window.almaHaptics?.impact(intensity).catch(() => {});
    }, []);
    const selection = useCallback(() => {
        window.almaHaptics?.selection().catch(() => {});
    }, []);
    const notify = useCallback((kind: 'success' | 'warning' | 'error' = 'success') => {
        window.almaHaptics?.notify(kind).catch(() => {});
    }, []);
    return { impact, selection, notify };
}
