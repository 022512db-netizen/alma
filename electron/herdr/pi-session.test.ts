import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { PiSessionFinder, piSessionReport } from './pi-session';

const A = '/work/app';
const B = '/work/other';

describe('pi sessions for herdr panes without the pi extension (Discord: oioio)', () => {
    let home: string;
    const sessions = (cwd: string) => path.join(home, '.pi', 'agent', 'sessions', `--${cwd.slice(1).replace(/\//g, '-')}--`);
    const write = (cwd: string, at: number, id: string, mtime = at) => {
        fs.mkdirSync(sessions(cwd), { recursive: true });
        const file = path.join(sessions(cwd), `${new Date(at).toISOString().replace(/:/g, '-').replace('.', '-')}_${id}.jsonl`);
        fs.writeFileSync(file, '{}\n');
        fs.utimesSync(file, mtime / 1000, mtime / 1000);
    };

    beforeEach(() => {
        home = fs.mkdtempSync(path.join(os.tmpdir(), 'pi-sess-'));
    });
    afterEach(() => fs.rmSync(home, { recursive: true, force: true }));

    it('names a pi pane by the session begun in its folder since Alma saw it', () => {
        const now = Date.parse('2026-11-01T03:00:00Z');
        write(A, now - 3_600_000, 'old-one', now - 3_600_000);
        write(A, now + 5_000, 'new-one');
        write(A, now - 7_200_000, 'older', now + 60_000);
        const finder = new PiSessionFinder(home);
        const panes = [
            { pane_id: 'p1', agent: 'pi', cwd: '/home', foreground_cwd: A },
            { pane_id: 'p2', agent: 'pi', cwd: A },
        ];
        // Two pis in the folder: only the one file begun since names one of them.
        expect(finder.find(panes, now)).toEqual([{ paneId: 'p1', sessionId: 'new-one' }]);
    });

    it('a pi alone in its folder gets the session written to last; named panes and other agents are left alone', () => {
        const now = Date.parse('2026-11-01T03:00:00Z');
        write(A, now - 7_200_000, 'resumed', now - 1_000);
        write(A, now - 3_600_000, 'stale', now - 3_600_000);
        write(B, now - 3_600_000, 'claimed', now);
        const finder = new PiSessionFinder(home);
        const panes = [
            { pane_id: 'p1', agent: 'pi', cwd: A, agent_session: null },
            { pane_id: 'p2', agent: 'pi', cwd: B, agent_session: { value: 'claimed' } },
            { pane_id: 'p3', agent: 'claude', cwd: A },
        ];
        expect(finder.find(panes, now)).toEqual([{ paneId: 'p1', sessionId: 'resumed' }]);
    });

    it('names nothing without pi session files', () => {
        expect(new PiSessionFinder(home).find([{ pane_id: 'p1', agent: 'pi', cwd: A }])).toEqual([]);
    });

    it('reports a session herdr takes: herdr:pi needs a session_start reason that may replace one', () => {
        // herdr drops a herdr:pi report without session_start_source (still answering ok),
        // and lets one replace an earlier session only for new, resume or fork.
        const report = piSessionReport('w1:p1', 'abc', 1);
        expect(report).toMatchObject({ pane_id: 'w1:p1', source: 'herdr:pi', agent: 'pi', agent_session_id: 'abc', seq: 1_000_000 });
        expect(['new', 'resume', 'fork']).toContain(report.session_start_source);
    });
});
