import { app, BrowserWindow } from 'electron';
import * as v8 from 'node:v8';
import * as fs from 'node:fs';
import * as path from 'node:path';
import * as inspector from 'node:inspector';
import { HeapSnapshotGuard, type HeapSnapshotTarget } from './heapSnapshotGuard';
import { sendDebuggerCommandWithTimeout } from '../tools/debuggerCommand';

/**
 * Low-overhead allocation sampling of the MAIN process via the in-process
 * inspector. Unlike a heap snapshot this is not stop-the-world (PM-186's
 * lesson), so it is safe to run in production exactly when we need it: while
 * the heap is already ballooning. The result names the functions that are
 * allocating — the missing link between "main grew +570MB in 30s" (which the
 * high-memory report shows) and the actual leak site.
 */
interface SamplingNode {
    callFrame: { functionName: string; url: string; lineNumber: number };
    selfSize: number;
    children: SamplingNode[];
}

/** Flatten a sampling-profile tree into "top allocating stacks" text. */
function summarizeSamplingProfile(head: SamplingNode, durationMs: number): string {
    const rows: { size: number; label: string }[] = [];
    const frameLabel = (n: SamplingNode) =>
        `${n.callFrame.functionName || '(anonymous)'} (${n.callFrame.url.split('/').pop() || n.callFrame.url}:${n.callFrame.lineNumber + 1})`;
    const walk = (node: SamplingNode, stack: string[]) => {
        const frame = frameLabel(node);
        if (node.selfSize > 0) rows.push({ size: node.selfSize, label: [frame, ...stack.slice(0, 4)].join(' < ') });
        for (const child of node.children) walk(child, [frame, ...stack]);
    };
    walk(head, []);
    rows.sort((a, b) => b.size - a.size);
    const totalMb = rows.reduce((s, r) => s + r.size, 0) / 1024 / 1024;
    const top = rows.slice(0, 20).map(r => `${(r.size / 1024 / 1024).toFixed(1)}MB ${r.label}`);
    return `sampled ${totalMb.toFixed(0)}MB live allocations over ${durationMs / 1000}s\n${top.join('\n')}`;
}

async function captureAllocationProfile(durationMs: number): Promise<string> {
    const session = new inspector.Session();
    session.connect();
    const post = <T = unknown>(method: string, params?: object) =>
        new Promise<T>((resolve, reject) => session.post(method, params as never, (err, result) => (err ? reject(err) : resolve(result as T))));
    try {
        await post('HeapProfiler.enable');
        await post('HeapProfiler.startSampling', { samplingInterval: 131072 });
        await new Promise(r => setTimeout(r, durationMs));
        const { profile } = await post<{ profile: { head: SamplingNode } }>('HeapProfiler.stopSampling');
        return summarizeSamplingProfile(profile.head, durationMs);
    } finally {
        try {
            session.disconnect();
        } catch {
            /* already gone */
        }
    }
}

/**
 * Same sampling for a RENDERER, driven from main over the webContents
 * debugger (CDP). Attach fails if DevTools is already attached — fine in
 * production, and we simply skip in that case.
 */
async function captureRendererAllocationProfile(wc: Electron.WebContents, durationMs: number): Promise<string> {
    const dbg = wc.debugger;
    dbg.attach('1.3');
    try {
        await sendDebuggerCommandWithTimeout(dbg, 'HeapProfiler.enable');
        await sendDebuggerCommandWithTimeout(dbg, 'HeapProfiler.startSampling', { samplingInterval: 131072 });
        await new Promise(r => setTimeout(r, durationMs));
        const { profile } = (await sendDebuggerCommandWithTimeout(dbg, 'HeapProfiler.stopSampling')) as { profile: { head: SamplingNode } };
        return summarizeSamplingProfile(profile.head, durationMs);
    } finally {
        try {
            dbg.detach();
        } catch {
            /* already gone */
        }
    }
}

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
     * Maximum total .heapsnapshot bytes under userData. The oldest files are
     * deleted to make room (at startup and before each capture); a capture
     * whose own estimated size does not fit is refused. Default 2GB.
     */
    snapshotDiskBudgetBytes?: number;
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
    /**
     * Allocation-sampling profiles (30s, top allocating stacks). First capture
     * fires when a process crosses allocProfileFloorBytes (default 1GB) — well
     * BELOW the high-memory report threshold, because a fast leak's biggest
     * wave is often over before 1.5GB (a field case hit 1.8GB within 60s of
     * launch and the profile only caught the tail). Re-arms every +500MB of
     * further growth, max 3 captures per process kind per session.
     */
    onAllocProfile?: (report: { processType: string; bytes: number; profile: string }) => void;
    /** First allocation-profile trigger. Default 1GB. */
    allocProfileFloorBytes?: number;
    /**
     * MAIN-process emergency heap snapshot: when the V8 heap crosses this,
     * write ONE .heapsnapshot to userData/heap-snapshots (local only, never
     * uploaded) and report its path. Stop-the-world is acceptable here by
     * construction — the process is minutes from a fatal OOM anyway, and the
     * snapshot is the only artifact that names RETAINED objects rather than
     * allocation sites. Unset = disabled (PM-186's default stays).
     */
    emergencySnapshotBytes?: number;
    onEmergencySnapshot?: (report: { bytes: number; path: string }) => void;
}

