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
    // The same list folded through `foldPath`, index-aligned with `list`.
    folded: string[];
}

// Windows and (by default) macOS file systems are case-insensitive, and a name
// typed by the model can differ from the one on disk in case or in Unicode
// normalisation (`é` as one code point vs. e + combining accent — macOS stores
// NFD, the model emits NFC). Both name the same file, so both must match.
function foldPath(p: string): string {
    return p.normalize('NFC').toLowerCase();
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
        idx = { set: new Set(list), list, folded: list.map(foldPath) };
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
            return looksLikeAbsoluteFilePath(candidate) ? { relPath: candidate, line, external: true } : null;
        }
    }
    if (!candidate) return null;

    if (fileTree.length === 0) return null;
    const index = getFileIndex(fileTree);

    // Exact workspace-relative path.
    if (index.set.has(candidate)) return { relPath: candidate, line };

    // Unique suffix match — lets a bare `01-report.md` resolve to `outputs/01-report.md`.
    // Requiring exactly one match keeps ambiguous names (e.g. multiple `index.ts`) inert.
    const exact = uniqueSuffix(index.list, `/${candidate}`);
    if (exact) return { relPath: exact, line };
    // Same again, ignoring case and normalisation form (see foldPath). Only the
    // on-disk spelling is handed on: that is the name the server can open.
    const foldedAt = uniqueSuffixIndex(index.folded, `/${foldPath(candidate)}`);
    return foldedAt === null ? null : { relPath: index.list[foldedAt], line };
}

function uniqueSuffixIndex(list: string[], suffix: string): number | null {
    let match: number | null = null;
    for (let i = 0; i < list.length; i++) {
        if (list[i].endsWith(suffix)) {
            if (match !== null) return null; // ambiguous
            match = i;
        }
    }
    return match;
}

function uniqueSuffix(list: string[], suffix: string): string | null {
    const at = uniqueSuffixIndex(list, suffix);
    return at === null ? null : list[at];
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

// Characters no file name can carry on Windows, plus the backtick of a code span.
const NON_FILENAME_CHARS = /[<>"|?*`]/;

// An absolute path is already unmistakably a path, so real file names are allowed
// their spaces, brackets and commas here — `looksLikeFilePath` rejects those to keep
// prose out of inline code. Holding a dropped `…/Apple Human Interface Guidelines
// 1987.pdf` to that rule sent it to the system viewer while a space-free PDF next
// to it opened in the sidebar (Discord DM: Been).
function looksLikeAbsoluteFilePath(path: string): boolean {
    if (path.length > 512 || NON_FILENAME_CHARS.test(path)) return false;
    const base = path.split('/').pop()?.trim() ?? '';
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
type ReloadWorkspaceFiles = () => Promise<FileTreeNode[]>;
let liveFileTree: FileTreeNode[] = [];
let liveWorkspacePath: string | null = null;
let liveOpenFile: OpenWorkspaceFile | null = null;
let liveReloadFiles: ReloadWorkspaceFiles | null = null;

export function publishWorkspaceFiles(
    fileTree: FileTreeNode[],
    workspacePath: string | null,
    openFile: OpenWorkspaceFile | null,
    reloadFiles: ReloadWorkspaceFiles | null = null
): void {
    liveFileTree = fileTree;
    liveWorkspacePath = workspacePath;
    liveOpenFile = openFile;
    liveReloadFiles = reloadFiles;
}

export function resolveFileReferenceLive(raw: string): ResolvedFileReference | null {
    return resolveFileReference(raw, liveFileTree, liveWorkspacePath);
}

export function openWorkspaceFileLive(relPath: string): void {
    liveOpenFile?.(relPath);
}

export type OpenFileReferenceOutcome = 'opened' | 'not-found' | 'no-workspace';

// The click. The render gate (looksLikeFilePath) is optimistic, so a pill can be
// painted as a link for a file the cached tree does not know about yet: the tree
// lags a live generation, the watcher can miss a write, and a completed message
// keeps whatever it captured. Before giving up, ask the server for the tree as it
// is on disk right now and try once more against that. The outcome is returned
// rather than swallowed so the caller can say "not found" — a link that changes
// colour and then does nothing is the bug this exists to remove.
export async function openFileReferenceLive(raw: string): Promise<OpenFileReferenceOutcome> {
    if (!liveOpenFile) return 'no-workspace';
    let ref = resolveFileReferenceLive(raw);
    if (!ref && liveReloadFiles) {
        try {
            const fresh = await liveReloadFiles();
            ref = resolveFileReference(raw, fresh, liveWorkspacePath);
        } catch {
            // Offline or workspace gone: the cached answer stands.
        }
    }
    if (!ref) return 'not-found';
    liveOpenFile(ref.relPath);
    return 'opened';
}
