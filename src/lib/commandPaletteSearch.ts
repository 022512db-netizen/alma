import type { FileTreeNode } from '@/services/workspaceApiClient';

// ---------------------------------------------------------------------------
// Recent searches — the queries that led somewhere, newest first
// ---------------------------------------------------------------------------

const RECENT_KEY = 'alma:command-palette-recent-queries';
const RECENT_MAX = 6;

export function loadRecentQueries(): string[] {
    try {
        const raw = JSON.parse(localStorage.getItem(RECENT_KEY) ?? '[]');
        return Array.isArray(raw) ? raw.filter((q): q is string => typeof q === 'string' && q.trim().length > 0).slice(0, RECENT_MAX) : [];
    } catch {
        // Storage unavailable or corrupt: start with no history
        return [];
    }
}

function saveRecentQueries(queries: string[]): string[] {
    try {
        localStorage.setItem(RECENT_KEY, JSON.stringify(queries));
    } catch {
        // Storage unavailable: history just isn't kept this session
    }
    return queries;
}

/** Record a query the user acted on. Case-insensitive duplicates move to the top. */
export function rememberQuery(query: string): string[] {
    const q = query.trim();
    if (q.length < 2) return loadRecentQueries();
    const rest = loadRecentQueries().filter(r => r.toLowerCase() !== q.toLowerCase());
    return saveRecentQueries([q, ...rest].slice(0, RECENT_MAX));
}

export function forgetQuery(query: string): string[] {
    return saveRecentQueries(loadRecentQueries().filter(r => r !== query));
}

// ---------------------------------------------------------------------------
// Project files — matched against the loaded workspace tree
// ---------------------------------------------------------------------------

export interface FileMatch {
    path: string;
    name: string;
    /** Parent directory, workspace-relative ('' at the root). */
    dir: string;
}

/**
 * Files whose relative path contains every whitespace-separated term.
 * Ranked: exact name, then name prefix, then name contains the first term,
 * then path-only matches; shorter paths first within a rank.
 */
export function matchProjectFiles(tree: FileTreeNode[], query: string, limit = 8): FileMatch[] {
    const terms = query.toLowerCase().split(/\s+/).filter(Boolean);
    if (terms.length === 0) return [];
    const first = terms[0];
    const scored: { match: FileMatch; rank: number }[] = [];
    const walk = (nodes: FileTreeNode[]) => {
        for (const node of nodes) {
            if (node.type === 'directory') {
                if (node.children) walk(node.children);
                continue;
            }
            const rel = node.path.replace(/\\/g, '/');
            const lower = rel.toLowerCase();
            if (!terms.every(t => lower.includes(t))) continue;
            const name = node.name.toLowerCase();
            const rank = name === first ? 0 : name.startsWith(first) ? 1 : name.includes(first) ? 2 : 3;
            const slash = rel.lastIndexOf('/');
            scored.push({ match: { path: node.path, name: node.name, dir: slash > 0 ? rel.slice(0, slash) : '' }, rank });
        }
    };
    walk(tree);
    scored.sort((a, b) => a.rank - b.rank || a.match.path.length - b.match.path.length);
    return scored.slice(0, limit).map(s => s.match);
}
