import { afterEach, describe, expect, it } from 'vitest';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { getShellSnapshot, killShell, startBackgroundCommand, waitForShellSnapshot } from './shellManager';
import { shellQuote } from './runningCli';

const shells: string[] = [];
const directories: string[] = [];

async function gatedShell() {
    const directory = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-shell-wait-'));
    directories.push(directory);
    const release = path.join(directory, 'release');
    const snapshot = await startBackgroundCommand(
        `printf 'ready\\n'; while [ ! -f ${shellQuote(release)} ]; do sleep 0.01; done; printf 'finished\\n'; exit 7`,
        'controlled shell output wait',
        10_000
    );
    shells.push(snapshot.id);
    const deadline = Date.now() + 8000;
    while (!getShellSnapshot(snapshot.id)?.stdout.includes('ready')) {
        if (Date.now() > deadline) throw new Error('Shell did not reach its release gate');
        await new Promise(resolve => setTimeout(resolve, 20));
    }
    return { id: snapshot.id, release };
}

afterEach(async () => {
    for (const id of shells.splice(0)) {
        killShell(id);
        await waitForShellSnapshot(id, 5000);
    }
    for (const directory of directories.splice(0)) fs.rmSync(directory, { recursive: true, force: true });
});

describe('bounded event-driven background shell observation', () => {
    it('waits without blocking the event loop and returns final output and exit code', async () => {
        const { id, release } = await gatedShell();
        let settled = false;
        const waiting = waitForShellSnapshot(id, 5000).then(snapshot => {
            settled = true;
            return snapshot;
        });
        await new Promise(resolve => setTimeout(resolve, 40));
        expect(settled).toBe(false);
        expect(getShellSnapshot(id)?.running).toBe(true);
        fs.writeFileSync(release, 'release');
        const final = await waiting;
        expect(final).toMatchObject({ running: false, exitCode: 7, stdout: 'ready\nfinished\n', timedOut: false });
        expect(final?.finishedAt).toBeTruthy();
        expect(await waitForShellSnapshot(id, 5000)).toEqual(final);
    }, 15_000);

    it('an observation timeout returns running and never kills or marks the shell timed out', async () => {
        const { id, release } = await gatedShell();
        const result = await waitForShellSnapshot(id, 30);
        expect(result).toMatchObject({ running: true, stdout: 'ready\n', timedOut: false });
        expect(result?.finishedAt).toBeUndefined();
        fs.writeFileSync(release, 'release');
        expect(await waitForShellSnapshot(id, 5000)).toMatchObject({ running: false, exitCode: 7 });
    }, 15_000);

    it('cancelling observation rejects promptly but leaves the same shell running', async () => {
        const { id, release } = await gatedShell();
        const controller = new AbortController();
        const reason = new Error('test turn superseded');
        const waiting = waitForShellSnapshot(id, 5000, controller.signal);
        const rejection = expect(waiting).rejects.toBe(reason);
        controller.abort(reason);
        await rejection;
        expect(getShellSnapshot(id)).toMatchObject({ running: true, timedOut: false });
        fs.writeFileSync(release, 'release');
        expect(await waitForShellSnapshot(id, 5000)).toMatchObject({ running: false, exitCode: 7 });
    }, 15_000);

    it('simultaneous observers all receive the same close; one cancellation cannot cancel the other', async () => {
        const { id, release } = await gatedShell();
        const controller = new AbortController();
        const cancelled = waitForShellSnapshot(id, 5000, controller.signal);
        const rejection = expect(cancelled).rejects.toBeTruthy();
        const waiting = Array.from({ length: 3 }, () => waitForShellSnapshot(id, 5000));
        controller.abort();
        await rejection;
        fs.writeFileSync(release, 'release');
        const finals = await Promise.all(waiting);
        expect(finals.every(final => final?.running === false && final.exitCode === 7)).toBe(true);
        expect(finals[0]).toEqual(finals[2]);
    }, 15_000);

    it('zero wait reads progress immediately and actual kill settles observers with a signal', async () => {
        const { id } = await gatedShell();
        expect(await waitForShellSnapshot(id, 0)).toMatchObject({ running: true });
        const waiting = waitForShellSnapshot(id, 5000);
        expect(killShell(id).killed).toBe(true);
        const final = await waiting;
        expect(final?.running).toBe(false);
        expect(final?.signal).toBeTruthy();
        expect(final?.finishedAt).toBeTruthy();
    }, 15_000);

    it('unknown ids do not allocate a wait and already aborted reads reject', async () => {
        expect(await waitForShellSnapshot('nonexistent-owned-fixture', 30_000)).toBeUndefined();
        const controller = new AbortController();
        controller.abort();
        await expect(waitForShellSnapshot('nonexistent-owned-fixture', 30_000, controller.signal)).rejects.toMatchObject({ name: 'AbortError' });
    });

    it.each([-1, 60_001, Infinity, NaN, 1.5])('rejects invalid observation deadline %s', async timeout => {
        await expect(waitForShellSnapshot('nonexistent-owned-fixture', timeout)).rejects.toThrow('between 0 and 60000');
    });
});
