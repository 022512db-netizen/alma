import crypto from 'node:crypto';
import fs from 'node:fs/promises';
import path from 'node:path';

export interface PersistedBinaryAttachment {
    filePath: string;
    filename: string;
    size: number;
}

/** Persist uploaded bytes under a content-addressed, path-safe filename. */
export async function persistBinaryAttachment(directory: string, buffer: Buffer, encodedName?: string): Promise<PersistedBinaryAttachment> {
    let originalName = 'attachment.bin';
    if (encodedName) {
        try {
            originalName = decodeURIComponent(encodedName);
        } catch {
            originalName = encodedName;
        }
    }
    const safeBase =
        path
            .basename(originalName)
            .replace(/[^a-zA-Z0-9._-]+/g, '_')
            .slice(-100) || 'attachment.bin';
    const ext =
        path
            .extname(safeBase)
            .toLowerCase()
            .replace(/[^a-z0-9.]/g, '')
            .slice(0, 12) || '.bin';
    const hash = crypto.createHash('sha256').update(buffer).digest('hex').slice(0, 16);
    const filename = `attachment-${hash}${ext}`;
    const filePath = path.join(directory, filename);

    await fs.mkdir(directory, { recursive: true });
    try {
        // `wx` makes concurrent uploads of identical bytes race safely without
        // overwriting an already-complete content-addressed file.
        await fs.writeFile(filePath, buffer, { flag: 'wx' });
    } catch (error) {
        if ((error as NodeJS.ErrnoException).code !== 'EEXIST') throw error;
    }
    return { filePath, filename, size: buffer.length };
}
