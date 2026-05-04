/**
 * usePermissions — single source of truth for the OS permission checklist
 * displayed in the onboarding-style PermissionsScreen and Settings.
 *
 * Listens to the live broadcast piped from main (`permissions:status-changed`)
 * so the UI reacts the instant the user flips a toggle in System Settings.
 * Also re-fetches on window focus / tab visibility change as a belt-and-
 * suspenders fallback — the broadcast already covers it but a window that
 * was hidden during the flip will catch up immediately on return.
 */

import { useCallback, useEffect, useMemo, useState } from 'react';

export type PermissionKey = 'accessibility' | 'screen_recording';

export interface PermissionItem {
    key: PermissionKey;
    label: string;
    description: string;
    granted: boolean;
    actionable: boolean;
    actionLabel?: string;
    required: boolean;
}

export interface PlatformPermissions {
    platform: string;
    supported: boolean;
    items: PermissionItem[];
}

interface UsePermissionsResult {
    permissions: PlatformPermissions | null;
    loading: boolean;
    /** Convenience: every required permission is granted (or none required). */
    allGranted: boolean;
    /** Trigger the request flow for one item — opens System Settings. */
    requestPermission: (item: PermissionItem) => Promise<void>;
    refresh: () => Promise<void>;
}

export function usePermissions(): UsePermissionsResult {
    const [permissions, setPermissions] = useState<PlatformPermissions | null>(null);
    const [loading, setLoading] = useState(true);

    const refresh = useCallback(async () => {
        if (!window.permissions) {
            setLoading(false);
            return;
        }
        try {
            const next = await window.permissions.getAll();
            setPermissions(next);
        } catch (err) {
            console.error('[usePermissions] refresh failed', err);
        } finally {
            setLoading(false);
        }
    }, []);

    // Initial fetch + live subscription.
    useEffect(() => {
        let active = true;
        refresh();
        const off = window.permissions?.onStatusChanged(perms => {
            if (active) setPermissions(perms);
        });
        return () => {
            active = false;
            off?.();
        };
    }, [refresh]);

    // Belt-and-suspenders: re-poll when the window regains focus or the tab
    // becomes visible again. The user typically flips a permission toggle
    // *while* our window is in the background, so this is exactly when the
    // catch-up matters.
    useEffect(() => {
        const onFocus = () => {
            void refresh();
        };
        const onVisible = () => {
            if (document.visibilityState === 'visible') void refresh();
        };
        window.addEventListener('focus', onFocus);
        document.addEventListener('visibilitychange', onVisible);
        return () => {
            window.removeEventListener('focus', onFocus);
            document.removeEventListener('visibilitychange', onVisible);
        };
    }, [refresh]);

    const requestPermission = useCallback(async (item: PermissionItem) => {
        if (!window.permissions) return;
        try {
            const next = await window.permissions.request(item.key);
            setPermissions(next);
        } catch (err) {
            console.error('[usePermissions] request failed', err);
        }
    }, []);

    const allGranted = useMemo(() => {
        if (!permissions) return false;
        const required = permissions.items.filter(i => i.required);
        if (required.length === 0) return true;
        return required.every(i => i.granted);
    }, [permissions]);

    return { permissions, loading, allGranted, requestPermission, refresh };
}
