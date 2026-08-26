import type { FileTreeNode } from '@/contexts/artifactWorkspaceContextDef';

// Resolves a bare file reference that appears in assistant markdown text (usually
// an inline-code pill like `01-report.md`, `outputs/data.csv`, or `src/foo.ts:42`)
// to an actual file in the thread workspace. Only references that match a real
// file in the loaded file tree become clickable — this is what keeps ordinary
// inline code (`npm install`, `const x = 1`) from turning into bogus links.

export interface ResolvedFileReference {
    /** Path to pass to selectFile: workspace-relative, or absolute for an external file. */
    relPath: string;
    /** Optional 1-based line number parsed from a `path:line` / `path:line:col` suffix. */
    line?: number;
    /** The file lives outside the workspace — openable, but not part of this project. */
    external?: boolean;
}

interface FileIndex {
    // Exact-match fast path for full workspace-relative paths.
    set: Set<string>;
    // Full list, used for unique-suffix matching (bare basename or partial path).
    list: string[];
}

// One index per distinct fileTree array. The context replaces the whole array on
// every sync, so keying the cache on the array reference gives us a shared index
// across every inline-code instance without rebuilding per render. WeakMap lets
// stale trees get GC'd.
const indexCache = new WeakMap<FileTreeNode[], FileIndex>();

function flattenFiles(nodes: FileTreeNode[], out: string[]): void {
    for (const node of nodes) {
        if (node.type === 'file') out.push(node.path.replace(/\\/g, '/'));
        if (node.children?.length) flattenFiles(node.children, out);
    }
}

function getFileIndex(fileTree: FileTreeNode[]): FileIndex {
    let idx = indexCache.get(fileTree);
    if (!idx) {
        const list: string[] = [];
        flattenFiles(fileTree, list);
        idx = { set: new Set(list), list };
        indexCache.set(fileTree, idx);
    }
    return idx;
}

// Trailing `:line` or `:line:col` (grep/editor style). Anchored to the END so a
// Windows drive letter (`C:\...`) is never mistaken for a line number.
const LINE_SUFFIX_RE = /:(\d+)(?::\d+)?$/;
const ABSOLUTE_RE = /^([/]|[A-Za-z]:\/)/;

export function resolveFileReference(raw: string, fileTree: FileTreeNode[], workspacePath: string | null): ResolvedFileReference | null {
    // An empty tree only rules out workspace-relative matches; an external
    // absolute path needs no tree to be openable.
    if (!raw) return null;
    let text = raw.trim();
    // Bail on obviously-not-a-single-path content (multi-line snippets, huge blobs).
    if (!text || text.length > 512 || text.includes('\n')) return null;

    // Strip a trailing :line[:col] reference and remember the line.
    let line: number | undefined;
    const m = text.match(LINE_SUFFIX_RE);
    if (m && m.index !== undefined) {
        line = Number(m[1]);
        text = text.slice(0, m.index);
    }
    if (!text) return null;

    let candidate = text.replace(/\\/g, '/').replace(/^\.\//, '');

    // Absolute paths inside the workspace become relative and resolve against the
    // file tree. Outside the workspace they stay absolute: the tree cannot confirm
    // them, but selectFile opens external files through the absolute-path route,
    // and the agent reaches outside the project routinely. Returning null here is
    // what made those references render as links (looksLikeFilePath says yes) and
    // then do nothing when clicked — a link that is only a colour.
    if (ABSOLUTE_RE.test(candidate)) {
        const ws = workspacePath ? workspacePath.replace(/\\/g, '/').replace(/\/+$/, '') : null;
        if (ws && candidate === ws) return null; // the workspace root itself, not a file
        if (ws && candidate.startsWith(`${ws}/`)) {
            candidate = candidate.slice(ws.length + 1);
        } else {
            // Only path-shaped strings get this far, and an unreadable one surfaces
            // as a preview error — which still tells the reader more than a dead click.
            return looksLikeFilePath(candidate) ? { relPath: candidate, line, external: true } : null;
        }
    }
    if (!candidate) return null;

    if (fileTree.length === 0) return null;
    const index = getFileIndex(fileTree);

    // Exact workspace-relative path.
    if (index.set.has(candidate)) return { relPath: candidate, line };

    // Unique suffix match — lets a bare `01-report.md` resolve to `outputs/01-report.md`.
    // Requiring exactly one match keeps ambiguous names (e.g. multiple `index.ts`) inert.
    const suffix = `/${candidate}`;
    let match: string | null = null;
    for (const p of index.list) {
        if (p.endsWith(suffix)) {
            if (match) return null; // ambiguous
            match = p;
        }
    }
    return match ? { relPath: match, line } : null;
}

// Characters that mean "this inline code is a code expression, not a path".
const CODEISH_CHARS = /[\s()<>{}[\]"'`;=|*?!$%^&@,]/;

// Cheap syntactic check: does this inline code LOOK like a file path we could open?
// Used as an optimistic render-time gate so a reference stays clickable even before
// the workspace file tree has synced the freshly-written file (the tree lags a live
// generation). Actual resolution still happens against the tree at click time, so a
// path-like string that isn't a real file simply no-ops. Requires a letter-initial
// extension on the final segment (`.md`, `.json`, `.ts`…) to avoid matching prose,
// version numbers, or shell/code snippets.
export function looksLikeFilePath(raw: string): boolean {
    const stripped = raw.trim().replace(LINE_SUFFIX_RE, '');
    if (!stripped || stripped.length > 256) return false;
    if (CODEISH_CHARS.test(stripped)) return false;
    const base = stripped.split(/[\\/]/).pop() ?? '';
    return /\.[A-Za-z][A-Za-z0-9]{0,7}$/.test(base);
}

// Live snapshot of the active thread's workspace, published by ArtifactWorkspaceContext.
// A completed (static) message's inline-code element is captured with whatever context
// existed when it rendered, and it does NOT re-render on later context changes (the
// message block is memoized to stable element refs). So both the file tree it reads AND
// the openFile action it captured can be stale (e.g. selectFile bound to a null workspace
// id from a cold render). Reading these module-level values at CLICK time sidesteps the
// stale closure entirely — resolution and the open action both use current data.
type OpenWorkspaceFile = (relPath: string) => void;
let liveFileTree: FileTreeNode[] = [];
let liveWorkspacePath: string | null = null;
let liveOpenFile: OpenWorkspaceFile | null = null;

export function publishWorkspaceFiles(fileTree: FileTreeNode[], workspacePath: string | null, openFile: OpenWorkspaceFile | null): void {
    liveFileTree = fileTree;
    liveWorkspacePath = workspacePath;
    liveOpenFile = openFile;
}

export function resolveFileReferenceLive(raw: string): ResolvedFileReference | null {
    return resolveFileReference(raw, liveFileTree, liveWorkspacePath);
}

export function openWorkspaceFileLive(relPath: string): void {
    liveOpenFile?.(relPath);
}
