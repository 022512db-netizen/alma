// Where Magpie's own connector lands in Alma's providers. Magpie wires
// itself up with POST /api/providers {name: "magpie", type: "openai",
// baseURL: its gateway} and no id, so Alma stored it under a random id
// among the custom ones, while the built-in Magpie card (id "magpie") sat
// beside it unset or holding an older, switched-off record — two Magpie
// rows, one "custom" (Discord: Lifesign). Such a POST now fills the card's
// own record: the one with id "magpie" when there is one, else a new one
// under that id.

import { atMagpieGateway } from './provider-icon';

export const MAGPIE_PROVIDER_ID = 'magpie';

export interface MagpieConnectTarget {
    id: string;
    /** the card's record is already there: update it rather than insert */
    existing: boolean;
}

/** The record a provider POST should land on, or null for an ordinary create. */
export function magpieConnectTarget(
    body: { id?: unknown; type?: unknown; baseURL?: unknown },
    exists: (id: string) => boolean,
): MagpieConnectTarget | null {
    if (typeof body.id === 'string' && body.id.trim()) return null;
    if (body.type !== 'openai' && body.type !== 'custom') return null;
    if (typeof body.baseURL !== 'string' || !atMagpieGateway(body.baseURL)) return null;
    return { id: MAGPIE_PROVIDER_ID, existing: exists(MAGPIE_PROVIDER_ID) };
}
