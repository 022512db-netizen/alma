/**
 * The native desktop app's backend (the headless server, with the electron
 * shim as `electron`) and a Computer Use helper an earlier Alma left behind.
 *
 * Discord deentu: after updating the Mac from the phone, the phone's remote
 * desktop was refused ("no permission") although Alma held Screen Recording;
 * only quitting and reopening Alma by hand brought it back. The helper the
 * old Alma's server had spawned outlived it (a plain process.exit does not
 * stop it) and the new server adopted it through its socket, while macOS
 * kept charging its grants to the replaced app. adoptOrReplace was meant to
 * catch exactly that, but the shim had no isTrustedAccessibilityClient: the
 * check threw, and the spawn that followed lost the race to the orphan.
 */

import { createHash } from 'node:crypto';
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, unlinkSync, writeFileSync } from 'node:fs';
import { createServer, type Server, type Socket } from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('electron', async () => await import('../headless/electron-shim'));

// The daemon is macOS-only; the manager checks process.platform per call.
const realPlatform = process.platform;
const realResources = (process as { resourcesPath?: string }).resourcesPath;

interface Orphan {
    server: Server;
    cmds: string[];
}

function startOrphan(sock: string, perms: { screen_recording: boolean; accessibility: boolean }): Promise<Orphan> {
    const cmds: string[] = [];
    const conns = new Set<Socket>();
    const server = createServer(c => {
        conns.add(c);
        c.on('error', () => {});
        c.on('close', () => conns.delete(c));
        let buf = '';
        c.on('data', d => {
            buf += d.toString();
            let i: number;
            while ((i = buf.indexOf('\n')) >= 0) {
                const req = JSON.parse(buf.slice(0, i)) as { id: string; cmd: string };
                buf = buf.slice(i + 1);
                cmds.push(req.cmd);
                const data = req.cmd === 'permissions' ? perms : req.cmd === 'ping' ? { version: 'orphan', uptime_s: 1, pong: true } : {};
                c.write(JSON.stringify({ id: req.id, ok: true, data }) + '\n');
                if (req.cmd === 'shutdown') {
                    // As Daemon.swift: stop listening, unlink, drop clients.
                    server.close();
                    try {
                        unlinkSync(sock);
                    } catch {
                        /* already gone */
                    }
                    for (const s of conns) s.destroy();
                }
            }
        });
    });
    return new Promise((resolve, reject) => {
        server.once('error', reject);
        server.listen(sock, () => resolve({ server, cmds }));
    });
}

// A stand-in helper binary: like the real one it unlinks the socket and binds
// it, answers ping with its own version, and exits on shutdown.
function fakeHelper(pidFile: string): string {
    return `#!${process.execPath}
const net = require('net'), fs = require('fs');
const sock = process.argv[process.argv.indexOf('--socket') + 1];
try { fs.unlinkSync(sock); } catch {}
fs.writeFileSync(${JSON.stringify(pidFile)}, String(process.pid));
const srv = net.createServer(c => {
  let buf = '';
  c.on('error', () => {});
  c.on('data', d => {
    buf += d;
    let i;
    while ((i = buf.indexOf('\\n')) >= 0) {
      const r = JSON.parse(buf.slice(0, i));
      buf = buf.slice(i + 1);
      const data = r.cmd === 'ping' ? { version: 'fresh', uptime_s: 0, pong: true }
        : r.cmd === 'permissions' ? { screen_recording: true, accessibility: true } : {};
      c.write(JSON.stringify({ id: r.id, ok: true, data }) + '\\n');
      if (r.cmd === 'shutdown') { srv.close(); try { fs.unlinkSync(sock); } catch {} process.exit(0); }
    }
  });
});
srv.listen(sock);
process.on('SIGTERM', () => process.exit(0));
`;
}

function alive(pid: number): boolean {
    try {
        process.kill(pid, 0);
        return true;
    } catch {
        return false;
    }
}

