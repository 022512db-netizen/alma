/**
 * For session workspaces the DB `name` holds the raw first user message
 * (e.g. a Chinese sentence), while the actual on-disk directory is the
 * tool-model ASCII slug. Display the real directory name — the basename
 * of the workspace path — so the UI matches what's on disk.
 */
export function workspaceDisplayName(workspace: { name?: string | null; path?: string | null; isSession?: boolean | null }): string {
    if (workspace.isSession && workspace.path) {
        const basename = workspace.path.split(/[/\\]/).filter(Boolean).pop();
        if (basename) return basename;
    }
    return workspace.name ?? '';
}
