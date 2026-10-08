/**
 * Whether a picked/dropped file is too large to attach.
 *
 * The size cap guards content the composer has to carry itself: images are
 * compressed and uploaded, path-less files are inlined or uploaded. A non-image
 * file with a native path is sent as just that path, so its size costs nothing
 * here and a 30MB PDF must not be rejected (Discord DM: Been).
 */
export function exceedsAttachmentLimit(file: Pick<File, 'size' | 'type'>, filePath: string | undefined, maxSizeInMB: number): boolean {
    if (filePath && !file.type.startsWith('image/')) return false;
    return file.size > maxSizeInMB * 1024 * 1024;
}
