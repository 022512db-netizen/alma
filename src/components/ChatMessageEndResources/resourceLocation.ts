/**
 * Classifies where an end-resource file lives so the card can show a small
 * origin tag: project workspace, a temp dir, or a global/config dir.
 *
 * Pure path heuristics — no filesystem access — so it works for both
 * derived (tool-part) and explicit (skill-supplied) resources, and at render
 * sites where only the workspace path is known.
 */
export type ResourceLocation = 'project' | 'temp' | 'global';

function normalize(p: string): string {
    return p.replace(/\\/g, '/');
}

/** Strip trailing separators for a clean prefix compare. */
function stripTrailingSep(p: string): string {
    return p.replace(/[/\\]+$/, '');
}

const TEMP_PATTERNS: RegExp[] = [
    /^\/tmp\//,
    /^\/var\/tmp\//,
    /^\/var\/folders\//, // macOS per-user temp
    /^\/private\/var\/folders\//,
    /\/AppData\/Local\/Temp\//i, // Windows
    /\/Temp\//i,
];

const GLOBAL_PATTERNS: RegExp[] = [
    /\/\.claude\//, // ~/.claude
    /\/\.alma\//, // ~/.alma
    /\/\.config\//, // ~/.config
    /\/Library\/Application Support\//, // macOS app config
    /\/AppData\/Roaming\//i, // Windows app config
];

export function classifyResourceLocation(path: string | undefined, workspacePath: string | null): ResourceLocation | null {
    if (!path) return null;
    const norm = normalize(path);

    // Temp dirs win first — a file genuinely under a temp root is temp even if
    // it nominally sits inside the workspace tree.
    if (TEMP_PATTERNS.some(re => re.test(norm))) return 'temp';

    // Project: lives under the current workspace root (most precise signal).
    if (workspacePath) {
        const ws = stripTrailingSep(normalize(workspacePath));
        if (ws && (norm === ws || norm.startsWith(`${ws}/`))) return 'project';
    }

    // Global/config dirs (~/.claude, ~/.config, app-support, …).
    if (GLOBAL_PATTERNS.some(re => re.test(norm))) return 'global';

    return null;
}
