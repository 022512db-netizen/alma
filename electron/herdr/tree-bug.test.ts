import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { coreSnapshot, type CoreTerminal, type HerdrAppLayout } from './core-snapshot';
import { HerdrCoreSource, type ProcessInfo } from './core-source';
import { CodexSessionFinder, type Rollout } from './codex-session';
import { AgySessions } from './agy-session';

describe('Herdr 1-parent + 4-child multi-process tree & session isolation (X: @Orz_C)', () => {
    let dir: string;

    beforeEach(() => {
        dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-tree-bug-'));
    });

    afterEach(() => {
        vi.restoreAllMocks();
        fs.rmSync(dir, { recursive: true, force: true });
    });

    it('emits parent_pane_id for children placed in tabs ordered before parent and walks finished ancestors', () => {
        const terminals: CoreTerminal[] = [
            { address: 't-main', cwd: '/work/proj', state: 'live', foreground: { pid: 100, name: 'omp' } },
            // Placed in a tab BEFORE t-main in the layout
            { address: 't-c1', cwd: '/work/proj', state: 'live', parent: 't-main', foreground: { pid: 101, name: 'omp' } },
            { address: 't-c2', cwd: '/work/proj', state: 'live', parent: 't-main', foreground: { pid: 102, name: 'omp' } },
            // Un-laid-out helper attached directly to t-main's tab
            { address: 't-c3', cwd: '/work/proj', state: 'live', parent: 't-main', foreground: { pid: 103, name: 'omp' } },
            // Grandchild whose intermediate parent finished
            { address: 't-mid', cwd: '/work/proj', state: 'finished', parent: 't-main' },
            { address: 't-c4', cwd: '/work/proj', state: 'live', parent: 't-mid', foreground: { pid: 104, name: 'omp' } },
        ];
        const layout: HerdrAppLayout = {
            spaces: [
                {
                    id: 's1',
                    folder: '/work/proj',
                    name: 'proj',
                    tabs: [
                        { id: 'tab-c1', root: { type: 'leaf', content: { terminal: 't-c1' } } },
                        { id: 'tab-c2', root: { type: 'leaf', content: { terminal: 't-c2' } } },
                        { id: 'tab-main', root: { type: 'leaf', content: { terminal: 't-main' } } },
                    ],
                },
            ],
        };
        const snap = coreSnapshot(terminals, layout, () => null, dir);
        const byId = new Map(
            (snap.panes as { pane_id: string; tab_id: string; parent_pane_id?: string }[]).map(p => [p.pane_id, p])
        );
        expect(byId.get('hc:t-main')?.parent_pane_id).toBeUndefined();
        expect(byId.get('hc:t-c1')?.parent_pane_id).toBe('hc:t-main');
        expect(byId.get('hc:t-c2')?.parent_pane_id).toBe('hc:t-main');
        expect(byId.get('hc:t-c3')?.parent_pane_id).toBe('hc:t-main');
        expect(byId.get('hc:t-c3')?.tab_id).toBe('hc:tab-main');
        expect(byId.get('hc:t-c4')?.parent_pane_id).toBe('hc:t-main');
        expect(byId.get('hc:t-c4')?.tab_id).toBe('hc:tab-main');
    });

    it('keeps main omp session isolated and matches 4 simultaneous children by CLI prompt in the same cwd', async () => {
        const cwd = '/work/proj';
        const ompDir = path.join(dir, '.omp', 'agent', 'sessions', '--work-proj--');
        fs.mkdirSync(ompDir, { recursive: true });
        const writeOmp = (at: number, id: string, firstUserText: string, mtime = at, activateAt?: number) => {
            const iso = new Date(at).toISOString().replace(/:/g, '-').replace('.', '-');
            const file = path.join(ompDir, `${iso}_${id}.jsonl`);
            const lines = [
                JSON.stringify({ type: 'session', id }),
                JSON.stringify({ type: 'message', message: { role: 'user', content: [{ type: 'text', text: firstUserText }] } }),
            ];
            if (activateAt !== undefined) {
                lines.push(JSON.stringify({ type: 'custom', customType: 'omp:session-activated', timestamp: new Date(activateAt).toISOString() }));
            }
            fs.writeFileSync(file, lines.join('\n') + '\n');
            fs.utimesSync(file, mtime / 1000, mtime / 1000);
        };

        const base = Date.parse('2026-12-01T10:00:00.000Z');
        let now = base + 60_000;
        vi.spyOn(Date, 'now').mockImplementation(() => now);

        const procs = new Map<number, ProcessInfo>([
            [100, { ppid: 1, start: base, command: 'omp' }],
            [101, { ppid: 1, start: base + 60_000, command: 'omp investigate auth race condition' }],
            [102, { ppid: 1, start: base + 60_000, command: 'omp refactor database migration layer' }],
            [103, { ppid: 1, start: base + 60_000, command: 'omp audit websocket reconnect handler' }],
            [104, { ppid: 1, start: base + 60_000, command: 'omp verify mobile sidebar tree layout' }],
        ]);
        const labelsSet: Record<string, string> = {};
        const client = {
            call: vi.fn((method: string, params: { terminal?: string; labels?: Record<string, string> }) => {
                if (method === 'terminal.label' && params.terminal && params.labels?.['alma.session'] !== undefined) {
                    labelsSet[params.terminal] = params.labels['alma.session'];
                }
                if (method === 'terminal.read') return Promise.resolve({ text: 'omp prompt >' });
                return Promise.resolve({});
            }),
        };
        const src = new HerdrCoreSource(client as never, {
            home: dir,
            processes: () => Promise.resolve(procs),
        });
        await (src as unknown as { refreshProcesses: (force?: boolean) => Promise<void> }).refreshProcesses(true);

        // Main started earlier and owns sess-main.
        writeOmp(base + 1_000, 'sess-main', 'coordinate all four subagents', base + 58_000);
        // Step 1: Child C1 is booting (foreground still bun/unknown, not yet omp) while activating sess-c1!
        writeOmp(base + 60_500, 'sess-c1', 'investigate auth race condition', base + 61_000, base + 60_800);
        const mainTerm: CoreTerminal = {
            address: 't-main',
            cwd,
            state: 'live',
            labels: { 'alma.session': 'omp:id:sess-main' },
            foreground: { pid: 100, name: 'omp', argv: ['omp'], cwd },
        };
        const bootingC1: CoreTerminal = {
            address: 't-c1',
            cwd,
            parent: 't-main',
            state: 'live',
            created_ms: base + 60_000,
            foreground: { pid: 101, name: 'bun', argv: ['bun', 'run', 'omp'], cwd },
        };
        (src as unknown as { findSessions: (ts: CoreTerminal[]) => void }).findSessions([mainTerm, bootingC1]);
        expect(mainTerm.labels?.['alma.session']).toBe('omp:id:sess-main');

        // Step 2: All 4 children are now live omp processes at the exact same start second with distinct CLI prompts.
        writeOmp(base + 60_600, 'sess-c2', 'refactor database migration layer', base + 61_500, base + 61_000);
        writeOmp(base + 60_700, 'sess-c3', 'audit websocket reconnect handler', base + 62_000, base + 61_100);
        writeOmp(base + 60_800, 'sess-c4', 'verify mobile sidebar tree layout', base + 62_500, base + 61_200);
        const children: CoreTerminal[] = [
            { address: 't-c1', cwd, parent: 't-main', state: 'live', created_ms: base + 60_000, argv: ['omp', 'investigate auth race condition'], foreground: { pid: 101, name: 'omp', argv: ['omp'], cwd } },
            { address: 't-c2', cwd, parent: 't-main', state: 'live', created_ms: base + 60_000, argv: ['omp', 'refactor database migration layer'], foreground: { pid: 102, name: 'omp', argv: ['omp'], cwd } },
            { address: 't-c3', cwd, parent: 't-main', state: 'live', created_ms: base + 60_000, argv: ['omp', 'audit websocket reconnect handler'], foreground: { pid: 103, name: 'omp', argv: ['omp'], cwd } },
            { address: 't-c4', cwd, parent: 't-main', state: 'live', created_ms: base + 60_000, argv: ['omp', 'verify mobile sidebar tree layout'], foreground: { pid: 104, name: 'omp', argv: ['omp'], cwd } },
        ];
        now = base + 63_000;
        (src as unknown as { findSessions: (ts: CoreTerminal[]) => void }).findSessions([mainTerm, ...children]);
        expect(mainTerm.labels?.['alma.session']).toBe('omp:id:sess-main');
        expect(children[0].labels?.['alma.session']).toBe('omp:id:sess-c1');
        expect(children[1].labels?.['alma.session']).toBe('omp:id:sess-c2');
        expect(children[2].labels?.['alma.session']).toBe('omp:id:sess-c3');
        expect(children[3].labels?.['alma.session']).toBe('omp:id:sess-c4');

        // Step 3: All 4 children finish (state: 'finished'); main must STILL keep sess-main (never steal a child's session).
        now = base + 90_000;
        const finishedChildren = children.map(c => ({ ...c, state: 'finished', status_ms: base + 85_000 }));
        (src as unknown as { findSessions: (ts: CoreTerminal[]) => void }).findSessions([mainTerm, ...finishedChildren]);
        expect(mainTerm.labels?.['alma.session']).toBe('omp:id:sess-main');
    });

    it('does not let a working Codex parent steal an unnamed finished child rollout in the same cwd', () => {
        const cwd = '/work/proj';
        const base = Date.parse('2026-12-01T10:00:00.000Z');
        let now = base + 120_000;
        const rollouts: Record<string, { meta: Rollout; mtime: number }> = {
            '/codex/sessions/2026/12/01/rollout-main.jsonl': {
                meta: { id: 'th-main', cwd, started: base + 1_000, tui: true },
                mtime: base + 65_000,
            },
            '/codex/sessions/2026/12/01/rollout-c1.jsonl': {
                meta: { id: 'th-c1', cwd, started: base + 60_000, tui: true },
                mtime: base + 115_000,
            },
        };
        const finder = new CodexSessionFinder(
            dir,
            () => now,
            () => [],
            () => null,
            {
                join: (...parts) => parts.join('/'),
                list: p => (p === '/codex/sessions' ? ['2026'] : p === '/codex/sessions/2026' ? ['12'] : p === '/codex/sessions/2026/12' ? ['01'] : p === '/codex/sessions/2026/12/01' ? ['rollout-main.jsonl', 'rollout-c1.jsonl'] : []),
                stat: f => (rollouts[f] ? { mtimeMs: rollouts[f].mtime, size: 100 } : null),
                meta: f => rollouts[f]?.meta ?? null,
            },
            () => ['/codex']
        );
        const found = finder.find([
            { pane_id: 'hc:main', cwd, agent: 'codex', agent_session: { agent: 'codex', value: 'th-main' }, agent_status: 'working' },
            { pane_id: 'hc:c1', cwd, agent: 'codex', agent_session: null, agent_status: 'done' },
            { pane_id: 'hc:c2', cwd, agent: 'codex', agent_session: null, agent_status: 'idle' },
        ]);
        // Main must NOT be renamed to th-c1.
        expect(found.filter(f => f.paneId === 'hc:main')).toEqual([]);
    });

    it('keeps AgySessions from guessing a folder-mate or finished child conversation onto the parent', async () => {
        const cwd = dir;
        let now = 100_000;
        let look = { conversations: new Map<string, string>([['hc:c1', '11111111-1111-1111-1111-111111111111']]), panes: new Set<string>(['hc:c1']) };
        const recent = [
            { id: '11111111-1111-1111-1111-111111111111', workspaces: [cwd], at: 101_000 },
            { id: '22222222-2222-2222-2222-222222222222', workspaces: [cwd], at: 102_000 },
        ];
        const sessions = new AgySessions(
            () => {},
            async () => look,
            60_000,
            () => recent,
            () => now
        );
        // Step 1: Parent (no lock yet) + child c1 (holds lock) share cwd -> parent must NOT guess.
        sessions.panes([
            { id: 'hc:main', cwd },
            { id: 'hc:c1', cwd },
        ]);
        await new Promise(r => setTimeout(r, 20));
        expect(sessions.get('hc:main')).toBeUndefined();
        expect(sessions.get('hc:c1')).toEqual({ id: '11111111-1111-1111-1111-111111111111', sure: true });

        // Step 2: c1 exits; even if only c1's conversation exists in recent, parent must NOT inherit c1's conversation!
        look = { conversations: new Map(), panes: new Set() };
        recent.pop(); // only c1's conversation remains
        sessions.panes([{ id: 'hc:main', cwd }]);
        // Force a tick directly via a fresh tick window
        await (sessions as unknown as { tick: () => Promise<void> }).tick();
        expect(sessions.get('hc:main')).toBeUndefined();
        sessions.panes([]);
    });
});
