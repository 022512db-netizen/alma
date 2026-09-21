/**
 * Split trees: how a conversation last shared the window, and with whom.
 *
 * Dropping thread B beside thread A puts the two in a row; dropping C under
 * either turns that pane into a column of two inside the row, and so on for
 * as long as the window has room — an editor's split layout, remembered per
 * thread. The tree belongs to its threads, not to the window: opening any
 * member brings the whole layout back, and a reload changes nothing. A
 * thread is in at most one tree, so dropping it somewhere new moves it.
 * Closing a pane takes it out; a container left with one child collapses
 * into its parent, and a tree left with one pane dissolves.
 */
import {
    axisOfSide,
    dropsBefore,
    isSplitBranch,
    leavesOf,
    normalizeRatios,
    type ChatSplitAxis,
    type ChatSplitBranch,
    type ChatSplitNode,
    type ChatSplitSide,
} from '@/lib/chatSplit';

export type ChatSplitTrees = readonly ChatSplitBranch[];
/** Child indices from a tree's root down to a branch; `[]` is the root. */
export type ChatSplitPath = readonly number[];

export const CHAT_SPLIT_TREES_STORAGE_KEY = 'alma:chat-split-trees';
/** The single-axis group list this replaced; read once and converted. */
const FLAT_GROUPS_STORAGE_KEY = 'alma:chat-split-groups';
/** The one-partner-per-thread map before that; read once and converted. */
const LEGACY_PAIRS_STORAGE_KEY = 'alma:chat-split-pairs';

const AXES: ReadonlySet<string> = new Set<ChatSplitAxis>(['row', 'column']);
const SIDES: ReadonlySet<string> = new Set<ChatSplitSide>(['left', 'right', 'bottom', 'top']);

/** The tree `id` is a pane of, if any. */
export function treeOf(trees: ChatSplitTrees, id: string): ChatSplitBranch | null {
    if (!id) return null;
    return trees.find(tree => leavesOf(tree).includes(id)) ?? null;
}

/** The branch at `path` in `tree`, or null off the tree. */
export function branchAt(tree: ChatSplitBranch, path: ChatSplitPath): ChatSplitBranch | null {
    let node: ChatSplitNode = tree;
    for (const index of path) {
        if (!isSplitBranch(node)) return null;
        const child: ChatSplitNode | undefined = node.children[index];
        if (child === undefined) return null;
        node = child;
    }
    return isSplitBranch(node) ? node : null;
}

/** The innermost branch holding pane `id`: the branch, its path, and the pane's index in it. */
export function containerOf(tree: ChatSplitBranch, id: string): { branch: ChatSplitBranch; path: number[]; index: number } | null {
    const walk = (branch: ChatSplitBranch, path: number[]): ReturnType<typeof containerOf> => {
        for (let index = 0; index < branch.children.length; index++) {
            const child = branch.children[index];
            if (child === id) return { branch, path, index };
            if (isSplitBranch(child)) {
                const found = walk(child, [...path, index]);
                if (found) return found;
            }
        }
        return null;
    };
    return walk(tree, []);
}

/**
 * Put `id` on `side` of `anchorId`. When the anchor's container already
 * lines up that way, `id` goes in next to it; otherwise the anchor's slot
 * becomes a container of the two, turned the other way. A thread in no tree
 * gets a tree of the pair. `id` leaves wherever it was first, so a drop
 * inside its own tree moves it. Dropping a thread on itself, or where it
 * already sits, changes nothing.
 */
export function insertPane(trees: ChatSplitTrees, anchorId: string, id: string, side: ChatSplitSide): ChatSplitTrees {
    if (!anchorId || !id || anchorId === id) return trees;
    const axis = axisOfSide(side);
    const before = dropsBefore(side);
    const current = treeOf(trees, anchorId);
    if (current) {
        const at = containerOf(current, anchorId);
        if (at && at.branch.axis === axis && at.branch.children[before ? at.index - 1 : at.index + 1] === id) return trees;
    }
    const base = removePane(trees, id);
    const tree = treeOf(base, anchorId);
    const pair = (): ChatSplitBranch => ({ axis, children: before ? [id, anchorId] : [anchorId, id], ratios: [0.5, 0.5] });
    if (!tree) return [...base, pair()];
    const at = containerOf(tree, anchorId);
    if (!at) return base;
    const next =
        at.branch.axis === axis
            ? replaceBranch(tree, at.path, branch => withChild(branch, at.index + (before ? 0 : 1), id))
            : replaceBranch(tree, at.path, branch => ({ ...branch, children: branch.children.map((child, i) => (i === at.index ? pair() : child)) }));
    return [...base.filter(t => t !== tree), next];
}

/**
 * Take `id` out of its tree. Its container closes up around the gap; one
 * left with a single child hands that child to its own parent, and a tree
 * left with a single pane dissolves. No-op for a thread in none.
 */
