import crypto from 'node:crypto';
import { constants as fsConstants } from 'node:fs';
import fs from 'node:fs/promises';
import path from 'node:path';

export interface PersistedBinaryAttachment {
    filePath: string;
    filename: string;
    size: number;
}

/** Persist uploaded bytes under a content-addressed, path-safe filename. */
export async function persistBinaryAttachment(directory: string, buffer: Buffer, encodedName?: string): Promise<PersistedBinaryAttachment> {
    const hash = crypto.createHash('sha256').update(buffer).digest('hex').slice(0, 16);
    const filename = attachmentFilename(hash, encodedName);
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

/** The content-addressed name a file of these bytes (hash) and this name gets. */
function attachmentFilename(hash: string, encodedName?: string): string {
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
    return `attachment-${hash}${ext}`;
}

// A file too big for one request (a remote chat's attachment over 50 MB)
// comes in chunks: each POST /api/attachments/chunk appends its bytes at
// the offset the upload has reached, and /api/attachments/chunk/finish
// moves the whole file to its content-addressed name. The parts wait in
// `.uploads`; one left behind is removed after a day.

/** The most one chunked upload may carry. */
export const CHUNKED_UPLOAD_MAX = 8 * 1024 * 1024 * 1024;
const UPLOAD_ID = /^[A-Za-z0-9_-]{8,64}$/;
const STALE_PART_MS = 24 * 60 * 60 * 1000;

/** A chunk or finish the upload can't take: `status` is the HTTP answer; `size` what the server holds (for a 409, where to go on from). */
export class ChunkedUploadError extends Error {
    constructor(
        message: string,
        readonly status: number,
        readonly size?: number
    ) {
        super(message);
    }
}

function partPath(directory: string, id: string): string {
    if (!UPLOAD_ID.test(id)) throw new ChunkedUploadError('Bad upload id', 400);
    return path.join(directory, '.uploads', `${id}.part`);
}

async function partSize(p: string): Promise<number> {
    try {
        return (await fs.stat(p)).size;
    } catch {
        return 0;
    }
}

/** Appends one chunk at `offset`; offset 0 starts the upload over. */
export async function appendAttachmentChunk(directory: string, id: string, offset: number, buffer: Buffer): Promise<{ size: number }> {
    const p = partPath(directory, id);
    if (!Number.isSafeInteger(offset) || offset < 0) throw new ChunkedUploadError('Bad offset', 400);
    await fs.mkdir(path.dirname(p), { recursive: true });
    let size = await partSize(p);
    if (offset === 0 && size > 0) {
        await fs.truncate(p, 0);
        size = 0;
    }
    if (offset !== size) throw new ChunkedUploadError(`Upload is at ${size}, not ${offset}`, 409, size);
    if (size + buffer.length > CHUNKED_UPLOAD_MAX) throw new ChunkedUploadError('File is too large', 413);
    await fs.appendFile(p, buffer);
    return { size: size + buffer.length };
}

/** Moves a whole chunked upload of `size` bytes to its content-addressed name. */
export async function finishChunkedAttachment(directory: string, id: string, size: number, encodedName?: string): Promise<PersistedBinaryAttachment> {
    const p = partPath(directory, id);
    const have = await partSize(p);
    if (have !== size) throw new ChunkedUploadError(`Upload has ${have} of ${size} bytes`, 409, have);
    const hasher = crypto.createHash('sha256');
    const handle = await fs.open(p, 'r');
    try {
        for await (const chunk of handle.createReadStream()) hasher.update(chunk as Buffer);
    } finally {
        await handle.close().catch(() => {});
    }
    const filename = attachmentFilename(hasher.digest('hex').slice(0, 16), encodedName);
    const filePath = path.join(directory, filename);
    try {
        // A hard link keeps an existing file of the same bytes (as `wx` does).
        await fs.link(p, filePath);
    } catch (error) {
        if ((error as NodeJS.ErrnoException).code !== 'EEXIST') {
            // A disk without hard links: copy, keeping a file already there.
            await fs.copyFile(p, filePath, fsConstants.COPYFILE_EXCL).catch(e => {
                if ((e as NodeJS.ErrnoException).code !== 'EEXIST') throw e;
            });
        }
    }
    await fs.rm(p, { force: true });
    void pruneStaleParts(path.dirname(p));
    return { filePath, filename, size };
}

async function pruneStaleParts(dir: string): Promise<void> {
    try {
        const now = Date.now();
        for (const name of await fs.readdir(dir)) {
            const p = path.join(dir, name);
            const st = await fs.stat(p).catch(() => null);
            if (st && now - st.mtimeMs > STALE_PART_MS) await fs.rm(p, { force: true });
        }
    } catch {
        /* nothing to prune */
    }
}
