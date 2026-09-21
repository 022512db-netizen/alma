/**
 * Split groups: which threads a conversation last shared the window with.
 *
 * Dropping thread B beside thread A puts the two in a group; dropping C on an
 * edge of either inserts it next to that pane, and so on for as long as the
 * window has room. The group belongs to its threads, not to the window:
 * opening any member brings the whole group back in the same order, and a
 * reload changes nothing. A thread is in at most one group, so dropping it
 * somewhere new moves it there. Closing a pane takes it out; a group left
 * with one pane dissolves.
 */
import { axisOfSide, dropsBefore, normalizeRatios, type ChatSplitAxis, type ChatSplitGroup, type ChatSplitSide } from '@/lib/chatSplit';

export type ChatSplitGroups = readonly ChatSplitGroup[];

export const CHAT_SPLIT_GROUPS_STORAGE_KEY = 'alma:chat-split-groups';
/** The one-partner-per-thread map this replaced; read once and converted. */
const LEGACY_PAIRS_STORAGE_KEY = 'alma:chat-split-pairs';

const AXES: ReadonlySet<string> = new Set<ChatSplitAxis>(['row', 'column']);
const SIDES: ReadonlySet<string> = new Set<ChatSplitSide>(['left', 'right', 'bottom', 'top']);

/** The group `id` belongs to, if any. */
export function groupOf(groups: ChatSplitGroups, id: string): ChatSplitGroup | null {
    if (!id) return null;
    return groups.find(group => group.panes.includes(id)) ?? null;
}

/**
 * Put `id` on `side` of `anchorId`: into the anchor's group next to it, or
 * into a new group of the two. `id` leaves wherever it was first, so a drop
 * inside its own group moves it. Dropping a thread on itself, or where it
 * already sits, changes nothing.
 */
export function insertPane(groups: ChatSplitGroups, anchorId: string, id: string, side: ChatSplitSide): ChatSplitGroups {
    if (!anchorId || !id || anchorId === id) return groups;
    const before = dropsBefore(side);
    const anchorGroup = groupOf(groups, anchorId);
    if (anchorGroup) {
        const anchorAt = anchorGroup.panes.indexOf(anchorId);
        const idAt = anchorGroup.panes.indexOf(id);
        if (idAt !== -1 && idAt === (before ? anchorAt - 1 : anchorAt + 1)) return groups;
    }
    const base = removePane(groups, id);
    const target = groupOf(base, anchorId);
    const panes = target ? [...target.panes] : [anchorId];
    const ratios = target ? normalizeRatios(target.ratios, panes.length) : [1];
    const at = panes.indexOf(anchorId) + (before ? 0 : 1);
    panes.splice(at, 0, id);
    // The newcomer takes an equal share; the others give it up proportionally.
    const share = 1 / panes.length;
    const scaled = ratios.map(r => r * (1 - share));
    scaled.splice(at, 0, share);
    const next: ChatSplitGroup = { axis: target ? target.axis : axisOfSide(side), panes, ratios: scaled };
    return [...base.filter(group => group !== target), next];
}

/** Take `id` out of its group; a group left with one pane dissolves. No-op for a thread in none. */
export function removePane(groups: ChatSplitGroups, id: string): ChatSplitGroups {
    const group = groupOf(groups, id);
    if (!group) return groups;
    const rest = groups.filter(g => g !== group);
    if (group.panes.length <= 2) return rest;
    const at = group.panes.indexOf(id);
    const panes = group.panes.filter(pane => pane !== id);
    const ratios = group.ratios
        ? normalizeRatios(
              group.ratios.filter((_, i) => i !== at),
              panes.length
          )
        : undefined;
    return [...rest, { axis: group.axis, panes, ...(ratios ? { ratios } : {}) }];
}

/** Remember where the dividers rest for the group `memberId` is in. */
export function setGroupRatios(groups: ChatSplitGroups, memberId: string, ratios: readonly number[]): ChatSplitGroups {
    const group = groupOf(groups, memberId);
    if (!group || ratios.length !== group.panes.length) return groups;
    const next = normalizeRatios(ratios, group.panes.length);
    if (group.ratios && group.ratios.length === next.length && group.ratios.every((r, i) => r === next[i])) return groups;
    return groups.map(g => (g === group ? { ...g, ratios: next } : g));
}

function isGroup(value: unknown): value is ChatSplitGroup {
    if (!value || typeof value !== 'object') return false;
    const v = value as Record<string, unknown>;
    if (typeof v.axis !== 'string' || !AXES.has(v.axis)) return false;
    if (!Array.isArray(v.panes) || v.panes.length < 2) return false;
    if (!v.panes.every(pane => typeof pane === 'string' && pane.length > 0)) return false;
    if (new Set(v.panes).size !== v.panes.length) return false;
    if (v.ratios === undefined) return true;
    return Array.isArray(v.ratios) && v.ratios.length === v.panes.length && v.ratios.every(r => typeof r === 'number' && Number.isFinite(r) && r > 0);
}

