/**
 * Activity Rotator — storage tiering + quota enforcement.
 *
 * Policy:
 *   - Snapshots age from hot → warm → cold based on session start time.
 *   - Cold snapshots are deleted from disk (row + file).
 *   - If total bytes exceeds `maxTotalBytes`, oldest snapshots are deleted
 *     regardless of age until we drop under `targetTotalBytes`.
 *   - Sessions with zero remaining snapshots AND analysis_status in
 *     ('analyzed','not_worth','skipped') older than cold threshold are purged entirely.
 */

import { execFile } from 'child_process';
import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { nativeImage } from 'electron';
import type { ActivityStore, StorageTier } from './activityStore';

export interface RecompressTarget {
    maxWidth: number;
    maxHeight: number;
    jpegQuality: number;
}

/** A snapshot re-encoded as JPEG; null when it couldn't be read. */
export type Recompressor = (file: string, target: RecompressTarget) => Promise<{ jpeg: Buffer; width: number; height: number } | null>;

/** The largest size within the target box that keeps the aspect ratio, never upscaled. */
export function fitWithin(width: number, height: number, maxWidth: number, maxHeight: number): { width: number; height: number } {
    const scale = Math.min(1, maxWidth / width, maxHeight / height);
    return { width: Math.max(1, Math.round(width * scale)), height: Math.max(1, Math.round(height * scale)) };
}

function run(file: string, args: string[]): Promise<string> {
    return new Promise((resolve, reject) => {
        execFile(file, args, { timeout: 30_000, maxBuffer: 1024 * 1024 }, (err, stdout) => (err ? reject(err) : resolve(String(stdout))));
    });
}

/**
 * macOS: ImageIO in a `sips` child process. The full-size bitmap is decoded
 * and freed in that process, so a pass over hundreds of screenshots leaves
 * nothing behind in the server (alma-releases#552: decoding them in-process
 * took the server to 5 GB in seconds, ~1 GB of it never returned).
 */
export const sipsRecompressor: Recompressor = async (file, target) => {
    const info = await run('/usr/bin/sips', ['-g', 'pixelWidth', '-g', 'pixelHeight', file]);
    const w = Number(/pixelWidth:\s*(\d+)/.exec(info)?.[1]);
    const h = Number(/pixelHeight:\s*(\d+)/.exec(info)?.[1]);
    if (!(w > 0 && h > 0)) return null;
    const size = fitWithin(w, h, target.maxWidth, target.maxHeight);
    const out = path.join(os.tmpdir(), `alma-rotator-${process.pid}-${Date.now()}-${Math.random().toString(36).slice(2)}.jpg`);
    const args = ['-s', 'format', 'jpeg', '-s', 'formatOptions', String(Math.max(1, Math.min(100, target.jpegQuality)))];
    if (size.width !== w || size.height !== h) args.push('-z', String(size.height), String(size.width));
    try {
        await run('/usr/bin/sips', [...args, file, '--out', out]);
        const jpeg = await fs.promises.readFile(out);
        return jpeg.length ? { jpeg, ...size } : null;
    } finally {
        fs.promises.unlink(out).catch(() => {});
    }
};

/** Elsewhere: nativeImage in-process, one image at a time. */
export const nativeImageRecompressor: Recompressor = async (file, target) => {
    const img = nativeImage.createFromPath(file);
    if (img.isEmpty()) return null;
    const { width, height } = img.getSize();
    const size = fitWithin(width, height, target.maxWidth, target.maxHeight);
    const resized = size.width !== width || size.height !== height ? img.resize({ ...size, quality: 'good' }) : img;
    const jpeg = resized.toJPEG(target.jpegQuality);
    return jpeg.length ? { jpeg, ...resized.getSize() } : null;
};

export const defaultRecompressor: Recompressor =
    process.platform === 'darwin' && fs.existsSync('/usr/bin/sips') ? sipsRecompressor : nativeImageRecompressor;

/** Snapshots one pass re-encodes at most; the rest wait for the next pass. */
const MAX_RECOMPRESS_PER_PASS = 60;

/** Lets the event loop (and GC) run between images. */
const breathe = () => new Promise<void>(resolve => setImmediate(resolve));

