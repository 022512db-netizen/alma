import type { FileTreeNode } from '@/contexts/artifactWorkspaceContextDef';

export const FILE_FILTER_RESULT_LIMIT = 500;

export interface FilteredFileTree {
    nodes: FileTreeNode[];
    /** Directories that only exist to reveal a matching descendant. */
    autoExpandedPaths: Set<string>;
    matchCount: number;
    isLimited: boolean;
}

// Node paths come from the server's path.join(), so Windows workspaces carry
// backslashes. Matching always happens on the '/'-normalised, lower-cased path.
const normalizedPathCache = new WeakMap<FileTreeNode, string>();

function normalizedPathForMatch(node: FileTreeNode): string {
    let normalized = normalizedPathCache.get(node);
    if (normalized === undefined) {
        normalized = node.path.replace(/\\/g, '/').toLowerCase();
        normalizedPathCache.set(node, normalized);
    }
    return normalized;
}

export function parseFileFilterTokens(query: string): string[] {
    return query
        .trim()
        .toLowerCase()
        .split(/\s+/)
        .map(token => token.replace(/\\/g, '/'))
        .filter(Boolean);
}

/**
 * Build a small, navigable result tree.
 *
 * A matching directory is a result boundary: keep the directory (and its
 * children for explicit expansion), but do not eagerly walk and render its
 * entire subtree. Non-matching ancestors are pruned and auto-expanded only as
 * far as needed to reveal matching descendants.
 */
export function filterFileTree(nodes: FileTreeNode[], tokens: string[], limit = FILE_FILTER_RESULT_LIMIT): FilteredFileTree {
    const autoExpandedPaths = new Set<string>();
    let matchCount = 0;
    let isLimited = false;

    const visit = (candidates: FileTreeNode[]): FileTreeNode[] => {
        const filtered: FileTreeNode[] = [];

        for (const node of candidates) {
            if (isLimited) break;

            const selfMatches = tokens.every(token => normalizedPathForMatch(node).includes(token));
            if (selfMatches) {
                if (matchCount >= limit) {
                    isLimited = true;
                    break;
                }
                matchCount += 1;
                filtered.push(node);
                continue;
            }

            if (node.type !== 'directory') continue;

            const children = visit(node.children ?? []);
            if (children.length > 0) {
                autoExpandedPaths.add(node.path);
                filtered.push({ ...node, children });
            }
        }

        return filtered;
    };

    return {
        nodes: visit(nodes),
        autoExpandedPaths,
        matchCount,
        isLimited,
    };
}

export function collectDirectoryPaths(nodes: FileTreeNode[], into: Set<string> = new Set()): Set<string> {
    for (const node of nodes) {
        if (node.type !== 'directory') continue;
        into.add(node.path);
        if (node.children) collectDirectoryPaths(node.children, into);
    }
    return into;
}
