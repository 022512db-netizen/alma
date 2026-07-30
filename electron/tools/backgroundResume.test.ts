import { describe, it, expect, afterEach } from 'vitest';
import {
    setBackgroundResumeHandler,
    setBackgroundConsumedHandler,
    notifyBackgroundTaskConsumed,
    type BackgroundCompletion,
} from '../services/backgroundTaskResume';
import { startBackgroundCommand, getShellSnapshot, markShellOutputRead } from './shellManager';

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

        // Prints everything immediately, then lingers before exiting cleanly —
        // the poll-just-before-exit shape that caused redundant resume notes.
        const snap = await startBackgroundCommand('echo result-0; sleep 0.4', 'poll shape', undefined, 'thread-watermark');
        await new Promise(r => setTimeout(r, 200)); // output flushed, still running
        markShellOutputRead(snap.id); // the BashOutput read
        await waitForShellDone(snap.id);
        await new Promise(r => setTimeout(r, 150));

        const mine = seen.find(c => c.id === snap.id);
        expect(mine).toBeTruthy();
        expect(mine!.ok).toBe(true);
        expect(mine!.fullyRead).toBe(true);
    });

    it('reports fullyRead=false when output arrived after the last read', async () => {
        const seen: BackgroundCompletion[] = [];
        setBackgroundResumeHandler(c => seen.push(c));

        const snap = await startBackgroundCommand('echo first; sleep 0.4; echo late-news', 'tail after read', undefined, 'thread-partial');
        await new Promise(r => setTimeout(r, 200));
        markShellOutputRead(snap.id); // read before the late output
        await waitForShellDone(snap.id);
        await new Promise(r => setTimeout(r, 150));

        const mine = seen.find(c => c.id === snap.id);
        expect(mine).toBeTruthy();
        expect(mine!.fullyRead).toBe(false);
    });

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
