/**
 * Resolve an Electron File to its on-disk path without reading the file into
 * renderer memory. File.path was removed in Electron 32; webUtils is the
 * supported replacement. Keep the legacy fallback for older builds/tests.
 */
export function getLocalFilePath(file: File): string | undefined {
    const legacyPath = (file as File & { path?: string }).path;
    if (legacyPath) return legacyPath;

    try {
        return window.getPathForFile?.(file) || undefined;
    } catch {
        return undefined;
    }
}
