/**
 * Keeps MacUpdater's differential download honest about its base.
 *
 * MacUpdater diffs the new zip against `{cache}/update.zip`, using the blockmap
 * of `app.getVersion()` as the description of that file — it never checks that
 * the file *is* that version. Whenever it is not (a zip downloaded but never
 * restarted into before the next release shipped, an old pre-warm, a cache
 * cleaner), every block fails the closing sha512 check, electron-updater logs
 * "Cannot download differentially, fallback to full download" to a console
 * nobody sees, and the full zip is fetched — which then becomes the base,
 * stale again by the next release. That is the "这几个版本都在进行全量下载" Been
 * reported from 0.4.92.
 *
 * This module labels the base (`update.zip.version` sidecar), identifies
 * unlabelled bases by size against the feed's blockmaps, and points
 * electron-updater at the blockmap of the base it actually has for the
 * duration of a download. It takes everything it needs from a context object
 * so the very same code can run against a throwaway MacUpdater + cache dir
 * inside a dev instance.
 */
import { existsSync, mkdirSync, readFileSync, statSync, unlinkSync, writeFileSync } from 'fs';
import { join } from 'path';
import { gunzipSync } from 'node:zlib';
import type { AppUpdater, UpdateInfo } from 'electron-updater';
import {
    UPDATE_BASE_SIDECAR_NAME,
    blockmapTotalSize,
    candidateBaseVersions,
    parseBaseSidecar,
    pickRescueArtifact,
    planDifferentialBase,
    serializeBaseSidecar,
    type DifferentialBasePlan,
    type UpdateBaseSidecar,
} from './update-artifact';

export interface DifferentialBaseLogger {
    info: (message: string) => void;
    warn: (message: string) => void;
}

export interface DifferentialBaseContext {
    /** electron-updater's cache dir, the one holding `update.zip`. */
    cacheDir: string;
    /** Lower-cased artifact name prefix (`alma` in `alma-0.4.92-mac-arm64.zip`). */
    artifactName: string;
    appVersion: string;
    arch: 'arm64' | 'x64';
    /** Feed base url with trailing slash; undefined when unknown (no probing then). */
    baseUrl: string | undefined;
    fetch: typeof fetch;
    log: DifferentialBaseLogger;
}

export class DifferentialBaseKeeper {
    constructor(private readonly ctx: DifferentialBaseContext) {}

    get updateZipPath(): string {
        return join(this.ctx.cacheDir, 'update.zip');
    }

    get sidecarPath(): string {
        return join(this.ctx.cacheDir, UPDATE_BASE_SIDECAR_NAME);
    }

    readSidecar(): UpdateBaseSidecar | null {
        try {
            return parseBaseSidecar(readFileSync(this.sidecarPath, 'utf-8'));
        } catch {
            return null;
        }
    }

    writeSidecar(sidecar: UpdateBaseSidecar) {
        try {
            mkdirSync(this.ctx.cacheDir, { recursive: true });
            writeFileSync(this.sidecarPath, serializeBaseSidecar(sidecar));
            this.ctx.log.info(`Differential base is now v${sidecar.version} (${sidecar.size} bytes)`);
        } catch (error) {
            this.ctx.log.warn(`Failed to write base sidecar: ${errorMessage(error)}`);
        }
    }

    private baseSize(): number | undefined {
        try {
            const size = statSync(this.updateZipPath).size;
            return size > 0 ? size : undefined;
        } catch {
            return undefined;
        }
    }

    /**
     * After `update-downloaded` MacUpdater has copied the downloaded zip over
     * `update.zip`. Label it — but only when the file on disk has the size the
     * feed announced for that zip, so an interrupted copy cannot earn a
     * confident label.
     */
    recordDownloadedBase(info: UpdateInfo) {
        try {
            const zipEntry = pickRescueArtifact('darwin', this.ctx.arch, info.files ?? []);
            const size = this.baseSize();
            if (size === undefined || (zipEntry?.size !== undefined && zipEntry.size !== size)) {
                this.ctx.log.warn(`update.zip is ${size ?? 'missing'} but the v${info.version} zip is ${zipEntry?.size} bytes; leaving the base unlabelled`);
                this.clearSidecar();
                return;
            }
            this.writeSidecar({ version: info.version, arch: this.ctx.arch, size });
        } catch (error) {
            this.ctx.log.warn(`Could not label the downloaded base: ${errorMessage(error)}`);
        }
    }

    discardBase() {
        this.clearSidecar();
        try {
            if (existsSync(this.updateZipPath)) unlinkSync(this.updateZipPath);
        } catch (error) {
            // Left in place, MacUpdater diffs against it, fails the sha512 check and downloads in full anyway.
            this.ctx.log.warn(`Could not discard update.zip: ${errorMessage(error)}`);
        }
    }

