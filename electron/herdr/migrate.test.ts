import { describe, expect, it } from 'vitest';

import { HerdrRpcError } from './client';
import { legacyCount, migrate, migrationPlan, settledPlan, type MigrateDeps, type MigrateMoved, type MigrateState } from './migrate';
import type { PaneLaunch } from './restart';

interface FakePane {
    pane_id: string;
    tab_id: string;
    workspace_id: string;
    cwd: string;
    agent?: string | null;
    agent_status?: string;
    session?: string;
    argv?: string[];
    /** A program runs in the shell (not an agent). */
    program?: boolean;
    sleeping?: boolean;
}

/** The old herdr and Herdr Core, enough of each for a move. */
function world(opts: {
    panes: FakePane[];
    workspaces: { workspace_id: string; label: string }[];
    tabs: { tab_id: string; workspace_id: string; label?: string }[];
    coreStartFails?: boolean;
    /** Snapshot reads a new Herdr Core pane shows with a stand-in tab (hc:new-…) before the layout has it. */
    standIn?: number;
}) {
    const panes = opts.panes.map(p => ({ ...p }));
    const workspaces = opts.workspaces.map(w => ({ ...w }));
    const tabs = opts.tabs.map(t => ({ ...t }));
    // eslint-disable-next-line @typescript-eslint/no-explicit-any -- params as each method gets them
    const calls: { method: string; params: any }[] = [];
    const moved: MigrateMoved[] = [];
    const states: MigrateState[] = [];
    const held = new Set<string>();
    const forgotten: string[] = [];
    let n = 0;
    const pending = new Map<string, number>();
    const pane = (id: string) => {
        const p = panes.find(x => x.pane_id === id);
        if (!p) throw new HerdrRpcError('pane_not_found', id);
        return p;
    };
    const open = (ws: string, cwd: string) => {
        n++;
        const tab = { tab_id: `hc:t${n}`, workspace_id: ws };
        tabs.push(tab);
        const p: FakePane = { pane_id: `hc:p${n}`, tab_id: tab.tab_id, workspace_id: ws, cwd };
        panes.push(p);
        if (opts.standIn) pending.set(p.pane_id, opts.standIn);
        return p.pane_id;
    };
    const closeTab = (id: string) => {
        for (let i = panes.length - 1; i >= 0; i--) if (panes[i].tab_id === id) panes.splice(i, 1);
        const t = tabs.findIndex(x => x.tab_id === id);
        if (t >= 0) tabs.splice(t, 1);
    };
    const deps: MigrateDeps = {
        // eslint-disable-next-line @typescript-eslint/no-explicit-any -- a fake: each method reads its own params
        async call(method, params: any) {
            calls.push({ method, params });
            switch (method) {
                case 'pane.get': {
                    const p = pane(params.pane_id);
                    return {
                        pane: {
                            pane_id: p.pane_id,
                            agent: p.agent ?? null,
                            foreground_cwd: p.cwd,
                            agent_session: p.session ? { agent: p.agent, value: p.session } : null,
                        },
                    };
                }
                case 'pane.process_info': {
                    const p = pane(params.pane_id);
                    const fg = p.agent ? 200 : p.program ? 300 : 100;
                    return {
                        process_info: {
                            shell_pid: 100,
                            foreground_process_group_id: fg,
                            foreground_processes: [{ pid: fg, argv: p.agent ? (p.argv ?? [p.agent]) : ['zsh'], cwd: p.cwd }],
                        },
                    };
                }
                case 'pane.send_keys': {
                    const p = pane(params.pane_id);
                    if (params.keys.includes('ctrl+c') && p.agent) {
                        p.agent = null;
                        p.session = undefined;
                    }
                    return { ok: true };
                }
                case 'pane.send_text':
                    return { ok: true };
                case 'agent.start': {
                    const p = pane(params.pane_id);
                    if (p.agent) throw new HerdrRpcError('invalid_state', 'not an available shell');
                    if (opts.coreStartFails && p.pane_id.startsWith('hc:')) throw new HerdrRpcError('timeout', `${params.kind} didn't start`);
                    p.agent = params.kind;
                    const i = params.args.findIndex((a: string) => a === '--resume' || a === '--session' || a === 'resume');
                    p.session = params.args[i + 1];
                    p.argv = [params.kind, ...params.args];
                    p.agent_status = 'idle';
                    return { agent: { name: params.name } };
                }
                case 'workspace.create': {
                    expect(params.backend).toBe('hc');
                    n++;
                    const ws = { workspace_id: `hc:w${n}`, label: params.label };
                    workspaces.push(ws);
                    return { workspace: { workspace_id: ws.workspace_id }, root_pane: { pane_id: open(ws.workspace_id, params.cwd) } };
                }
                case 'tab.create':
                    return { root_pane: { pane_id: open(params.workspace_id, params.cwd) } };
                case 'tab.rename': {
                    const t = tabs.find(x => x.tab_id === params.tab_id);
                    if (!t) throw new HerdrRpcError('tab_not_found', params.tab_id);
                    t.label = params.label;
                    return { ok: true };
                }
                case 'tab.close':
                    closeTab(params.tab_id);
                    return { ok: true };
                case 'pane.close': {
                    const i = panes.findIndex(x => x.pane_id === params.pane_id);
                    panes.splice(i, 1);
                    return { ok: true };
                }
                case 'workspace.close': {
                    for (const t of tabs.filter(x => x.workspace_id === params.workspace_id)) closeTab(t.tab_id);
                    const i = workspaces.findIndex(x => x.workspace_id === params.workspace_id);
                    if (i >= 0) workspaces.splice(i, 1);
                    return { ok: true };
                }
            }
            throw new Error(`unexpected ${method}`);
        },
        kill() {},
        sleep: async () => {},
        snapshot: () => ({
            workspaces,
            tabs,
            panes: panes.map(p => {
                const left = pending.get(p.pane_id) ?? 0;
                if (left > 0) pending.set(p.pane_id, left - 1);
                return { ...p, tab_id: left > 0 ? `hc:new-${p.pane_id}` : p.tab_id, agent_session: p.session ? { agent: p.agent, value: p.session } : null };
            }),
        }),
        kick() {},
        asleep: id => {
            const p = panes.find(x => x.pane_id === id);
            return p?.sleeping ? ({ agent: 'claude', session: 'zz', flags: ['--verbose'], cwd: p.cwd } satisfies PaneLaunch) : null;
        },
        forgetAsleep: id => void forgotten.push(id),
        background: async () => [],
        holding: (id, on) => void (on ? held.add(id) : held.delete(id)),
        moved: m => void moved.push(m),
        progress: s => void states.push(s),
    };
    return { deps, calls, moved, states, held, forgotten, panes, workspaces, tabs };
}

