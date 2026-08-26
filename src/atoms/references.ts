import { atom } from 'jotai';
import type { ComposerReferenceToken } from '@/lib/references/core';

/**
 * Handoff channel for "reference this" affordances (message action bar,
 * selection popover, artifact file tree…): whoever owns the active composer
 * consumes the request once, inserts `@label ` at the caret and registers the
 * token. `nonce` disambiguates two identical requests in a row.
 */
export interface PendingReferenceInsert {
    token: ComposerReferenceToken;
    nonce: number;
}

export const pendingReferenceInsertAtom = atom<PendingReferenceInsert | null>(null);

let nonce = 0;
export function makeReferenceInsert(token: ComposerReferenceToken): PendingReferenceInsert {
    nonce += 1;
    return { token, nonce };
}

/**
 * The `@` inspector: a rail page that exists only while the composer has
 * something to inspect.
 *
 * The picker's job is FINDING an object; this page's job is showing one that
 * has actually been attached. So browsing candidates changes nothing here —
 * a tab appears only when a reference is really inserted into the draft, which
 * makes the tab itself the proof that the object entered the message.
 */
export interface MentionTab {
    token: ComposerReferenceToken;
    /** Survives sending, and survives the token being deleted from the draft. */
    pinned: boolean;
}

/** A bare `@` opens the (empty) page; it closes again if nothing is chosen. */
export const mentionArmedAtom = atom(false);

/** Attached objects, in the order they were attached. */
export const mentionTabsAtom = atom<MentionTab[]>([]);

/** Which tab is showing. Null falls back to the last one. */
export const activeMentionUriAtom = atom<string | null>(null);

/**
 * A reference opened from a SENT message: readable, but attached to nothing.
 * It is not a draft token, so it can never be mistaken for one — clicking the
 * conversation puts it away again, and only pinning turns it into a tab that
 * stays.
 */
export const ephemeralMentionAtom = atom<ComposerReferenceToken | null>(null);

/** The page exists while something armed it, something is attached, or something is being read. */
export const mentionPageVisibleAtom = atom(get => get(mentionArmedAtom) || get(mentionTabsAtom).length > 0 || get(ephemeralMentionAtom) !== null);
