import { describe, it, expect, afterEach } from 'vitest';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import {
    setBackgroundResumeHandler,
    setBackgroundConsumedHandler,
    notifyBackgroundTaskConsumed,
    type BackgroundCompletion,
} from '../services/backgroundTaskResume';
import { startBackgroundCommand, getShellSnapshot, markShellOutputRead, killShell } from './shellManager';
import { shellQuote } from './runningCli';

async function readBeforeExit(text: string, tail: string, threadId: string) {
    const directory = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-watermark-gate-'));
    const release = path.join(directory, 'release');
    let id: string | undefined;
    try {
        const snap = await startBackgroundCommand(
            `echo ${shellQuote(text)}; while [ ! -f ${shellQuote(release)} ]; do sleep 0.01; done; ${tail || ':'}`,
            'explicit output-read gate',
            10_000,
            threadId
        );
        id = snap.id;
        const start = Date.now();
        while (!getShellSnapshot(id)?.stdout.includes(text)) {
            if (Date.now() - start > 8000 || !getShellSnapshot(id)?.running) throw new Error('Expected output never arrived before exit');
            await new Promise(resolve => setTimeout(resolve, 20));
        }
        expect(getShellSnapshot(id)?.running).toBe(true);
        markShellOutputRead(id);
        fs.writeFileSync(release, 'release');
        await waitForShellDone(id);
        await new Promise(resolve => setTimeout(resolve, 150));
        return id;
    } finally {
        if (id) killShell(id);
        fs.rmSync(directory, { recursive: true, force: true });
    }
}

async function waitForShellDone(id: string, ms = 8000) {
    const start = Date.now();
    while (Date.now() - start < ms) {
        const s = getShellSnapshot(id);
        if (s && !s.running) return s;
        await new Promise(r => setTimeout(r, 50));
    }
    throw new Error(`shell ${id} did not finish in time`);
}

describe('background shell completion → thread resume signal', () => {
    afterEach(() => setBackgroundResumeHandler(null));

    it('fires a completion carrying the originThreadId so the turn can be resumed', async () => {
        const seen: BackgroundCompletion[] = [];
        setBackgroundResumeHandler(c => seen.push(c));

        const snap = await startBackgroundCommand('echo hello-bg', 'test echo', undefined, 'thread-xyz');
        await waitForShellDone(snap.id);
        await new Promise(r => setTimeout(r, 150)); // let finalizeShell flush the notify

        const mine = seen.find(c => c.id === snap.id);
        expect(mine).toBeTruthy();
        expect(mine!.threadId).toBe('thread-xyz');
        expect(mine!.kind).toBe('shell');
        expect(mine!.ok).toBe(true);
    });

    it('does NOT fire for a shell with no originThreadId (subagent/transient shell)', async () => {
        const seen: BackgroundCompletion[] = [];
        setBackgroundResumeHandler(c => seen.push(c));

        const snap = await startBackgroundCommand('echo no-thread', 'test echo'); // no originThreadId
        await waitForShellDone(snap.id);
        await new Promise(r => setTimeout(r, 150));

        expect(seen.find(c => c.id === snap.id)).toBeUndefined();
    });

    it('reports ok=false for a command that exits non-zero', async () => {
        const seen: BackgroundCompletion[] = [];
        setBackgroundResumeHandler(c => seen.push(c));

        const snap = await startBackgroundCommand('exit 3', 'failing cmd', undefined, 'thread-fail');
        await waitForShellDone(snap.id);
        await new Promise(r => setTimeout(r, 150));

        const mine = seen.find(c => c.id === snap.id);
        expect(mine).toBeTruthy();
        expect(mine!.ok).toBe(false);
        expect(mine!.killed).toBeFalsy();
    });

    it('reports killed=true when the shell dies by timeout, not its own exit', async () => {
        const seen: BackgroundCompletion[] = [];
        setBackgroundResumeHandler(c => seen.push(c));

        const snap = await startBackgroundCommand('sleep 30', 'hung cmd', 300, 'thread-kill');
        await waitForShellDone(snap.id, 5000);
        await new Promise(r => setTimeout(r, 150));

        const mine = seen.find(c => c.id === snap.id);
        expect(mine).toBeTruthy();
        expect(mine!.ok).toBe(false);
        expect(mine!.killed).toBe(true);
    });
});

describe('read watermark → fullyRead on the completion', () => {
    afterEach(() => setBackgroundResumeHandler(null));

    it('reports fullyRead=true when the model read ALL output before the exit', async () => {
        const seen: BackgroundCompletion[] = [];
        setBackgroundResumeHandler(c => seen.push(c));

        // Synchronize with actual output, not a 200ms guess about login-shell
        // startup under build/CI load. The child cannot exit until after the read.
        const id = await readBeforeExit('result-0', '', 'thread-watermark');

        const mine = seen.find(c => c.id === id);
        expect(mine).toBeTruthy();
        expect(mine!.ok).toBe(true);
        expect(mine!.fullyRead).toBe(true);
    }, 20_000);

    it('reports fullyRead=false when output arrived after the last read', async () => {
        const seen: BackgroundCompletion[] = [];
        setBackgroundResumeHandler(c => seen.push(c));

        const id = await readBeforeExit('first', 'echo late-news', 'thread-partial');

        const mine = seen.find(c => c.id === id);
        expect(mine).toBeTruthy();
        expect(mine!.fullyRead).toBe(false);
    }, 20_000);

    it('reports fullyRead=false when the output was never read at all', async () => {
        const seen: BackgroundCompletion[] = [];
        setBackgroundResumeHandler(c => seen.push(c));

        const snap = await startBackgroundCommand('echo unread', 'never read', undefined, 'thread-unread');
        await waitForShellDone(snap.id);
        await new Promise(r => setTimeout(r, 150));

        const mine = seen.find(c => c.id === snap.id);
        expect(mine).toBeTruthy();
        expect(mine!.fullyRead).toBe(false);
    });
});

describe('background task consumed → resume suppression signal', () => {
    afterEach(() => setBackgroundConsumedHandler(null));

    it('forwards the task id to the registered consumed handler', () => {
        const consumed: string[] = [];
        setBackgroundConsumedHandler(id => consumed.push(id));

        notifyBackgroundTaskConsumed('task-abc');

        expect(consumed).toEqual(['task-abc']);
    });

    it('is a no-op when no handler is registered or the id is empty', () => {
        // no handler registered
        expect(() => notifyBackgroundTaskConsumed('task-xyz')).not.toThrow();

        const consumed: string[] = [];
        setBackgroundConsumedHandler(id => consumed.push(id));
        notifyBackgroundTaskConsumed('');
        expect(consumed).toEqual([]);
    });
});