let started = false;

export function isHeapSnapshotDiskBudgetAvailable(snapshotSizes: number[], budgetBytes: number, incomingBytes = 0): boolean {
    let used = 0;
    for (const size of snapshotSizes) {
        used += Math.max(0, size);
        if (used >= budgetBytes) return false;
    }
    // Snapshot size roughly tracks live heap. Reserve it before writing so a
    // later session cannot overshoot the budget by multiple gigabytes.
    return used + Math.max(0, incomingBytes) < budgetBytes;
}

export interface HeapSnapshotFile {
    name: string;
    size: number;
    mtimeMs: number;
}

/**
 * Which snapshot files to delete so the directory plus the next capture fits
 * the budget: the newest files are kept, the oldest go first. Before this the
 * budget only refused new captures and kept every old file, so a dev machine
 * piled up 364 snapshots (45 GB) that nothing ever removed.
 */
export function planHeapSnapshotPrune(files: HeapSnapshotFile[], budgetBytes: number, incomingBytes = 0): string[] {
    const newestFirst = [...files].sort((a, b) => b.mtimeMs - a.mtimeMs);
    const remove: string[] = [];
    let kept = Math.max(0, incomingBytes);
    for (const file of newestFirst) {
        const size = Math.max(0, file.size);
        if (kept + size < budgetBytes) kept += size;
        else remove.push(file.name);
    }
    return remove;
}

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
    const snapshotDiskBudgetBytes = opts.snapshotDiskBudgetBytes ?? 2 * 1024 * 1024 * 1024;

    const snapshotGuard = new HeapSnapshotGuard({ maxSnapshots, cooldownMs: snapshotCooldownMs });
    let prevUsed = 0;
    let prevLogged = Date.now();
    let mainThresholdTriggered = false;

    // File sink: same lines as stderr, but survivable in packaged builds.
    const memLogPath = path.join(app.getPath('userData'), 'memory.log');
    const MEM_LOG_MAX_BYTES = 5 * 1024 * 1024;
    // Appends are chained (order kept) and async: this runs every tick on the
    // main thread, and sync stat/append there showed up in stall profiles.
    let memLogChain: Promise<void> = Promise.resolve();
    const writeLine = (line: string) => {
        process.stderr.write(line);
        if (!opts.logToFile) return;
        const stamped = `${new Date().toISOString()} ${line}`;
        memLogChain = memLogChain
            .then(async () => {
                try {
                    if ((await fs.promises.stat(memLogPath)).size > MEM_LOG_MAX_BYTES) {
                        await fs.promises.rename(memLogPath, memLogPath + '.1'); // keep one previous generation
                    }
                } catch {
                    /* no file yet */
                }
                await fs.promises.appendFile(memLogPath, stamped);
            })
            .catch(() => {
                /* never let logging break the watcher */
            });
    };

    const highMemThreshold = opts.highMemoryThresholdBytes ?? 1.5 * 1024 * 1024 * 1024;
    const highMemReportedPids = new Set<number>();
    const allocProfileFloor = opts.allocProfileFloorBytes ?? 1 * 1024 * 1024 * 1024;
    const ALLOC_PROFILE_STEP = 500 * 1024 * 1024;
    const ALLOC_PROFILE_MAX = 3;
    const allocProfileState = new Map<string, { count: number; nextAt: number }>();
    const maybeCaptureAllocProfile = (processType: string, pid: number, bytes: number) => {
        if (!opts.onAllocProfile) return;
        const st = allocProfileState.get(processType) ?? { count: 0, nextAt: allocProfileFloor };
        if (bytes < st.nextAt || st.count >= ALLOC_PROFILE_MAX) return;
        let capture: Promise<string> | null = null;
        if (processType === 'main') {
            capture = captureAllocationProfile(30_000);
        } else if (processType === 'Tab') {
            const win = BrowserWindow.getAllWindows().find(w => !w.isDestroyed() && w.webContents.getOSProcessId() === pid);
            if (win) capture = captureRendererAllocationProfile(win.webContents, 30_000);
        }
        if (!capture) return;
        st.count += 1;
        st.nextAt = bytes + ALLOC_PROFILE_STEP;
        allocProfileState.set(processType, st);
        capture
            .then(profile => opts.onAllocProfile?.({ processType, bytes, profile }))
            .catch(err => process.stderr.write(`[heap] allocation profile (${processType}) failed: ${String(err)}\n`));
    };

    const snapDir = path.join(app.getPath('userData'), 'heap-snapshots');
    try {
        fs.mkdirSync(snapDir, { recursive: true });
    } catch {
        /* tolerate */
    }

    const listSnapshotFiles = (): HeapSnapshotFile[] =>
        fs
            .readdirSync(snapDir, { withFileTypes: true })
            .filter(entry => entry.isFile() && entry.name.endsWith('.heapsnapshot'))
            .map(entry => {
                const stat = fs.statSync(path.join(snapDir, entry.name));
                return { name: entry.name, size: stat.size, mtimeMs: stat.mtimeMs };
            });

    // Oldest-first pruning keeps the directory inside the budget; it runs
    // before every capture and once shortly after startup.
    const pruneSnapshots = (incomingBytes: number): HeapSnapshotFile[] => {
        const files = listSnapshotFiles();
        const remove = new Set(planHeapSnapshotPrune(files, snapshotDiskBudgetBytes, incomingBytes));
        if (remove.size === 0) return files;
        let freed = 0;
        const left: HeapSnapshotFile[] = [];
        for (const file of files) {
            if (!remove.has(file.name)) {
                left.push(file);
                continue;
            }
            try {
                fs.unlinkSync(path.join(snapDir, file.name));
                freed += file.size;
            } catch {
                left.push(file);
            }
        }
        writeLine(`[heap] pruned ${remove.size} old heap snapshot(s), freed ${fmt(freed)} (budget ${fmt(snapshotDiskBudgetBytes)})\n`);
        return left;
    };

    setTimeout(() => {
        try {
            pruneSnapshots(0);
        } catch (error) {
            writeLine(`[heap] snapshot prune failed: ${String(error)}\n`);
        }
    }, 5 * 60_000).unref();

    const hasSnapshotDiskBudget = (incomingBytes: number): boolean => {
        try {
            const snapshotSizes = pruneSnapshots(incomingBytes).map(file => file.size);
            if (!isHeapSnapshotDiskBudgetAvailable(snapshotSizes, snapshotDiskBudgetBytes, incomingBytes)) {
                const used = snapshotSizes.reduce((sum, size) => sum + size, 0);
                writeLine(
                    `[heap] snapshot disk budget exhausted (${fmt(used)} existing + ${fmt(incomingBytes)} estimated >= ${fmt(snapshotDiskBudgetBytes)}); capture skipped\n`
                );
                return false;
            }
            return true;
        } catch (error) {
            writeLine(`[heap] could not verify snapshot disk budget; capture skipped: ${String(error)}\n`);
            return false;
        }
    };

    // Emergency retained-object evidence: one local heap snapshot when main is
    // walking into the 4GB ceiling. Allocation profiles show WHO allocates;
    // only a snapshot shows what is still HELD.
    let emergencySnapshotDone = false;
    const maybeEmergencySnapshot = (usedBytes: number) => {
        if (!opts.emergencySnapshotBytes || emergencySnapshotDone || usedBytes < opts.emergencySnapshotBytes) return;
        emergencySnapshotDone = true;
        if (!hasSnapshotDiskBudget(usedBytes)) return;
        const fp = path.join(snapDir, `main-emergency-${new Date().toISOString().replace(/[:.]/g, '-')}-${fmt(usedBytes).replace(' ', '')}.heapsnapshot`);
        writeLine(`[heap:main] !!! emergency heap snapshot at ${fmt(usedBytes)} -> ${fp}\n`);
        try {
            v8.writeHeapSnapshot(fp);
            writeLine(`[heap:main] ✓ emergency snapshot written\n`);
            try {
                opts.onEmergencySnapshot?.({ bytes: usedBytes, path: fp });
            } catch {
                /* reporting must never break the watcher */
            }
        } catch (err) {
            writeLine(`[heap:main] emergency snapshot failed: ${String(err)}\n`);
        }
    };

    const maybeReportHighMemory = (processType: string, pid: number, bytes: number, snapshot: string) => {
        maybeCaptureAllocProfile(processType, pid, bytes);
        if (bytes <= highMemThreshold) return;
        if (!opts.onHighMemory || highMemReportedPids.has(pid)) return;
        highMemReportedPids.add(pid);
        try {
            opts.onHighMemory({ processType, pid, bytes, snapshot });
        } catch {
            /* reporting must never break the watcher */
        }
    };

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
            maybeEmergencySnapshot(used);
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
                    if (!hasSnapshotDiskBudget(used)) {
                        admission.release();
                        prevUsed = used;
                        prevLogged = now;
                        return;
                    }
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
                    if (!hasSnapshotDiskBudget(wsBytes)) {
                        admission.release();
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