    clearSidecar() {
        try {
            if (existsSync(this.sidecarPath)) unlinkSync(this.sidecarPath);
        } catch {
            /* nothing to clear */
        }
    }

    /**
     * Legacy bases (written before the sidecar existed) are identified by size
     * against the feed's blockmaps — each describes the exact byte length of
     * its zip. Returns the version, `null` when no candidate matches, and
     * `undefined` when nothing could be checked (no url, offline).
     */
    async identifyBaseBySize(baseSize: number, newVersion: string): Promise<string | null | undefined> {
        const { baseUrl, artifactName, appVersion, arch, fetch, log } = this.ctx;
        if (!baseUrl) return undefined;
        let checked = 0;
        for (const version of candidateBaseVersions(appVersion, newVersion)) {
            const url = new URL(`${artifactName}-${version}-mac-${arch}.zip.blockmap`, baseUrl).toString();
            try {
                const response = await fetch(url, { headers: { 'x-alma-timeout-ms': '20000', 'x-alma-retry-attempts': '0' } });
                if (response.status === 404) continue;
                if (!response.ok) throw new Error(`HTTP ${response.status}`);
                const body = Buffer.from(await response.arrayBuffer());
                const json = JSON.parse(gunzipSync(body).toString('utf-8'));
                checked++;
                if (blockmapTotalSize(json) === baseSize) {
                    log.info(`update.zip (${baseSize} bytes) matches the v${version} blockmap`);
                    return version;
                }
            } catch (error) {
                log.warn(`Blockmap probe for v${version} failed: ${errorMessage(error)}`);
                if (checked === 0) return undefined; // offline: don't guess, let electron-updater try
            }
        }
        log.warn(`update.zip (${baseSize} bytes) matches none of the ${checked} blockmaps probed`);
        return null;
    }

    async plan(info: UpdateInfo): Promise<DifferentialBasePlan> {
        const { appVersion, arch } = this.ctx;
        const baseSize = this.baseSize();
        const sidecar = this.readSidecar();
        let plan = planDifferentialBase(appVersion, arch, baseSize, sidecar, undefined);
        if (plan.kind === 'as-is' && baseSize !== undefined && !(sidecar && sidecar.size === baseSize)) {
            // Unlabelled base: find out what it is before electron-updater bets
            // ~50MB of range requests on the assumption that it is appVersion.
            const identified = await this.identifyBaseBySize(baseSize, info.version);
            plan = planDifferentialBase(appVersion, arch, baseSize, sidecar, identified);
            if (identified) this.writeSidecar({ version: identified, arch, size: baseSize });
        }
        return plan;
    }

    /**
     * Runs `download` with electron-updater pointed at the base we actually
     * have. After construction `AppUpdater.app.version` is read in exactly one
     * place — to build the old blockmap URL — so shadowing the adapter's getter
     * for the duration of the download makes the diff run against the right
     * blockmap. `checkForUpdates` compares against `currentVersion`, captured in
     * the constructor, so the override cannot turn an update into a "downgrade".
     */
    async withDifferentialBase<T>(updater: AppUpdater, info: UpdateInfo, download: () => Promise<T>): Promise<T> {
        const { log, appVersion } = this.ctx;
        let plan: DifferentialBasePlan;
        try {
            plan = await this.plan(info);
        } catch (error) {
            log.warn(`Differential base planning failed: ${errorMessage(error)}`);
            return download();
        }
        const adapter = updater.app as unknown as Record<string, unknown>;
        let overridden = false;
        switch (plan.kind) {
            case 'as-is':
                log.info(`Differential base: update.zip is v${appVersion} (running version); diffing as usual`);
                break;
            case 'none':
                log.info('Differential base: no update.zip; this download is full and becomes the next base');
                break;
            case 'override':
                log.info(`Differential base: update.zip is v${plan.baseVersion}, not v${appVersion}; diffing against the v${plan.baseVersion} blockmap`);
                Object.defineProperty(adapter, 'version', { get: () => plan.baseVersion, configurable: true, enumerable: true });
                overridden = true;
                break;
            case 'disable':
                // Delete the base rather than setting disableDifferentialDownload: with that flag
                // MacUpdater also skips copying the finished zip over update.zip, so the unusable
                // base survived and every later update was a full download again (ydzh: '更新的话每次
                // 都是400多M'). Without a base this download is full and becomes the next base.
                log.warn(`Differential base: ${plan.reason}; discarding update.zip, this download is full and becomes the next base`);
                this.discardBase();
                break;
        }
        try {
            return await download();
        } finally {
            if (overridden) delete adapter.version;
        }
    }
}

function errorMessage(error: unknown): string {
    return error instanceof Error ? error.message : String(error);
}