const twoTabs = (coreStartFails = false) =>
    world({
        coreStartFails,
        workspaces: [{ workspace_id: 'w1', label: 'alma' }],
        tabs: [
            { tab_id: 'w1:t1', workspace_id: 'w1', label: 'fix bug' },
            { tab_id: 'w1:t2', workspace_id: 'w1' },
        ],
        panes: [
            {
                pane_id: 'w1:p1',
                tab_id: 'w1:t1',
                workspace_id: 'w1',
                cwd: '/proj',
                agent: 'claude',
                agent_status: 'idle',
                session: 's1',
                argv: ['claude', '--model', 'opus', '--resume', 's1'],
            },
            { pane_id: 'w1:p2', tab_id: 'w1:t2', workspace_id: 'w1', cwd: '/proj/web' },
        ],
    });

describe('migrationPlan', () => {
    it("lists the old herdr's panes by workspace and tab, without Herdr Core's", () => {
        const snap = {
            workspaces: [{ workspace_id: 'w1', label: 'alma' }, { workspace_id: 'hc:w9' }],
            tabs: [
                { tab_id: 'w1:t2', workspace_id: 'w1' },
                { tab_id: 'w1:t1', workspace_id: 'w1', label: 'one' },
                { tab_id: 'hc:t9', workspace_id: 'hc:w9' },
            ],
            panes: [
                { pane_id: 'w1:p1', tab_id: 'w1:t1', workspace_id: 'w1', agent: 'claude', agent_session: { value: 's1' } },
                { pane_id: 'w1:p2', tab_id: 'w1:t2', workspace_id: 'w1' },
                { pane_id: 'w1:p3', tab_id: 'w1:t1', workspace_id: 'w1' },
                { pane_id: 'hc:p9', tab_id: 'hc:t9', workspace_id: 'hc:w9' },
            ],
        };
        const plan = migrationPlan(snap);
        expect(plan).toHaveLength(1);
        expect(plan[0].panes.map(p => p.pane_id)).toEqual(['w1:p2', 'w1:p1', 'w1:p3']);
        expect(plan[0].panes[1]).toMatchObject({ tab_label: 'one', session: 's1', split: true });
        // A split's panes each get a tab, after the old one's name; a numbered tab has none.
        expect(plan[0].panes[2]).toMatchObject({ tab_label: 'one 2', split: true });
        expect(migrationPlan({ ...snap, tabs: [{ tab_id: 'w1:t2', workspace_id: 'w1', label: '2', number: 2 }] })[0].panes[0].tab_label).toBe('');
        expect(legacyCount(snap)).toBe(3);
        expect(legacyCount({ panes: [{ pane_id: 'hc:p1' }], workspaces: [{ workspace_id: 'hc:w1' }] })).toBe(0);
    });

    it('leaves out the bare shell the old herdr opens once its last workspace closes', () => {
        const lone = (pane: object, tab: object = {}) => ({
            workspaces: [{ workspace_id: 'w3', label: '~' }],
            tabs: [{ tab_id: 'w3:t1', workspace_id: 'w3', label: '1', number: 1, ...tab }],
            panes: [{ pane_id: 'w3:p1', tab_id: 'w3:t1', workspace_id: 'w3', ...pane }],
        });
        expect(legacyCount(lone({}))).toBe(0);
        // An agent, or a tab with a name of its own, is a chat to move.
        expect(legacyCount(lone({ agent: 'claude', agent_session: { value: 's' } }))).toBe(1);
        expect(legacyCount(lone({}, { label: 'notes' }))).toBe(1);
    });
});

