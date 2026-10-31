import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { claudeSessionsByFolder, liveClaudeSessions } from './claude-session';

const A = '/work/a';
const B = '/work/b';

describe('Claude sessions for panes herdr left unnamed (Discord: mamba)', () => {
    it('names a pane by the one live Claude in its folder', () => {
        const panes = [{ pane_id: 'w1:p1', agent: 'claude', cwd: A, agent_session: null }];
        expect(claudeSessionsByFolder(panes, [{ id: 'sess-aaaa', cwd: A }])).toEqual([{ paneId: 'w1:p1', sessionId: 'sess-aaaa' }]);
    });

    it('prefers the foreground folder and leaves named panes and other agents alone', () => {
        const panes = [
            { pane_id: 'w1:p1', agent: 'claude', cwd: '/home', foreground_cwd: B },
            { pane_id: 'w1:p2', agent: 'claude', cwd: A, agent_session: { value: 'sess-named' } },
            { pane_id: 'w1:p3', agent: 'codex', cwd: A },
        ];
        const live = [
            { id: 'sess-named', cwd: A },
            { id: 'sess-bbbb', cwd: B },
        ];
        expect(claudeSessionsByFolder(panes, live)).toEqual([{ paneId: 'w1:p1', sessionId: 'sess-bbbb' }]);
    });

    it('names nothing when the folder is ambiguous', () => {
        const two = [
            { id: 'sess-1111', cwd: A },
            { id: 'sess-2222', cwd: A },
        ];
        expect(claudeSessionsByFolder([{ pane_id: 'w1:p1', agent: 'claude', cwd: A }], two)).toEqual([]);
        const panes = [
            { pane_id: 'w1:p1', agent: 'claude', cwd: A },
            { pane_id: 'w1:p2', agent: 'claude', cwd: A },
        ];
        expect(claudeSessionsByFolder(panes, [{ id: 'sess-1111', cwd: A }])).toEqual([]);
    });

    it('a session another pane already has is not offered again', () => {
        const panes = [
            { pane_id: 'w1:p1', agent: 'claude', cwd: A, agent_session: { value: 'sess-1111' } },
            { pane_id: 'w1:p2', agent: 'claude', cwd: A },
        ];
        const live = [
            { id: 'sess-1111', cwd: A },
            { id: 'sess-2222', cwd: A },
        ];
        expect(claudeSessionsByFolder(panes, live)).toEqual([{ paneId: 'w1:p2', sessionId: 'sess-2222' }]);
    });

    it('reads live sessions from ~/.claude/sessions, skipping dead pids and bad files', () => {
        const home = fs.mkdtempSync(path.join(os.tmpdir(), 'claude-sess-'));
        const dir = path.join(home, '.claude', 'sessions');
        fs.mkdirSync(dir, { recursive: true });
        fs.writeFileSync(path.join(dir, '100.json'), JSON.stringify({ sessionId: 'sess-live', cwd: A }));
        fs.writeFileSync(path.join(dir, '200.json'), JSON.stringify({ sessionId: 'sess-dead', cwd: A }));
        fs.writeFileSync(path.join(dir, '300.json'), '{not json');
        fs.writeFileSync(path.join(dir, 'notes.txt'), 'x');
        const live = liveClaudeSessions(home, pid => pid !== 200);
        expect(live.map(s => s.id)).toEqual(['sess-live']);
        fs.rmSync(home, { recursive: true, force: true });
    });
});
