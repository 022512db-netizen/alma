/**
 * Resumable HTTPS download with breakpoint-resume (断点续传).
 *
 * Extracted from auto-updater.ts so the presentation runtime's on-demand
 * LibreOffice fetch uses the SAME downloader as the app updater instead of a
 * second, weaker copy. The Windows "endless download" report was exactly this
 * failure mode: a ~400MB payload over a link that drops once is never finished
 * by a downloader that restarts from byte 0.
 *
 * Node-only on purpose (no `electron` import): the build-time vendor staging
 * script runs this under tsx, and the proxy agent is injected by the caller.
 */

import { createWriteStream, renameSync, statSync, unlinkSync } from 'node:fs';
import type { Agent } from 'node:http';
import * as https from 'node:https';

export interface ResumableDownloadOptions {
    expectedSize?: number;
    onProgress?: (transferred: number, total?: number) => void;
    maxStalledAttempts?: number;
    /** Resolved per request so a proxy change mid-download is honored. */
    agent?: (target?: string) => Agent | undefined;
    onWarn?: (message: string) => void;
}

/** The server answered, and the answer was "no" — retrying will not change it. */
export class DownloadHttpError extends Error {
    constructor(
        readonly status: number,
        readonly url: string
    ) {
        super(`HTTP ${status} fetching ${url}`);
        this.name = 'DownloadHttpError';
    }

    /** 404/410/403…: the file is gone or refused. 408 and 429 are worth waiting out. */
    get permanent(): boolean {
        return this.status >= 400 && this.status < 500 && this.status !== 408 && this.status !== 429;
    }
}

function downloadAttempt(
    url: string,
    partPath: string,
    offset: number,
    options: Pick<ResumableDownloadOptions, 'onProgress' | 'agent'>,
    redirectsLeft = 5
): Promise<number | undefined> {
    return new Promise((resolve, reject) => {
        const headers: Record<string, string> = offset > 0 ? { Range: `bytes=${offset}-` } : {};
        // Honor the configured proxy — this is a bare node:https request that
        // neither the global fetch dispatcher nor any Electron session covers.
        const req = https.get(url, { agent: options.agent?.(url), headers }, response => {
            const status = response.statusCode ?? 0;
            if ((status === 301 || status === 302 || status === 307 || status === 308) && response.headers.location) {
                response.resume();
                if (redirectsLeft <= 0) {
                    reject(new Error(`Too many redirects fetching ${url}`));
                    return;
                }
                downloadAttempt(new URL(response.headers.location, url).toString(), partPath, offset, options, redirectsLeft - 1).then(resolve, reject);
                return;
            }
            if (status === 416) {
                // Requested range beyond EOF — the part file already covers the
                // whole object. Let the caller verify its size.
                response.resume();
                resolve(undefined);
                return;
            }
            if (status !== 200 && status !== 206) {
                response.resume();
                reject(new DownloadHttpError(status, url));
                return;
            }
            const append = status === 206 && offset > 0;
            let total: number | undefined;
            if (status === 206) {
                const match = /\/(\d+)\s*$/.exec(String(response.headers['content-range'] ?? ''));
                if (match) total = Number(match[1]);
            } else {
                const len = Number(response.headers['content-length'] ?? 0);
                if (len > 0) total = len;
            }
            const file = createWriteStream(partPath, { flags: append ? 'a' : 'w' });
            let transferred = append ? offset : 0;
            let settled = false;
            const fail = (err: Error) => {
                if (settled) return;
                settled = true;
                file.close(() => reject(err));
            };
            response.on('data', (chunk: Buffer) => {
                transferred += chunk.length;
                options.onProgress?.(transferred, total);
            });
            response.pipe(file);
            file.on('finish', () => {
                file.close(err => (err ? fail(err) : ((settled = true), resolve(total))));
            });
            response.on('error', fail);
            file.on('error', fail);
        });
        req.on('error', reject);
        // Idle timeout (socket inactivity), NOT a total-duration cap — a slow
        // proxy must be allowed to take as long as it needs while progressing.
        req.setTimeout(90_000, () => {
            req.destroy(new Error(`Idle timeout fetching ${url}`));
        });
    });
}

export function partFileSize(path: string): number {
    try {
        return statSync(path).size;
    } catch {
        return 0;
    }
}

/**
 * Resumable download with breakpoint-resume (断点续传): progress persists in a
 * `.part` file that survives retries AND app restarts. Only consecutive
 * attempts that make no progress count against the retry budget, so a flaky
 * proxy that keeps dropping mid-stream can still finish a large file.
 */
export async function resumableDownload(url: string, dest: string, opts: ResumableDownloadOptions = {}): Promise<void> {
    const partPath = `${dest}.part`;
    const maxStalled = opts.maxStalledAttempts ?? 6;
    let stalled = 0;
    for (;;) {
        const before = partFileSize(partPath);
        try {
            const reportedTotal = await downloadAttempt(url, partPath, before, opts);
            const size = partFileSize(partPath);
            const expected = opts.expectedSize ?? reportedTotal;
            if (expected !== undefined && size !== expected) {
                if (size > expected) {
                    // Corrupt/oversized part (e.g. feed changed mid-download) — start over.
                    try {
                        unlinkSync(partPath);
                    } catch {
                        /* ignore */
                    }
                    throw new Error(`Part file larger than expected (${size} > ${expected}), restarting`);
                }
                throw new Error(`Incomplete download: ${size}/${expected} bytes`);
            }
            renameSync(partPath, dest);
            return;
        } catch (err) {
            // A missing file stays missing: fail now so a caller with another
            // source can move on, instead of backing off for a minute first.
            if (err instanceof DownloadHttpError && err.permanent) throw err;
            const after = partFileSize(partPath);
            if (after > before) {
                stalled = 0; // made progress — reset the budget
            } else {
                stalled++;
            }
            if (stalled >= maxStalled) throw err;
            const backoffMs = Math.min(1000 * 2 ** stalled, 30_000);
            opts.onWarn?.(`Download interrupted at ${after} bytes (${err instanceof Error ? err.message : String(err)}); resuming in ${backoffMs}ms`);
            await new Promise(r => setTimeout(r, backoffMs));
        }
    }
}