describe('settledPlan', () => {
    it('keeps the chats that settled: none at work, in view, used lately or given up on', () => {
        const snap = {
            workspaces: [
                { workspace_id: 'w1', label: 'alma' },
                { workspace_id: 'w2', label: 'web' },
            ],
            tabs: ['w1:t1', 'w1:t2', 'w1:t3', 'w1:t4', 'w1:t5']
                .map(tab_id => ({ tab_id, workspace_id: 'w1' }))
                .concat([{ tab_id: 'w2:t1', workspace_id: 'w2' }]),
            panes: [
                { pane_id: 'w1:p1', tab_id: 'w1:t1', workspace_id: 'w1', agent: 'claude', agent_status: 'done' },
                { pane_id: 'w1:p2', tab_id: 'w1:t2', workspace_id: 'w1', agent: 'claude', agent_status: 'working' },
                { pane_id: 'w1:p3', tab_id: 'w1:t3', workspace_id: 'w1', agent: 'claude', agent_status: 'idle' },
                { pane_id: 'w1:p4', tab_id: 'w1:t4', workspace_id: 'w1', agent: 'claude', agent_status: 'idle' },
                { pane_id: 'w1:p5', tab_id: 'w1:t5', workspace_id: 'w1', agent: 'agy', agent_status: 'idle' },
                { pane_id: 'w2:p1', tab_id: 'w2:t1', workspace_id: 'w2', agent: 'claude', agent_status: 'blocked' },
            ],
        };
        const now = 10 * 60_000;
        const plan = settledPlan(migrationPlan(snap), {
            now,
            quietMs: 5 * 60_000,
            // p3 wrote a minute ago.
            lastActive: id => (id === 'w1:p3' ? now - 60_000 : now - 6 * 60_000),
            // p4 is open in a view.
            inUse: id => id === 'w1:p4',
            gaveUp: new Set(['w1:p5']),
        });
        expect(plan.map(w => [w.workspace_id, w.panes.map(p => p.pane_id)])).toEqual([['w1', ['w1:p1']]]);
    });
});

