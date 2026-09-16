/**
 * Shadow paths: what happens when an absolute path outside the workspace gets
 * joined onto the workspace root.
 *
 * `path.join(root, '/Users/user/x.txt')` does NOT return the absolute path —
 * it returns `<root>/Users/user/x.txt`. Every containment check downstream then
 * passes, because the result really is inside the workspace. That is how a
 * single Write to an external path grew a mirror of the machine's directory
 * tree inside a project, filled with zero-byte files that later showed up in
 * file search and the `@` picker as if they were real.
 *
 * Two jobs here, matching the two halves of the problem:
 *   - `resolveInsideWorkspace` refuses to invent such a path in the first place.
 *   - `isShadowRootName` lets the tree walker skip the ones already on disk,
 *     without deleting anything the user did not ask us to delete.
 */
import path from 'path';

/**
 * Resolve `target` against `workspacePath` and return it ONLY if it genuinely
 * lands inside the workspace. Absolute inputs are honoured as absolute (never
 * folded into the root), so an external path fails containment instead of
 * becoming a shadow of itself.
 *
 * Returns null when the result would sit outside the workspace — the caller
 * decides whether that is an error or simply nothing to do.
 */
export function resolveInsideWorkspace(workspacePath: string, target: string): string | null {
    if (!target) return null;
    const p = pathModuleFor(workspacePath);
    const root = p.resolve(workspacePath);
    // The distinction join() erases: an absolute target is its own location.
    const full = p.isAbsolute(target) ? p.resolve(target) : p.resolve(root, target);
    if (full === root) return full;
    // Compare on a separator boundary so `/ws-other` is not read as inside `/ws`.
    return full.startsWith(root + p.sep) ? full : null;
}

/**
 * A remote workspace is always POSIX, whatever the host runs. On a Windows
 * host the default `path` is win32, and `path.relative('/home/u/ws',
 * '/home/u/ws/sub/a.txt')` comes back as `sub\a.txt` — which the remote
 * daemon then creates literally, as a zero-byte `sub\a.txt` at the root,
 * beside the real `sub/a.txt` the Write tool went on to produce. A root that
 * starts with `/` cannot be a local Windows path, so it selects POSIX rules.
 */
function pathModuleFor(workspacePath: string): path.PlatformPath {
    return workspacePath.startsWith('/') ? path.posix : path;
}

/** True when `target` names something inside `workspacePath`. */
export function isInsideWorkspace(workspacePath: string, target: string): boolean {
    return resolveInsideWorkspace(workspacePath, target) !== null;
}

/**
 * Path of `target` relative to the workspace, or null when it is outside.
 * Replaces the `startsWith(workspacePath)` + `slice()` idiom, which mis-reads
 * `/ws-other/f` as being inside `/ws` and then slices the wrong prefix off.
 */
export function relativeInsideWorkspace(workspacePath: string, target: string): string | null {
    const full = resolveInsideWorkspace(workspacePath, target);
    if (full === null) return null;
    const p = pathModuleFor(workspacePath);
    const rel = p.relative(p.resolve(workspacePath), full);
    return rel === '' ? '.' : rel;
}

/**
 * Top-level directory names that can only be a shadow of the real filesystem
 * root. A project directory named `Users` or `private` is possible in theory;
 * in practice these appear at a workspace root exactly when an absolute path
 * was folded into it, and the cost of skipping one is that a directory goes
 * unindexed, while the cost of walking one is a tree of phantom files
 * presented to the user as their own.
 */
const SHADOW_ROOT_NAMES = new Set(['Users', 'home', 'private', 'var', 'tmp', 'opt', 'etc', 'System', 'Volumes', 'usr']);

/**
 * Whether `name`, sitting directly at the workspace root, is a shadow root.
 * Only ever consulted at depth 0: a `var/` inside a project is ordinary, a
 * `var/` beside the project's own files is the artefact of this bug.
 */
export function isShadowRootName(name: string, depth: number): boolean {
    return depth === 0 && SHADOW_ROOT_NAMES.has(name);
}
