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
