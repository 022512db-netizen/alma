/**
 * Runtime repair for electron-updater's RPM installer.
 *
 * Upstream's RpmUpdater.doInstall (electron-updater 6.6.2) does:
 *
 *     const packageManager = this.spawnSyncLog("which zypper");
 *     if (!packageManager) {
 *         const packageManager = this.spawnSyncLog("which dnf || which yum");
 *         ...
 *
 * The dnf/yum fallback is unreachable: spawnSyncLog THROWS on a non-zero exit
 * (BaseUpdater.spawnSyncLog), and `which zypper` exits 1 on every distro that
 * isn't openSUSE. So on Fedora/RHEL/CentOS the in-app update dies with
 * "Command which zypper exited with code 1" — the user sees a failure whose
 * text names a package manager their distro is not supposed to have.
 *
 * This replaces doInstall with the same shape upstream intended, but probing
 * without throwing and in the order that matches reality: dnf → yum → zypper.
 * A missing package manager is a normal answer, not an error.
 *
 * Scope: Linux + RPM installs only. Everything else is untouched, so if
 * upstream fixes this the patch simply stops finding its target and logs why.
 */
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';

// The main bundle is ESM: a bare `require` is undefined there, which made this
// patch throw into its own catch and silently never apply.
const require = createRequire(import.meta.url);

export interface RpmPatchLogger {
    info: (message: string) => void;
    warn: (message: string) => void;
    error: (message: string) => void;
}

/** Resolve from PATH without synchronously spawning during update handling. */
function whichPath(name: string): string | null {
    for (const directory of (process.env.PATH || '').split(path.delimiter).filter(Boolean)) {
        const candidate = path.join(directory, name);
        if (fs.existsSync(candidate)) return candidate;
    }
    return null;
}

/** The bits of electron-updater's BaseUpdater the patched install touches. */
interface UpdaterInternals {
    installerPath: string | null;
    wrapSudo(): string;
    spawnSyncLog(cmd: string, args?: string[], env?: Record<string, string>): string;
    dispatchError(error: Error): void;
    app: { relaunch(): void };
}

export interface PackageManagerPlan {
    /** Absolute path to the package manager binary. */
    path: string;
    /** Argv (after the binary) for installing `installerPath`. */
    args: (installerPath: string) => string[];
}

/**
 * Pick the installer command for this machine. Ordered by what actually owns
 * RPM installs on each distro family; `rpm` itself is the last resort so a
 * machine with none of the high-level managers can still update.
 */
export function planRpmInstall(probe: (name: string) => string | null = whichPath): PackageManagerPlan | null {
    const dnf = probe('dnf');
    if (dnf) return { path: dnf, args: p => ['-y', 'install', p] };

    const yum = probe('yum');
    if (yum) return { path: yum, args: p => ['-y', 'install', p] };

    const zypper = probe('zypper');
    if (zypper) return { path: zypper, args: p => ['--no-refresh', 'install', '--allow-unsigned-rpm', '-y', '-f', p] };

    const rpm = probe('rpm');
    if (rpm) return { path: rpm, args: p => ['-Uvh', '--force', '--nodeps', p] };

    return null;
}

/**
 * Swap in the corrected doInstall. Call once, before any update is installed.
 * Safe to call on every platform: it no-ops off Linux and reports honestly if
 * the upstream shape it patches has changed.
 */
export function applyRpmUpdaterPatch(logger: RpmPatchLogger): void {
    if (process.platform !== 'linux') return;
    try {
        const mod = require('electron-updater/out/RpmUpdater');
        const RpmUpdater = mod?.RpmUpdater;
        if (!RpmUpdater?.prototype?.doInstall) {
            logger.warn('[RpmPatch] RpmUpdater.doInstall not found — leaving electron-updater as-is');
            return;
        }
        if (RpmUpdater.prototype.__almaPatched) return;

        RpmUpdater.prototype.doInstall = function patchedDoInstall(this: UpdaterInternals, options: { isForceRunAfter?: boolean }): boolean {
            const installerPath: string | null = this.installerPath;
            if (installerPath == null) {
                this.dispatchError(new Error("No valid update available, can't quit and install"));
                return false;
            }
            const plan = planRpmInstall();
            if (!plan) {
                this.dispatchError(
                    new Error('No usable package manager found for the RPM update (looked for dnf, yum, zypper, rpm). Install the downloaded package manually.')
                );
                return false;
            }
            logger.info(`[RpmPatch] installing via ${plan.path}`);
            try {
                const sudo: string = this.wrapSudo();
                // pkexec doesn't want the command wrapped in quotes — same rule
                // as upstream, kept so behaviour matches on the sudo side.
                const wrapper = /pkexec/i.test(sudo) ? '' : '"';
                const cmd = [plan.path, ...plan.args(installerPath)];
                this.spawnSyncLog(sudo, [`${wrapper}/bin/bash`, '-c', `'${cmd.join(' ')}'${wrapper}`]);
            } catch (err) {
                this.dispatchError(err instanceof Error ? err : new Error(String(err)));
                return false;
            }
            if (options.isForceRunAfter) {
                this.app.relaunch();
            }
            return true;
        };
        RpmUpdater.prototype.__almaPatched = true;
        logger.info('[RpmPatch] RPM installer patched (dnf → yum → zypper → rpm)');
    } catch (err) {
        // Not fatal: a machine that never installs an RPM update is unaffected.
        logger.warn(`[RpmPatch] could not patch RpmUpdater: ${err instanceof Error ? err.message : String(err)}`);
    }
}
