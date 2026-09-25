/**
 * Where an absolute path sits relative to a workspace root, the one comparison
 * every "is this a project file?" decision in the renderer should share.
 *
 * Paths from the agent's shell arrive in whatever form the tool printed them:
 * backslashes, a lowercase drive letter (d:\cutcut vs the stored D:\cutcut) or
 * a trailing separator. Windows (and UNC) paths compare case-insensitively,
 * since NTFS does; POSIX paths compare exactly. A mismatch here used to show a
 * file the agent had just moved inside the project as "External" (WuSix).
 */
function normalize(p: string): string {
    return p.replace(/\\/g, '/').replace(/\/+$/, '');
}

function isWindowsPath(p: string): boolean {
    return /^[A-Za-z]:\//.test(p) || p.startsWith('//');
}

/**
 * The workspace-relative form of `absPath` ('/'-separated), '' for the root
 * itself, or null when the path is not inside the workspace (or not absolute).
 */
export function workspaceRelativePath(absPath: string, workspacePath: string | null | undefined): string | null {
    if (!absPath || !workspacePath) return null;
    const a = normalize(absPath);
    const base = normalize(workspacePath);
    if (!base) return null;
    const fold = isWindowsPath(a) && isWindowsPath(base);
    const ac = fold ? a.toLowerCase() : a;
    const bc = fold ? base.toLowerCase() : base;
    if (ac === bc) return '';
    return ac.startsWith(`${bc}/`) ? a.slice(base.length + 1) : null;
}

/** True for a path the file endpoints must treat as absolute (POSIX, drive letter or UNC). */
export function isAbsoluteFilePath(p: string): boolean {
    return /^([/\\]|[A-Za-z]:[/\\])/.test(p);
}
