export const PREVIEW_LOG_LIMIT = 100_000;

/** Keep preview install/start logs bounded before broadcasting them to renderer. */
export function appendPreviewLog(existing: string | undefined, chunk: string, limit = PREVIEW_LOG_LIMIT): string {
    const combined = (existing || '') + chunk;
    if (combined.length <= limit) return combined;
    return `[older preview output truncated]\n${combined.slice(-(limit - 33))}`;
}
