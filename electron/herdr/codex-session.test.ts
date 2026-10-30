import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, describe, expect, it } from 'vitest';
import { CodexSessionFinder, parseCodexCommand } from './codex-session';

const dirs: string[] = [];

afterEach(() => {
    for (const d of dirs.splice(0)) fs.rmSync(d, { recursive: true, force: true });
});

const NOW = Date.parse('2026-10-30T12:00:00Z');

function home(): string {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-codex-session-'));
    dirs.push(dir);
    return dir;
}

function rollout(dir: string, id: string, cwd: string, started: number, originator = 'codex-tui'): void {
    const d = new Date(NOW);
    const day = path.join(dir, '.codex', 'sessions', String(d.getFullYear()), String(d.getMonth() + 1).padStart(2, '0'), String(d.getDate()).padStart(2, '0'));
    fs.mkdirSync(day, { recursive: true });
    const meta = { type: 'session_meta', payload: { id, cwd, timestamp: new Date(started).toISOString(), originator } };
    const file = path.join(day, `rollout-${id}.jsonl`);
    fs.writeFileSync(file, JSON.stringify(meta) + '\n');
    fs.utimesSync(file, new Date(started), new Date(started));
}

const codex = (pane_id: string, cwd: string, session?: string) => ({
    pane_id,
    cwd,
    agent: 'codex',
    agent_session: session ? { agent: 'codex', value: session } : null,
});

describe('CodexSessionFinder', () => {
    it('names the one new thread in the pane’s folder', () => {
        const dir = home();
        const finder = new CodexSessionFinder(dir, () => NOW);
        rollout(dir, 'old', '/p', NOW - 3_600_000);
        rollout(dir, 'other-folder', '/q', NOW - 1_000);
        rollout(dir, 'exec', '/p', NOW - 1_000, 'codex_exec');
        rollout(dir, 'new', '/p', NOW - 1_000);
        expect(finder.find([codex('w1:a', '/p')])).toEqual([{ paneId: 'w1:a', sessionId: 'new' }]);
        // Once only.
        expect(finder.find([codex('w1:a', '/p')])).toEqual([]);
    });

    it('leaves threads other panes have alone', () => {
        const dir = home();
        rollout(dir, 'taken', '/p', NOW - 1_000);
        const finder = new CodexSessionFinder(dir, () => NOW);
        expect(finder.find([codex('w1:a', '/p'), codex('w1:b', '/p', 'taken')])).toEqual([]);
    });

    it('says nothing when two panes in one folder could own the thread', () => {
        const dir = home();
        rollout(dir, 'new', '/p', NOW - 1_000);
        const finder = new CodexSessionFinder(dir, () => NOW);
        expect(finder.find([codex('w1:a', '/p'), codex('w1:b', '/p')])).toEqual([]);
    });

    it('waits for the thread to be written', () => {
        const dir = home();
        let t = NOW;
        const finder = new CodexSessionFinder(dir, () => t);
        expect(finder.find([codex('w1:a', '/p')])).toEqual([]);
        t += 30_000;
        rollout(dir, 'new', '/p', NOW + 5_000);
        expect(finder.find([codex('w1:a', '/p')])).toEqual([{ paneId: 'w1:a', sessionId: 'new' }]);
    });

    it('tells panes in one folder apart by their Codex process', () => {
        const dir = home();
        rollout(dir, 'a-thread', '/p', NOW - 600_000 + 3_000);
        rollout(dir, 'b-thread', '/p', NOW - 2_000);
        const procs = [
            { paneId: 'w1:a', started: NOW - 600_000 },
            { paneId: 'w1:b', started: NOW - 4_000 },
            { paneId: 'w1:c', started: NOW },
        ];
        const finder = new CodexSessionFinder(
            dir,
            () => NOW,
            () => procs
        );
        const found = finder.find([codex('w1:a', '/p'), codex('w1:b', '/p'), codex('w1:c', '/p')]);
        // w1:c started after both threads and hasn't written its own yet.
        expect(found).toEqual([
            { paneId: 'w1:b', sessionId: 'b-thread' },
            { paneId: 'w1:a', sessionId: 'a-thread' },
        ]);
    });

    it('names the thread a pane resumed', () => {
        const dir = home();
        const id = '01a18dc8-bc13-7761-8ba1-d864c3c68b4c';
        const finder = new CodexSessionFinder(
            dir,
            () => NOW,
            () => [{ paneId: 'w1:a', started: NOW, resume: id }]
        );
        expect(finder.find([codex('w1:a', '/p')])).toEqual([{ paneId: 'w1:a', sessionId: id }]);
    });
});

describe('parseCodexCommand', () => {
    it('reads the pane and resumed thread', () => {
        expect(parseCodexCommand('codex TERM=xterm HERDR_ENV=1 HERDR_PANE_ID=w2:pZ HOME=/u')).toEqual({ paneId: 'w2:pZ' });
        expect(parseCodexCommand('codex resume 01a18dc8-bc13-7761-8ba1-d864c3c68b4c HERDR_PANE_ID=w2:pZ')).toEqual({
            paneId: 'w2:pZ',
            resume: '01a18dc8-bc13-7761-8ba1-d864c3c68b4c',
        });
        expect(parseCodexCommand('codex app-server')).toBeNull();
    });
});
