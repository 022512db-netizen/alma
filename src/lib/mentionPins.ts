import type { MentionTab } from '@/atoms/references';
import type { ComposerReferenceToken } from '@/lib/references/core';

/**
 * Pinned `@` inspector tabs, kept across an app relaunch.
 *
 * Pinning a tab is the person saying "leave this open": the draft that
 * attached it can be sent or edited away and the tab stays. Until now it
 * stayed only for the life of the process — the pins vanished with a restart,
 * an in-app update included (Been). A pin is a decision worth keeping, so the
 * pinned tabs are written here whenever the strip changes and seed the strip
 * on the next launch. Nothing is attached by that: a restored tab is pinned
 * and `attached: false`, exactly the state the tab was left in after a send.
 */

export const MENTION_PINS_STORAGE_KEY = 'alma:mention-pins';
export const MAX_MENTION_PINS = 32;

function isToken(value: unknown): value is ComposerReferenceToken {
    if (!value || typeof value !== 'object') return false;
    const t = value as Record<string, unknown>;
    return typeof t.uri === 'string' && t.uri.length > 0 && typeof t.label === 'string' && typeof t.kind === 'string';
}

/** The pinned tabs a strip should start with, in the order they were pinned. */
export function readPinnedMentionTabs(storage: Storage | null | undefined): MentionTab[] {
    if (!storage) return [];
    try {
        const raw = storage.getItem(MENTION_PINS_STORAGE_KEY);
        const parsed: unknown = raw ? JSON.parse(raw) : [];
        if (!Array.isArray(parsed)) return [];
        const seen = new Set<string>();
        const tabs: MentionTab[] = [];
        for (const item of parsed) {
            if (!isToken(item) || seen.has(item.uri)) continue;
            seen.add(item.uri);
            tabs.push({ token: { uri: item.uri, label: item.label, kind: item.kind }, pinned: true, attached: false });
            if (tabs.length >= MAX_MENTION_PINS) break;
        }
        return tabs;
    } catch {
        return [];
    }
}

/** Remember the pinned subset of a strip. A strip without pins clears the record. */
export function writePinnedMentionTabs(storage: Storage | null | undefined, tabs: readonly MentionTab[]): void {
    if (!storage) return;
    try {
        const pins = tabs
            .filter(t => t.pinned)
            .map(t => t.token)
            .slice(-MAX_MENTION_PINS);
        if (pins.length === 0) storage.removeItem(MENTION_PINS_STORAGE_KEY);
        else storage.setItem(MENTION_PINS_STORAGE_KEY, JSON.stringify(pins));
    } catch {
        // Storage full / unavailable: the pins will not survive this process.
    }
}

/** Same pinned tokens in the same order — the write can be skipped. */
export function samePins(a: readonly MentionTab[], b: readonly MentionTab[]): boolean {
    const pa = a.filter(t => t.pinned);
    const pb = b.filter(t => t.pinned);
    return (
        pa.length === pb.length &&
        pa.every((t, i) => t.token.uri === pb[i].token.uri && t.token.label === pb[i].token.label && t.token.kind === pb[i].token.kind)
    );
}

function localStorageOrNull(): Storage | null {
    try {
        return typeof window !== 'undefined' ? window.localStorage : null;
    } catch {
        return null;
    }
}

/** Initial strip for the process: whatever was pinned when it last ran. */
export function loadPinnedMentionTabs(): MentionTab[] {
    return readPinnedMentionTabs(localStorageOrNull());
}

/** Persist the strip's pins after a change, when the pinned subset actually changed. */
export function persistMentionPins(prev: readonly MentionTab[], next: readonly MentionTab[]): void {
    if (samePins(prev, next)) return;
    writePinnedMentionTabs(localStorageOrNull(), next);
}