export function removePane(trees: ChatSplitTrees, id: string): ChatSplitTrees {
    const tree = treeOf(trees, id);
    if (!tree) return trees;
    const rest = trees.filter(t => t !== tree);
    const pruned = prune(tree, id);
    return pruned !== null && isSplitBranch(pruned) ? [...rest, pruned] : rest;
}

/** Remember where the dividers of the branch at `path` rest, in the tree `memberId` is in. */
export function setBranchRatios(trees: ChatSplitTrees, memberId: string, path: ChatSplitPath, ratios: readonly number[]): ChatSplitTrees {
    const tree = treeOf(trees, memberId);
    const branch = tree && branchAt(tree, path);
    if (!tree || !branch || ratios.length !== branch.children.length) return trees;
    const next = normalizeRatios(ratios, branch.children.length);
    if (branch.ratios && branch.ratios.length === next.length && branch.ratios.every((r, i) => r === next[i])) return trees;
    return trees.map(t => (t === tree ? replaceBranch(tree, path, b => ({ ...b, ratios: next })) : t));
}

/** `tree` with the branch at `path` replaced by `update(branch)`. */
function replaceBranch(tree: ChatSplitBranch, path: ChatSplitPath, update: (branch: ChatSplitBranch) => ChatSplitBranch): ChatSplitBranch {
    if (path.length === 0) return update(tree);
    const [index, ...rest] = path;
    const child = tree.children[index];
    if (child === undefined || !isSplitBranch(child)) return tree;
    return { ...tree, children: tree.children.map((c, i) => (i === index ? replaceBranch(child, rest, update) : c)) };
}

/** `branch` with `node` inserted at `at`, taking an equal share the others give up proportionally. */
function withChild(branch: ChatSplitBranch, at: number, node: ChatSplitNode): ChatSplitBranch {
    const children = [...branch.children];
    const ratios = normalizeRatios(branch.ratios, children.length);
    children.splice(at, 0, node);
    const share = 1 / children.length;
    const scaled = ratios.map(r => r * (1 - share));
    scaled.splice(at, 0, share);
    return { axis: branch.axis, children, ratios: scaled };
}

/**
 * `node` without pane `id`: null for the pane itself, a branch closed up
 * around the gap, or — for a branch left with one child — that child, which
 * merges into its new parent when the two line up the same way.
 */
function prune(node: ChatSplitNode, id: string): ChatSplitNode | null {
    if (!isSplitBranch(node)) return node === id ? null : node;
    const ratios = normalizeRatios(node.ratios, node.children.length);
    const kept: ChatSplitNode[] = [];
    const keptRatios: number[] = [];
    node.children.forEach((child, i) => {
        const next = prune(child, id);
        if (next === null) return;
        if (isSplitBranch(next) && next.axis === node.axis) {
            // A collapsed grandchild lined up our way joins us, keeping its slot's share between its children.
            const inner = normalizeRatios(next.ratios, next.children.length);
            next.children.forEach((grandchild, j) => {
                kept.push(grandchild);
                keptRatios.push(ratios[i] * inner[j]);
            });
            return;
        }
        kept.push(next);
        keptRatios.push(ratios[i]);
    });
    if (kept.length === 0) return null;
    if (kept.length === 1) return kept[0];
    return { axis: node.axis, children: kept, ratios: normalizeRatios(keptRatios, kept.length) };
}

function isBranch(value: unknown, parentAxis: ChatSplitAxis | null): value is ChatSplitBranch {
    if (!value || typeof value !== 'object') return false;
    const v = value as Record<string, unknown>;
    if (typeof v.axis !== 'string' || !AXES.has(v.axis) || v.axis === parentAxis) return false;
    if (!Array.isArray(v.children) || v.children.length < 2) return false;
    if (!v.children.every(child => (typeof child === 'string' && child.length > 0) || isBranch(child, v.axis as ChatSplitAxis))) return false;
    if (v.ratios === undefined) return true;
    return Array.isArray(v.ratios) && v.ratios.length === v.children.length && v.ratios.every(r => typeof r === 'number' && Number.isFinite(r) && r > 0);
}

function cloneBranch(branch: ChatSplitBranch): ChatSplitBranch {
    return {
        axis: branch.axis,
        children: branch.children.map(child => (isSplitBranch(child) ? cloneBranch(child) : child)),
        ...(branch.ratios ? { ratios: [...branch.ratios] } : {}),
    };
}

