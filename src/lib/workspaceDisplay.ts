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
    const name = workspace.name ?? '';
    // Heal names that were persisted as FULL Windows paths: project creation
    // used to derive the name with split('/'), which cannot split
    // "E:\kenzon-trader" — the whole path became the stored name. Windows-
    // shaped names (drive letter or UNC prefix) display as their basename.
    if (/^[A-Za-z]:[\\/]/.test(name) || name.startsWith('\\\\')) {
        const basename = name.split(/[/\\]/).filter(Boolean).pop();
        if (basename) return basename;
    }
    return name;
}

/** The glyph a project shows: an installed app's icon (PNG data URL), the user's emoji, else its name's first letter. */
export function projectGlyph(workspace: { name?: string | null; path?: string | null; isSession?: boolean | null; icon?: string | null }): {
    text: string;
    isEmoji: boolean;
    /** Image source when the icon is a picture rather than text. */
    image?: string;
} {
    if (workspace.icon?.startsWith('data:image/')) return { text: '', isEmoji: false, image: workspace.icon };
    if (workspace.icon) return { text: workspace.icon, isEmoji: true };
    return { text: workspaceDisplayName(workspace).charAt(0).toUpperCase(), isEmoji: false };
}
