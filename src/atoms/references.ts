import { atom, type SetStateAction } from 'jotai';
import type { ComposerReferenceToken } from '@/lib/references/core';
import { loadPinnedMentionTabs, persistMentionPins } from '@/lib/mentionPins';

/**
 * Handoff channel for "reference this" affordances (message action bar,
 * selection popover, artifact file tree…): whoever owns the active composer
 * consumes the request once, inserts `@label ` at the caret and registers the
 * token. `nonce` disambiguates two identical requests in a row.
 */
export interface PendingReferenceInsert {
    token: ComposerReferenceToken;
    /**
     * Further tokens laid down after `token` in the same pass (the 参考 tray's
     * multi-select). One request, not one per token: the composer's insert
     * reads the draft through refs, so back-to-back requests would each see
     * the pre-insert draft and clobber one another.
     */
    extraTokens?: ComposerReferenceToken[];
    /**
     * Leave focus where it is instead of moving it into the composer. The
     * 参考 tray inserts while staying open: the composer taking focus reads as
     * focus-outside to the modal dialog, which closes it under the user.
     */
    keepFocus?: boolean;
    nonce: number;
    /**
     * Send `submitPrompt` + the token as a message right away instead of
     * leaving the token in the draft (the selection toolbar's custom actions).
     * A non-empty draft is never sent on the user's behalf: the composer then
     * only inserts, and the user presses Enter.
     */
    submitPrompt?: string;
}

export const pendingReferenceInsertAtom = atom<PendingReferenceInsert | null>(null);

let nonce = 0;
export function makeReferenceInsert(
    token: ComposerReferenceToken,
    options?: { submitPrompt?: string; extraTokens?: ComposerReferenceToken[]; keepFocus?: boolean }
): PendingReferenceInsert {
    nonce += 1;
    return { token, nonce, submitPrompt: options?.submitPrompt, extraTokens: options?.extraTokens, keepFocus: options?.keepFocus };
}

/**
 * A finished message handed to the active composer to send as the user's
 * (the selection toolbar's quick actions: the prompt with the selected text
 * quoted under it). Nothing is attached or persisted for it — a quick
 * question should not leave a snippet object behind every time. Like the
 * insert above, a non-empty draft is never sent over: the text then lands
 * under the draft for the user to send.
 */
export interface PendingComposerSend {
    text: string;
    nonce: number;
}

export const pendingComposerSendAtom = atom<PendingComposerSend | null>(null);

export function makeComposerSend(text: string): PendingComposerSend {
    nonce += 1;
    return { text, nonce };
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
    /**
     * The token is in the draft right now. Such a tab is held open by the
     * draft, not by the user: closing it from the strip would only have the
     * next reconcile open it again, so the strip offers no close for it — the
     * draft's `@` is the thing to delete. It is false for a pinned tab whose
     * token is gone (or was sent), and for a reading tab.
     */
    attached: boolean;
}

/** A bare `@` opens the (empty) page; it closes again if nothing is chosen. */
export const mentionArmedAtom = atom(false);

/**
 * Attached objects, in the order they were attached. Starts with the tabs that
 * were pinned when the app last ran, and writes the pinned subset back on every
 * change, so a pin outlives the process (lib/mentionPins.ts).
 */
const mentionTabsBaseAtom = atom<MentionTab[]>(loadPinnedMentionTabs());
export const mentionTabsAtom = atom(
    get => get(mentionTabsBaseAtom),
    (get, set, update: SetStateAction<MentionTab[]>) => {
        const prev = get(mentionTabsBaseAtom);
        const next = typeof update === 'function' ? update(prev) : update;
        if (next === prev) return;
        set(mentionTabsBaseAtom, next);
        persistMentionPins(prev, next);
    }
);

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