/** The well-formed trees among `values`, minus any that repeat a thread already placed. */
function collectTrees(values: unknown[]): ChatSplitTrees {
    const seen = new Set<string>();
    const out: ChatSplitBranch[] = [];
    for (const value of values) {
        if (!isBranch(value, null)) continue;
        const leaves = leavesOf(value);
        if (new Set(leaves).size !== leaves.length || leaves.some(leaf => seen.has(leaf))) continue;
        for (const leaf of leaves) seen.add(leaf);
        out.push(cloneBranch(value));
    }
    return out;
}

/** Parse a stored list, dropping malformed trees and any thread's second membership. */
export function parseChatSplitTrees(raw: string | null | undefined): ChatSplitTrees {
    return collectTrees(parseArray(raw));
}

/** Trees from the flat single-axis groups (`[{ axis, panes, ratios? }]`) that came before. */
export function treesFromFlatGroups(raw: string | null | undefined): ChatSplitTrees {
    return collectTrees(
        parseArray(raw).map(value => {
            if (!value || typeof value !== 'object') return null;
            const { axis, panes, ratios } = value as Record<string, unknown>;
            return { axis, children: panes, ...(ratios === undefined ? {} : { ratios }) };
        })
    );
}

/** Trees from the old two-sided pairing map (`{ [id]: { partnerId, side, ratio? } }`). */
export function treesFromLegacyPairs(raw: string | null | undefined): ChatSplitTrees {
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
    const out: ChatSplitBranch[] = [];
    for (const [id, pair] of Object.entries(map)) {
        if (seen.has(id) || !pair || typeof pair !== 'object') continue;
        const { partnerId, side, ratio } = pair;
        if (typeof partnerId !== 'string' || !partnerId || partnerId === id || seen.has(partnerId)) continue;
        if (typeof side !== 'string' || !SIDES.has(side)) continue;
        const children = dropsBefore(side as ChatSplitSide) ? [partnerId, id] : [id, partnerId];
        const own = typeof ratio === 'number' && ratio > 0 && ratio < 1 ? ratio : undefined;
        const ratios = own === undefined ? undefined : children[0] === id ? [own, 1 - own] : [1 - own, own];
        seen.add(id);
        seen.add(partnerId);
        out.push({ axis: axisOfSide(side as ChatSplitSide), children, ...(ratios ? { ratios } : {}) });
    }
    return out;
}

function parseArray(raw: string | null | undefined): unknown[] {
    if (!raw) return [];
    try {
        const parsed: unknown = JSON.parse(raw);
        return Array.isArray(parsed) ? parsed : [];
    } catch {
        return [];
    }
}

// ---------------------------------------------------------------------------
// Process-wide store over localStorage, subscribable from React.

type Listener = () => void;

export interface ChatSplitTreeStore {
    get(): ChatSplitTrees;
    set(next: ChatSplitTrees): void;
    subscribe(listener: Listener): () => void;
}

export function createChatSplitTreeStore(storage: Storage | null): ChatSplitTreeStore {
    let trees = loadInitial(storage);
    const listeners = new Set<Listener>();
    return {
        get: () => trees,
        set(next) {
            if (next === trees) return;
            trees = next;
            try {
                if (next.length === 0) storage?.removeItem(CHAT_SPLIT_TREES_STORAGE_KEY);
                else storage?.setItem(CHAT_SPLIT_TREES_STORAGE_KEY, JSON.stringify(next));
            } catch {
                // Storage full or unavailable: the layout still holds for this session.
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

function loadInitial(storage: Storage | null): ChatSplitTrees {
    const current = safeRead(storage, CHAT_SPLIT_TREES_STORAGE_KEY);
    if (current !== null) return parseChatSplitTrees(current);
    const flat = safeRead(storage, FLAT_GROUPS_STORAGE_KEY);
    const legacy = flat === null ? safeRead(storage, LEGACY_PAIRS_STORAGE_KEY) : null;
    if (flat === null && legacy === null) return [];
    const trees = flat !== null ? treesFromFlatGroups(flat) : treesFromLegacyPairs(legacy);
    try {
        if (trees.length > 0) storage?.setItem(CHAT_SPLIT_TREES_STORAGE_KEY, JSON.stringify(trees));
        storage?.removeItem(FLAT_GROUPS_STORAGE_KEY);
        storage?.removeItem(LEGACY_PAIRS_STORAGE_KEY);
    } catch {
        // Converted in memory only; the next write persists it.
    }
    return trees;
}

function safeRead(storage: Storage | null, key: string): string | null {
    try {
        return storage?.getItem(key) ?? null;
    } catch {
        return null;
    }
}

let defaultStore: ChatSplitTreeStore | null = null;
export function getChatSplitTreeStore(): ChatSplitTreeStore {
    if (!defaultStore) {
        let storage: Storage | null = null;
        try {
            storage = typeof window !== 'undefined' ? window.localStorage : null;
        } catch {
            storage = null;
        }
        defaultStore = createChatSplitTreeStore(storage);
    }
    return defaultStore;
}