/** Parse a stored list, dropping malformed groups and any thread's second membership. */
export function parseChatSplitGroups(raw: string | null | undefined): ChatSplitGroups {
    if (!raw) return [];
    let parsed: unknown;
    try {
        parsed = JSON.parse(raw);
    } catch {
        return [];
    }
    if (!Array.isArray(parsed)) return [];
    const seen = new Set<string>();
    const out: ChatSplitGroup[] = [];
    for (const value of parsed) {
        if (!isGroup(value)) continue;
        if (value.panes.some(pane => seen.has(pane))) continue;
        for (const pane of value.panes) seen.add(pane);
        out.push({ axis: value.axis, panes: [...value.panes], ...(value.ratios ? { ratios: [...value.ratios] } : {}) });
    }
    return out;
}

/** Groups from the old two-sided pairing map (`{ [id]: { partnerId, side, ratio? } }`). */
export function groupsFromLegacyPairs(raw: string | null | undefined): ChatSplitGroups {
    if (!raw) return [];
    let parsed: unknown;
    try {
        parsed = JSON.parse(raw);
    } catch {
        return [];
    }
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return [];
    const map = parsed as Record<string, { partnerId?: unknown; side?: unknown; ratio?: unknown }>;
    const seen = new Set<string>();
    const out: ChatSplitGroup[] = [];
    for (const [id, pair] of Object.entries(map)) {
        if (seen.has(id) || !pair || typeof pair !== 'object') continue;
        const { partnerId, side, ratio } = pair;
        if (typeof partnerId !== 'string' || !partnerId || partnerId === id || seen.has(partnerId)) continue;
        if (typeof side !== 'string' || !SIDES.has(side)) continue;
        const panes = dropsBefore(side as ChatSplitSide) ? [partnerId, id] : [id, partnerId];
        const own = typeof ratio === 'number' && ratio > 0 && ratio < 1 ? ratio : undefined;
        const ratios = own === undefined ? undefined : panes[0] === id ? [own, 1 - own] : [1 - own, own];
        seen.add(id);
        seen.add(partnerId);
        out.push({ axis: axisOfSide(side as ChatSplitSide), panes, ...(ratios ? { ratios } : {}) });
    }
    return out;
}

// ---------------------------------------------------------------------------
// Process-wide store over localStorage, subscribable from React.

type Listener = () => void;

export interface ChatSplitGroupStore {
    get(): ChatSplitGroups;
    set(next: ChatSplitGroups): void;
    subscribe(listener: Listener): () => void;
}

export function createChatSplitGroupStore(storage: Storage | null): ChatSplitGroupStore {
    let groups = loadInitial(storage);
    const listeners = new Set<Listener>();
    return {
        get: () => groups,
        set(next) {
            if (next === groups) return;
            groups = next;
            try {
                if (next.length === 0) storage?.removeItem(CHAT_SPLIT_GROUPS_STORAGE_KEY);
                else storage?.setItem(CHAT_SPLIT_GROUPS_STORAGE_KEY, JSON.stringify(next));
            } catch {
                // Storage full or unavailable: the grouping still holds for this session.
            }
            for (const listener of listeners) listener();
        },
        subscribe(listener) {
            listeners.add(listener);
            return () => {
                listeners.delete(listener);
            };
        },
    };
}

function loadInitial(storage: Storage | null): ChatSplitGroups {
    const current = safeRead(storage, CHAT_SPLIT_GROUPS_STORAGE_KEY);
    if (current !== null) return parseChatSplitGroups(current);
    const legacy = safeRead(storage, LEGACY_PAIRS_STORAGE_KEY);
    if (legacy === null) return [];
    const groups = groupsFromLegacyPairs(legacy);
    try {
        if (groups.length > 0) storage?.setItem(CHAT_SPLIT_GROUPS_STORAGE_KEY, JSON.stringify(groups));
        storage?.removeItem(LEGACY_PAIRS_STORAGE_KEY);
    } catch {
        // Converted in memory only; the next write persists it.
    }
    return groups;
}

function safeRead(storage: Storage | null, key: string): string | null {
    try {
        return storage?.getItem(key) ?? null;
    } catch {
        return null;
    }
}

let defaultStore: ChatSplitGroupStore | null = null;
export function getChatSplitGroupStore(): ChatSplitGroupStore {
    if (!defaultStore) {
        let storage: Storage | null = null;
        try {
            storage = typeof window !== 'undefined' ? window.localStorage : null;
        } catch {
            storage = null;
        }
        defaultStore = createChatSplitGroupStore(storage);
    }
    return defaultStore;
}
