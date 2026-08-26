/**
 * The rules that decide what the `@` inspector shows.
 *
 * Kept pure and apart from the components so the lifecycle can be asserted
 * directly: which tabs exist, which one is in front, and what survives a send.
 * The whole point of the page is that a tab PROVES an object is attached to
 * the draft, so the arithmetic of that proof should not live inside a render.
 */
import type { ComposerReferenceToken } from '@/lib/references/core';
import type { MentionTab } from '@/atoms/references';

/**
 * Reconcile the open tabs against the draft's current tokens.
 *
 * Attaching a reference opens a tab; deleting it from the draft closes the
 * tab, because a tab that outlived its token would claim an attachment the
 * message no longer has. A pinned tab is the exception: the user asked to keep
 * reading it, and reading is not referencing.
 */
export function reconcileMentionTabs(open: MentionTab[], tokens: ComposerReferenceToken[]): MentionTab[] {
    const live = new Map(tokens.map(t => [t.uri, t]));
    const kept = open.filter(tab => tab.pinned || live.has(tab.token.uri));
    const seen = new Set(kept.map(tab => tab.token.uri));
    // New tokens join at the end: newest attached is newest tab, like a browser.
    const added = tokens.filter(t => !seen.has(t.uri)).map(token => ({ token, pinned: false }));
    return [...kept, ...added];
}

/** The tab to show: the requested one if it still exists, else the newest. */
export function resolveActiveMention(tabs: MentionTab[], requested: string | null): string | null {
    if (!tabs.length) return null;
    if (requested && tabs.some(t => t.token.uri === requested)) return requested;
    return tabs[tabs.length - 1].token.uri;
}

/**
 * What survives sending. An unpinned tab described THIS draft and goes with it;
 * pinning is the user saying "leave this open", and it never means the object
 * keeps riding along in later turns — referencing it again is a fresh act.
 */
export function tabsAfterSend(tabs: MentionTab[]): MentionTab[] {
    return tabs.filter(tab => tab.pinned);
}
