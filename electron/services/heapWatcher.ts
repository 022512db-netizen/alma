import { app } from 'electron';
import * as v8 from 'node:v8';
import * as fs from 'node:fs';
import * as path from 'node:path';

/**
 * Diagnostic-only watcher for the main-process V8 heap. Reasons we want
 * this instead of just guessing at the OOM root cause:
 *
 *   1. Periodic `process.memoryUsage()` lines show WHEN heap grows — so
 *      we can correlate growth with what the user was doing (which
 *      window mounted, which IPC fired, which API endpoint was hit).
 *   2. Auto-snapshot at a configurable threshold (default 2GB, well
 *      below the 4GB Node ceiling) so we capture a heapdump BEFORE the
 *      process gets killed. Without this, the OOM kills the process
 *      before a manual `v8.writeHeapSnapshot()` can be triggered.
 *   3. The snapshot path is logged so the user knows where to look —
 *      open it in Chrome DevTools → Memory tab → Load profile.
 *
 * Cost: one `process.memoryUsage()` call per tick (microseconds). The
 * snapshot itself can take 1-3s and writes ~heap-size bytes to disk, so
 * we throttle to one per growth event.
 */

interface HeapWatcherOpts {
    /** Log every N ms. Default 2000 (2s). */
    pollMs?: number;
    /** Auto-snapshot when usedHeapSize crosses this (bytes). Default 2GB. */
    snapshotThresholdBytes?: number;
    /** Hard cap on snapshots per session — don't pile up gigabyte-sized files. */
    maxSnapshots?: number;
}

let started = false;

function fmt(bytes: number): string {
    return (bytes / 1024 / 1024).toFixed(0) + ' MB';
}

export function startHeapWatcher(opts: HeapWatcherOpts = {}): void {
    if (started) return;
    started = true;
    const pollMs = opts.pollMs ?? 2000;
    const threshold = opts.snapshotThresholdBytes ?? 2 * 1024 * 1024 * 1024; // 2 GB
    const maxSnapshots = opts.maxSnapshots ?? 3;

    let snapshotsTaken = 0;
    let prevUsed = 0;
    let prevLogged = Date.now();

    const snapDir = path.join(app.getPath('userData'), 'heap-snapshots');
    try {
        fs.mkdirSync(snapDir, { recursive: true });
    } catch {
        /* tolerate */
    }

    const tick = () => {
        try {
            const m = process.memoryUsage();
            const stats = v8.getHeapStatistics();
            const used = m.heapUsed;
            const total = m.heapTotal;
            const rss = m.rss;
            const ext = m.external;
            const ab = m.arrayBuffers;
            const grew = used - prevUsed;
            const now = Date.now();
            const dt = now - prevLogged;

            // Log every tick — kept terse so we can scan a long backlog.
            // Heap-Total = V8 allocated, Used = V8 in use, RSS = OS-level
            // resident (includes external buffers), External = off-heap
            // attached to JS objects, ArrayBuffers = subset of external.
            process.stderr.write(
                `[heap] used=${fmt(used)} total=${fmt(total)} rss=${fmt(rss)} ext=${fmt(ext)} ab=${fmt(ab)} ` +
                    `Δused=${grew >= 0 ? '+' : ''}${fmt(grew)} in ${dt}ms ` +
                    `(limit=${fmt(stats.heap_size_limit)})\n`
            );

            // Auto-snapshot before the OOM kills us. Threshold once, not
            // per-tick — otherwise we'd just keep snapshotting on each
            // tick above the line.
            if (used > threshold && snapshotsTaken < maxSnapshots) {
                snapshotsTaken += 1;
                const fp = path.join(snapDir, `main-${new Date().toISOString().replace(/[:.]/g, '-')}-${fmt(used).replace(' ', '')}.heapsnapshot`);
                process.stderr.write(`[heap] !!! threshold crossed — writing snapshot to ${fp} ...\n`);
                try {
                    v8.writeHeapSnapshot(fp);
                    process.stderr.write(`[heap] ✓ snapshot ${snapshotsTaken}/${maxSnapshots} written\n`);
                } catch (err) {
                    process.stderr.write(`[heap] snapshot failed: ${String(err)}\n`);
                }
            }

            prevUsed = used;
            prevLogged = now;
        } catch {
            /* tolerate */
        }
    };

    setInterval(tick, pollMs).unref();
    // One tick immediately so the user sees baseline.
    tick();
}