export interface RotatorConfig {
    hotRetentionMs: number;
    warmRetentionMs: number;
    coldRetentionMs: number;
    maxTotalBytes: number;
    targetTotalBytes: number;
    checkIntervalMs: number;

    /** On demotion hot → warm, recompress snapshots to save space. */
    warmRecompress: { enabled: boolean; maxWidth: number; maxHeight: number; jpegQuality: number };
    /** On demotion warm → cold, recompress further. */
    coldRecompress: { enabled: boolean; maxWidth: number; maxHeight: number; jpegQuality: number };
}

export const DEFAULT_ROTATOR_CONFIG: RotatorConfig = {
    hotRetentionMs: 24 * 60 * 60 * 1000, // 24h
    warmRetentionMs: 7 * 24 * 60 * 60 * 1000, // 7d
    coldRetentionMs: 30 * 24 * 60 * 60 * 1000, // 30d (beyond this → deleted)
    maxTotalBytes: 10 * 1024 * 1024 * 1024, // 10 GB hard cap
    targetTotalBytes: Math.floor(7.5 * 1024 * 1024 * 1024), // 7.5 GB after cleanup
    checkIntervalMs: 30 * 60 * 1000, // every 30 min

    // Warm: ~1280x720 @ q40 — typically ~70% smaller than quality-55 full-res
    warmRecompress: { enabled: true, maxWidth: 1280, maxHeight: 720, jpegQuality: 40 },
    // Cold: ~640x360 @ q30 — ~90% smaller than original, still readable for OCR context
    coldRecompress: { enabled: true, maxWidth: 640, maxHeight: 360, jpegQuality: 30 },
};

export class ActivityRotator {
    private timer: NodeJS.Timeout | null = null;
    private running = false;

    constructor(
        private readonly store: ActivityStore,
        private readonly config: RotatorConfig = DEFAULT_ROTATOR_CONFIG,
        private readonly recompressor: Recompressor = defaultRecompressor
    ) {}

    start(): void {
        if (this.timer) return;
        // kick off an initial pass (non-blocking)
        setTimeout(() => this.runOnce().catch(err => console.error('[ActivityRotator] first pass error:', err)), 60_000);
        this.timer = setInterval(() => {
            this.runOnce().catch(err => console.error('[ActivityRotator] periodic error:', err));
        }, this.config.checkIntervalMs);
    }

    stop(): void {
        if (this.timer) {
            clearInterval(this.timer);
            this.timer = null;
        }
    }

