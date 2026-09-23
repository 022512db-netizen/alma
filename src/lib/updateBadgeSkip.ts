import { useSyncExternalStore } from 'react';

/**
 * "Skip this version" for the sidebar update badge. The badge stayed on screen
 * for as long as an update existed, so people who were not ready to update had
 * no way to clear it. Skipping stores the version; the badge comes back only
 * when a different (newer) version is offered. The About page still lists it.
 */
const KEY = 'alma-update-badge-skipped-version';
const listeners = new Set<() => void>();

function read(): string | null {
    try {
        return localStorage.getItem(KEY);
    } catch {
        // Storage unavailable: nothing is skipped, the badge simply shows.
        return null;
    }
}

let skipped = read();

export function skipUpdateVersion(version: string | undefined) {
    if (!version) return;
    skipped = version;
    try {
        localStorage.setItem(KEY, version);
    } catch {
        // Not persisted: the skip still holds for this session.
    }
    listeners.forEach(fn => fn());
}

function subscribe(fn: () => void) {
    listeners.add(fn);
    return () => listeners.delete(fn);
}

const getSnapshot = () => skipped;

export function useSkippedUpdateVersion(): string | null {
    return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}

/** Whether the sidebar badge should show for this status. */
export function isUpdateBadgeVisible(status: { status: string; version?: string } | null | undefined, skippedVersion: string | null): boolean {
    if (status?.status !== 'update-available' && status?.status !== 'update-downloaded') return false;
    return !status.version || status.version !== skippedVersion;
}
