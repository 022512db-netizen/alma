import { app, BrowserWindow } from 'electron';
import * as v8 from 'node:v8';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { HeapSnapshotGuard, type HeapSnapshotTarget } from './heapSnapshotGuard';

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
    /** Minimum time between completed snapshot attempts. Default 30 minutes. */
    snapshotCooldownMs?: number;
    /**
     * Master switch for threshold-triggered heap snapshots. Default true.
     * Writing a snapshot is stop-the-world for the target process (seconds to
     * minutes on a large heap) and spikes memory at exactly the moment the
     * process is already under pressure — only enable where a frozen window
     * is an acceptable price for the diagnostic.
     */
    autoSnapshot?: boolean;
    /**
     * Also append every tick's lines to userData/memory.log (rotated at 5MB).
     * In packaged builds stderr goes nowhere, so without this the per-process
     * metrics are collected and immediately lost — user memory reports came
     * back with zero data to correlate ("16GB Mac froze several times, 969").
     */
    logToFile?: boolean;
    /**
     * Called once per process (pid) per session when its memory crosses
     * highMemoryThresholdBytes — wire this to Sentry so heavy sessions
     * self-report which process is growing without user action.
     */
    onHighMemory?: (report: { processType: string; pid: number; bytes: number; snapshot: string }) => void;
    /** Threshold for onHighMemory. Default 1.5GB. */
    highMemoryThresholdBytes?: number;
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
    const maxSnapshots = opts.maxSnapshots ?? 1;
    const snapshotCooldownMs = opts.snapshotCooldownMs ?? 30 * 60 * 1000;
    const autoSnapshot = opts.autoSnapshot ?? true;

    const snapshotGuard = new HeapSnapshotGuard({ maxSnapshots, cooldownMs: snapshotCooldownMs });
    let prevUsed = 0;
    let prevLogged = Date.now();
    let mainThresholdTriggered = false;

    // File sink: same lines as stderr, but survivable in packaged builds.
    const memLogPath = path.join(app.getPath('userData'), 'memory.log');
    const MEM_LOG_MAX_BYTES = 5 * 1024 * 1024;
    const writeLine = (line: string) => {
        process.stderr.write(line);
        if (!opts.logToFile) return;
        try {
            try {
                if (fs.statSync(memLogPath).size > MEM_LOG_MAX_BYTES) {
                    fs.renameSync(memLogPath, memLogPath + '.1'); // keep one previous generation
                }
            } catch {
                /* no file yet */
            }
            fs.appendFileSync(memLogPath, `${new Date().toISOString()} ${line}`);
        } catch {
            /* never let logging break the watcher */
        }
    };

    const highMemThreshold = opts.highMemoryThresholdBytes ?? 1.5 * 1024 * 1024 * 1024;
    const highMemReportedPids = new Set<number>();
    const maybeReportHighMemory = (processType: string, pid: number, bytes: number, snapshot: string) => {
        if (!opts.onHighMemory || bytes <= highMemThreshold || highMemReportedPids.has(pid)) return;
        highMemReportedPids.add(pid);
        try {
            opts.onHighMemory({ processType, pid, bytes, snapshot });
        } catch {
            /* reporting must never break the watcher */
        }
    };

    const snapDir = path.join(app.getPath('userData'), 'heap-snapshots');
    try {
        fs.mkdirSync(snapDir, { recursive: true });
    } catch {
        /* tolerate */
    }

    const rendererThresholdsTriggered = new Set<number>(); // pids that already requested a snapshot

    const acquireSnapshot = (target: HeapSnapshotTarget) => snapshotGuard.acquire(target);

    const tick = () => {
        try {
            // Main-process snapshot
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

            const mainLine =
                `[heap:main pid=${process.pid}] used=${fmt(used)} total=${fmt(total)} rss=${fmt(rss)} ext=${fmt(ext)} ab=${fmt(ab)} ` +
                `Δused=${grew >= 0 ? '+' : ''}${fmt(grew)} in ${dt}ms ` +
                `(limit=${fmt(stats.heap_size_limit)})\n`;

            // Per-child-process metrics. Electron's app.getAppMetrics()
            // returns memory + cpu for every helper Electron spawned
            // (renderer / GPU / utility). Lets us see which process is
            // actually doing the growing — the previous version only
            // tracked main and missed the OOM entirely.
            const appMetrics = app.getAppMetrics();
            const childLines: string[] = [];
            for (const proc of appMetrics) {
                const ws = proc.memory.workingSetSize * 1024; // returns KB on macOS
                const peak = proc.memory.peakWorkingSetSize * 1024;
                if (proc.pid === process.pid) continue; // main covered above
                childLines.push(`[heap:${proc.type} pid=${proc.pid}${proc.name ? ' name=' + proc.name : ''}] rss=${fmt(ws)} peak=${fmt(peak)}\n`);
            }
            writeLine(mainLine);
            for (const line of childLines) writeLine(line);

            // Self-reporting for heavy sessions: one event per process per
            // session, carrying the full metrics snapshot for correlation.
            const fullSnapshot = mainLine + childLines.join('');
            maybeReportHighMemory('main', process.pid, rss, fullSnapshot);
            for (const proc of appMetrics) {
                if (proc.pid === process.pid) continue;
                maybeReportHighMemory(proc.type, proc.pid, proc.memory.workingSetSize * 1024, fullSnapshot);
            }

            // Main-process snapshot when used > threshold.
            if (!autoSnapshot) {
                prevUsed = used;
                prevLogged = now;
                return;
            }
            if (used <= threshold) {
                mainThresholdTriggered = false;
            } else if (!mainThresholdTriggered) {
                mainThresholdTriggered = true;
                const admission = acquireSnapshot('main');
                if (!admission.acquired) {
                    // A busy/cooldown guard is temporary. Permit a later tick to
                    // try this threshold event again; the hard limit remains final.
                    if (admission.reason !== 'limit') mainThresholdTriggered = false;
                } else {
                    const fp = path.join(snapDir, `main-${new Date().toISOString().replace(/[:.]/g, '-')}-${fmt(used).replace(' ', '')}.heapsnapshot`);
                    process.stderr.write(`[heap:main] !!! threshold crossed — writing snapshot to ${fp} ...\n`);
                    try {
                        v8.writeHeapSnapshot(fp);
                        process.stderr.write(`[heap:main] ✓ snapshot written\n`);
                    } catch (err) {
                        process.stderr.write(`[heap:main] snapshot failed: ${String(err)}\n`);
                    } finally {
                        admission.release();
                    }
                }
            }

            // Renderer-process snapshot when its working-set crosses the
            // threshold. webContents.takeHeapSnapshot writes the renderer's
            // V8 heap (the actual JS that's leaking) to a file we can open
            // in Chrome DevTools → Memory → Load.
            for (const win of BrowserWindow.getAllWindows()) {
                if (win.isDestroyed()) continue;
                const wc = win.webContents;
                const pid = wc.getOSProcessId();
                if (!pid || rendererThresholdsTriggered.has(pid)) continue;
                const procMetric = appMetrics.find(p => p.pid === pid);
                if (!procMetric) continue;
                const wsBytes = procMetric.memory.workingSetSize * 1024;
                if (wsBytes > threshold) {
                    rendererThresholdsTriggered.add(pid);
                    const admission = acquireSnapshot(`renderer:${pid}`);
                    if (!admission.acquired) {
                        // Retry only when a global snapshot currently owns the
                        // lock or is cooling down. Never retry after the cap.
                        if (admission.reason !== 'limit') rendererThresholdsTriggered.delete(pid);
                        continue;
                    }
                    const fp = path.join(
                        snapDir,
                        `renderer-${pid}-${new Date().toISOString().replace(/[:.]/g, '-')}-${fmt(wsBytes).replace(' ', '')}.heapsnapshot`
                    );
                    process.stderr.write(`[heap:renderer pid=${pid}] !!! threshold crossed — writing snapshot to ${fp} ...\n`);
                    wc.takeHeapSnapshot(fp)
                        .then(() => {
                            process.stderr.write(`[heap:renderer pid=${pid}] ✓ snapshot written to ${fp}\n`);
                        })
                        .catch(err => {
                            process.stderr.write(`[heap:renderer pid=${pid}] snapshot failed: ${String(err)}\n`);
                        })
                        .finally(() => {
                            admission.release();
                        });
                }
            }

            prevUsed = used;
            prevLogged = now;
        } catch (err) {
            process.stderr.write(`[heap] tick err: ${String(err)}\n`);
        }
    };

    setInterval(tick, pollMs).unref();
    // One tick immediately so the user sees baseline.
    tick();
}