describe('migrate', () => {
    it('moves the settled chats only, and keeps the old workspace while others stay in it', async () => {
        const w = twoTabs();
        const plan = migrationPlan(w.deps.snapshot()).map(x => ({ ...x, panes: x.panes.filter(p => p.pane_id === 'w1:p1') }));
        const done = await migrate(w.deps, plan);
        expect(done).toMatchObject({ total: 1, moved: 1, skipped: [] });
        expect(w.workspaces.map(x => x.workspace_id).sort()).toEqual(['hc:w1', 'w1']);
        expect(w.panes.map(p => p.pane_id)).toContain('w1:p2');
        expect(w.calls.some(c => c.method === 'workspace.close')).toBe(false);
    });

    it("opens the agent's session in a Herdr Core tab of a workspace under the same name, then closes the old one", async () => {
        const w = twoTabs();
        const done = await migrate(w.deps, migrationPlan(w.deps.snapshot()));
        expect(done).toMatchObject({ running: false, total: 2, done: 2, moved: 2, skipped: [] });
        // Nothing left in the old herdr.
        expect(w.panes.every(p => p.pane_id.startsWith('hc:'))).toBe(true);
        expect(w.workspaces.map(x => x.workspace_id)).toEqual(['hc:w1']);
        expect(w.workspaces[0].label).toBe('alma');
        const agent = w.panes.find(p => p.agent === 'claude')!;
        expect(agent.session).toBe('s1');
        expect(agent.argv).toEqual(['claude', '--model', 'opus', '--resume', 's1']);
        expect(agent.cwd).toBe('/proj');
        // The tab keeps the name it was given.
        expect(w.tabs.find(t => t.tab_id === agent.tab_id)?.label).toBe('fix bug');
        // The shell came over as a shell in its folder.
        expect(w.panes.find(p => !p.agent)?.cwd).toBe('/proj/web');
        const shell = w.panes.find(p => !p.agent)!;
        expect(w.moved.map(m => [m.from_pane, m.from_tab, m.to_pane, m.to_tab, m.to_workspace])).toEqual([
            ['w1:p1', 'w1:t1', agent.pane_id, agent.tab_id, 'hc:w1'],
            ['w1:p2', 'w1:t2', shell.pane_id, shell.tab_id, 'hc:w1'],
        ]);
        expect(w.held.size).toBe(0);
        // Said how it went as it went.
        expect(w.states[0]).toMatchObject({ running: true, done: 0 });
        expect(w.states.at(-1)).toMatchObject({ running: false, moved: 2 });
    });

    it("leaves what a move would cut short: agents at work or asking, a shell's program, an agent with no session", async () => {
        const w = world({
            workspaces: [{ workspace_id: 'w1', label: 'alma' }],
            tabs: ['t1', 't2', 't3', 't4', 't5'].map(t => ({ tab_id: `w1:${t}`, workspace_id: 'w1' })),
            panes: [
                { pane_id: 'w1:p1', tab_id: 'w1:t1', workspace_id: 'w1', cwd: '/a', agent: 'claude', agent_status: 'working', session: 's1' },
                { pane_id: 'w1:p2', tab_id: 'w1:t2', workspace_id: 'w1', cwd: '/a', agent: 'codex', agent_status: 'blocked', session: 's2' },
                { pane_id: 'w1:p3', tab_id: 'w1:t3', workspace_id: 'w1', cwd: '/a', program: true },
                { pane_id: 'w1:p4', tab_id: 'w1:t4', workspace_id: 'w1', cwd: '/a', agent: 'gemini', agent_status: 'idle', session: 'x' },
                { pane_id: 'w1:p5', tab_id: 'w1:t5', workspace_id: 'w1', cwd: '/a', agent: 'pi', agent_status: 'done', session: '/s.jsonl' },
            ],
        });
        const done = await migrate(w.deps, migrationPlan(w.deps.snapshot()));
        expect(done.moved).toBe(1);
        expect(done.skipped.map(s => [s.pane_id, s.reason])).toEqual([
            ['w1:p1', 'busy'],
            ['w1:p2', 'busy'],
            ['w1:p3', 'running'],
            ['w1:p4', 'unsupported'],
        ]);
        // The ones left keep running where they were, untouched.
        expect(
            w.calls.filter(c => c.params?.pane_id && ['w1:p1', 'w1:p2', 'w1:p3', 'w1:p4'].includes(c.params.pane_id) && c.method !== 'pane.process_info')
        ).toEqual([]);
        // The old workspace stays for them.
        expect(w.workspaces.map(x => x.workspace_id)).toEqual(['w1', 'hc:w1']);
    });

    it('opens the agent again where it was when Herdr Core fails to start it', async () => {
        const w = twoTabs(true);
        w.panes.splice(1, 1);
        w.tabs.splice(1, 1);
        const done = await migrate(w.deps, migrationPlan(w.deps.snapshot()));
        expect(done.moved).toBe(0);
        expect(done.skipped).toMatchObject([{ pane_id: 'w1:p1', reason: 'failed' }]);
        const old = w.panes.find(p => p.pane_id === 'w1:p1')!;
        expect(old).toMatchObject({ agent: 'claude', session: 's1' });
        // The workspace opened for it is closed again.
        expect(w.workspaces.map(x => x.workspace_id)).toEqual(['w1']);
        expect(w.panes.map(p => p.pane_id)).toEqual(['w1:p1']);
        expect(w.moved).toEqual([]);
    });

    it('moves a chat Alma put to sleep from what it kept', async () => {
        const w = world({
            workspaces: [{ workspace_id: 'w1', label: 'alma' }],
            tabs: [{ tab_id: 'w1:t1', workspace_id: 'w1' }],
            panes: [{ pane_id: 'w1:p1', tab_id: 'w1:t1', workspace_id: 'w1', cwd: '/z', sleeping: true }],
        });
        const done = await migrate(w.deps, migrationPlan(w.deps.snapshot()));
        expect(done.moved).toBe(1);
        expect(w.panes).toMatchObject([{ pane_id: 'hc:p2', agent: 'claude', session: 'zz', argv: ['claude', '--verbose', '--resume', 'zz'], cwd: '/z' }]);
        expect(w.forgotten).toEqual(['w1:p1']);
    });

    it("names a tab once Herdr Core's layout has it, and joins the workspace an earlier move made", async () => {
        const w = world({
            workspaces: [
                { workspace_id: 'w1', label: 'alma' },
                { workspace_id: 'hc:w0', label: 'alma' },
            ],
            tabs: [
                { tab_id: 'w1:t1', workspace_id: 'w1', label: 'pair' },
                { tab_id: 'hc:t0', workspace_id: 'hc:w0', label: 'moved before' },
            ],
            panes: [
                { pane_id: 'w1:p1', tab_id: 'w1:t1', workspace_id: 'w1', cwd: '/a' },
                { pane_id: 'w1:p2', tab_id: 'w1:t1', workspace_id: 'w1', cwd: '/b' },
                { pane_id: 'hc:p0', tab_id: 'hc:t0', workspace_id: 'hc:w0', cwd: '/a' },
            ],
            standIn: 3,
        });
        await migrate(w.deps, migrationPlan(w.deps.snapshot()));
        expect(w.calls.some(c => c.method === 'workspace.create')).toBe(false);
        expect(w.moved.map(m => [m.to_workspace, m.to_tab])).toEqual([
            ['hc:w0', 'hc:t1'],
            ['hc:w0', 'hc:t2'],
        ]);
        expect(w.tabs.filter(t => t.workspace_id === 'hc:w0').map(t => t.label)).toEqual(['moved before', 'pair', 'pair 2']);
    });

    it('joins the fullest of several Herdr Core workspaces by that name', async () => {
        const w = world({
            workspaces: [
                { workspace_id: 'w1', label: 'alma' },
                { workspace_id: 'hc:w0', label: 'alma' },
                { workspace_id: 'hc:w9', label: 'alma' },
            ],
            tabs: [
                { tab_id: 'w1:t1', workspace_id: 'w1', label: 'pair' },
                { tab_id: 'hc:t0', workspace_id: 'hc:w0', label: 'stray' },
                { tab_id: 'hc:t8', workspace_id: 'hc:w9', label: 'a' },
                { tab_id: 'hc:t9', workspace_id: 'hc:w9', label: 'b' },
            ],
            panes: [{ pane_id: 'w1:p1', tab_id: 'w1:t1', workspace_id: 'w1', cwd: '/a' }],
            standIn: 3,
        });
        await migrate(w.deps, migrationPlan(w.deps.snapshot()));
        expect(w.calls.some(c => c.method === 'workspace.create')).toBe(false);
        expect(w.moved.map(m => m.to_workspace)).toEqual(['hc:w9']);
    });

    it('keeps a split tab until its last pane has moved', async () => {
        const w = world({
            workspaces: [{ workspace_id: 'w1', label: 'alma' }],
            tabs: [{ tab_id: 'w1:t1', workspace_id: 'w1', label: 'pair' }],
            panes: [
                { pane_id: 'w1:p1', tab_id: 'w1:t1', workspace_id: 'w1', cwd: '/a' },
                { pane_id: 'w1:p2', tab_id: 'w1:t1', workspace_id: 'w1', cwd: '/b' },
            ],
        });
        await migrate(w.deps, migrationPlan(w.deps.snapshot()));
        expect(w.calls.filter(c => /close/.test(c.method)).map(c => c.method)).toEqual(['pane.close', 'tab.close', 'workspace.close']);
        expect(w.panes.map(p => p.cwd)).toEqual(['/a', '/b']);
        expect(w.calls.filter(c => c.method === 'tab.rename').map(c => c.params.label)).toEqual(['pair', 'pair 2']);
    });
});