    async runOnce(): Promise<{ demoted: number; deleted: number; bytesFreed: number; recompressed: number }> {
        if (this.running) {
            return { demoted: 0, deleted: 0, bytesFreed: 0, recompressed: 0 };
        }
        this.running = true;
        try {
            const t = Date.now();
            let demoted = 0;
            let deleted = 0;
            let bytesFreed = 0;
            let recompressed = 0;
            let encodes = 0;

            // Tier demotion (with optional recompression)
            for (const stage of [
                {
                    tier: 'hot' as StorageTier,
                    nextTier: 'warm' as StorageTier,
                    threshold: this.config.hotRetentionMs,
                    recompress: this.config.warmRecompress,
                },
                {
                    tier: 'warm' as StorageTier,
                    nextTier: 'cold' as StorageTier,
                    threshold: this.config.warmRetentionMs,
                    recompress: this.config.coldRecompress,
                },
            ]) {
                const batch = this.store.listSnapshotsForTier(stage.tier, 500);
                for (const snap of batch) {
                    if (t - snap.timestamp <= stage.threshold) continue;
                    let freed = 0;
                    if (stage.recompress.enabled && snap.filePath) {
                        // Out of budget for this pass: leave it in its tier, so
                        // the next pass recompresses it instead of skipping it.
                        if (encodes >= MAX_RECOMPRESS_PER_PASS) continue;
                        encodes++;
                        await breathe();
                        freed = await this.recompressSnapshot(snap.id, snap.filePath, snap.sizeBytes, stage.recompress, stage.nextTier);
                        if (freed > 0) {
                            recompressed++;
                            bytesFreed += freed;
                            continue; // recompress also sets tier
                        }
                    }
                    // Either recompression is disabled or failed — just flip the tier.
                    this.store.setSnapshotTier(snap.id, stage.nextTier);
                    demoted++;
                }
            }

            // Cold deletion
            const cold = this.store.listSnapshotsForTier('cold', 1000);
            for (const snap of cold) {
                if (t - snap.timestamp > this.config.coldRetentionMs) {
                    const freed = await this.deleteSnapshotFile(snap.filePath);
                    this.store.deleteSnapshot(snap.id);
                    deleted++;
                    bytesFreed += freed;
                }
            }

            // Quota enforcement — delete oldest snapshots until under target
            const total = this.store.totalStorageBytes();
            if (total > this.config.maxTotalBytes) {
                // Delete oldest snapshots (any tier) until we're under target
                let runningTotal = total;
                // Grab a large page of oldest snapshots across all tiers
                const oldest = [
                    ...this.store.listSnapshotsForTier('cold', 2000),
                    ...this.store.listSnapshotsForTier('warm', 2000),
                    ...this.store.listSnapshotsForTier('hot', 2000),
                ].sort((a, b) => a.timestamp - b.timestamp);

                for (const snap of oldest) {
                    if (runningTotal <= this.config.targetTotalBytes) break;
                    const freed = await this.deleteSnapshotFile(snap.filePath);
                    this.store.deleteSnapshot(snap.id);
                    deleted++;
                    bytesFreed += freed;
                    runningTotal -= snap.sizeBytes || freed;
                }
            }

            if (demoted || deleted || recompressed) {
                console.log(`[ActivityRotator] demoted=${demoted} recompressed=${recompressed} deleted=${deleted} bytesFreed=${bytesFreed}`);
            }
            return { demoted, deleted, bytesFreed, recompressed };
        } finally {
            this.running = false;
        }
    }

    /**
     * Re-encode a snapshot at a lower resolution + lower JPEG quality to save
     * disk space. Updates the DB (size_bytes, width/height, file_path, tier)
     * and returns bytes freed. Returns 0 if no-op / failed.
     */
    private async recompressSnapshot(id: string, filePath: string, currentBytes: number, target: RecompressTarget, nextTier: StorageTier): Promise<number> {
        try {
            const abs = path.isAbsolute(filePath) ? filePath : path.resolve(filePath);
            if (!fs.existsSync(abs)) return 0;

            const out = await this.recompressor(abs, target);
            if (!out) return 0;
            const { jpeg } = out;
            if (jpeg.length >= currentBytes) {
                // No benefit — leave the file alone, just flip the tier.
                this.store.setSnapshotTier(id, nextTier);
                return 0;
            }

            // Rewrite the file in place. If the source was .png, move to a .jpg
            // sibling so the extension reflects the new encoding.
            let newPath = abs;
            if (abs.toLowerCase().endsWith('.png')) {
                newPath = abs.replace(/\.png$/i, '.jpg');
            }
            fs.writeFileSync(newPath, jpeg);
            if (newPath !== abs) {
                try {
                    fs.unlinkSync(abs);
                } catch {
                    /* ignore */
                }
            }
            this.store.updateSnapshotAfterRecompress(id, {
                sizeBytes: jpeg.length,
                width: out.width,
                height: out.height,
                filePath: newPath,
                tier: nextTier,
            });
            return Math.max(0, currentBytes - jpeg.length);
        } catch (err) {
            console.error('[ActivityRotator] recompress failed for', id, err);
            return 0;
        }
    }

    private async deleteSnapshotFile(filePath: string): Promise<number> {
        if (!filePath) return 0;
        try {
            const abs = path.isAbsolute(filePath) ? filePath : path.resolve(filePath);
            if (fs.existsSync(abs)) {
                const size = fs.statSync(abs).size;
                fs.unlinkSync(abs);
                // Also try to clean up an empty parent day-dir
                const dir = path.dirname(abs);
                try {
                    const entries = fs.readdirSync(dir);
                    if (entries.length === 0) fs.rmdirSync(dir);
                } catch {
                    /* ignore */
                }
                return size;
            }
        } catch (err) {
            console.error('[ActivityRotator] file delete error for', filePath, err);
        }
        return 0;
    }
}
