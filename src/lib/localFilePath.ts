/**
 * Resolve an Electron File to its on-disk path without reading the file into
 * renderer memory. File.path was removed in Electron 32; webUtils is the
 * supported replacement. Keep the legacy fallback for older builds/tests.
 *
 * Only an absolute path counts. A file dragged out of an archive window
 * (WinRAR) reports a bare relative name that points nowhere; treating it as a
 * path gave the model a file it could not read (Discord: Hileb). Without a
 * path the caller reads the File's bytes instead.
 */
export function getLocalFilePath(file: File): string | undefined {
    let filePath = (file as File & { path?: string }).path;
    if (!filePath) {
        try {
            filePath = window.getPathForFile?.(file);
        } catch {
            return undefined;
        }
    }
    return filePath && isAbsolutePath(filePath) ? filePath : undefined;
}

/** POSIX `/x`, Windows `C:\x` or `C:/x`, and UNC `\\server\share`. */
export function isAbsolutePath(p: string): boolean {
    return p.startsWith('/') || /^[a-zA-Z]:[\\/]/.test(p) || p.startsWith('\\\\');
}