async function waitFor(cond: () => boolean, ms: number): Promise<boolean> {
    const end = Date.now() + ms;
    while (Date.now() < end) {
        if (cond()) return true;
        await new Promise(r => setTimeout(r, 25));
    }
    return cond();
}

describe.skipIf(realPlatform === 'win32')('computer-use daemon left by an earlier Alma (headless server)', () => {
    let dir: string;
    let sock: string;
    let pidFile: string;
    let orphan: Orphan | null = null;

    beforeEach(() => {
        vi.resetModules();
        // Short: macOS caps a Unix socket path at 104 bytes.
        dir = mkdtempSync(path.join(realPlatform === 'darwin' ? '/tmp' : os.tmpdir(), 'cu-'));
        const helper = path.join(dir, 'res', 'Alma Computer Use.app', 'Contents', 'MacOS', 'AlmaComputerUse');
        mkdirSync(path.dirname(helper), { recursive: true });
        pidFile = path.join(dir, 'helper.pid');
        writeFileSync(helper, fakeHelper(pidFile));
        chmodSync(helper, 0o755);
        sock = path.join(dir, `computer-use-${createHash('sha1').update(helper).digest('hex').slice(0, 8)}.sock`);
        process.env.ALMA_DATA_DIR = dir;
        (process as { resourcesPath?: string }).resourcesPath = path.join(dir, 'res');
        Object.defineProperty(process, 'platform', { value: 'darwin', configurable: true });
    });

    afterEach(async () => {
        const { stopComputerUseForExit } = await import('./computerUseManager');
        await stopComputerUseForExit(1_000);
        if (existsSync(pidFile)) {
            const pid = Number(readFileSync(pidFile, 'utf8'));
            if (alive(pid)) process.kill(pid, 'SIGKILL');
        }
        orphan?.server.close();
        orphan = null;
        Object.defineProperty(process, 'platform', { value: realPlatform, configurable: true });
        (process as { resourcesPath?: string }).resourcesPath = realResources;
        delete process.env.ALMA_DATA_DIR;
        rmSync(dir, { recursive: true, force: true });
    });

    it('replaces a daemon that lacks the grants the app holds', async () => {
        orphan = await startOrphan(sock, { screen_recording: false, accessibility: false });
        const { powerMonitor } = (await import('electron')) as unknown as {
            powerMonitor: { nativeUpdate(u: object): string | null };
        };
        // The native app's power feed: Alma holds both grants.
        expect(powerMonitor.nativeUpdate({ screenAccess: true, accessibility: true })).toBeNull();

        const { computerUseManager } = await import('./computerUseManager');
        const pong = await computerUseManager.ping();

        expect(pong.version).toBe('fresh');
        expect(orphan.cmds).toContain('shutdown');
    });

    it('keeps a daemon that holds every grant the app holds', async () => {
        orphan = await startOrphan(sock, { screen_recording: true, accessibility: true });
        const { powerMonitor } = (await import('electron')) as unknown as {
            powerMonitor: { nativeUpdate(u: object): string | null };
        };
        powerMonitor.nativeUpdate({ screenAccess: true, accessibility: true });

        const { computerUseManager } = await import('./computerUseManager');
        const pong = await computerUseManager.ping();

        expect(pong.version).toBe('orphan');
        expect(orphan.cmds).not.toContain('shutdown');
        expect(existsSync(pidFile)).toBe(false);
    });

    it('stops the daemon it spawned when the server exits', async () => {
        const { computerUseManager, stopComputerUseForExit } = await import('./computerUseManager');
        expect((await computerUseManager.ping()).version).toBe('fresh');
        const pid = Number(readFileSync(pidFile, 'utf8'));
        expect(alive(pid)).toBe(true);

        await stopComputerUseForExit(2_000);

        expect(await waitFor(() => !alive(pid), 3_000)).toBe(true);
        // Quitting: nothing may spawn a new one from a dying process.
        await expect(computerUseManager.ping()).rejects.toMatchObject({ code: 'helper_stopped' });
    });
});
