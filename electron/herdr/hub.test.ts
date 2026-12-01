import os from 'os';
import path from 'path';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { HerdrClient } from './client';
import { HerdrHub, type HerdrHubMessage, rollUp } from './hub';

function fakeClient(snapshots: Record<string, unknown>[]): HerdrClient {
    let i = 0;
    return {
        // Any file that exists stands in for herdr's socket.
        socket: __filename,
        sockets: () => [__filename],
        snapshot: vi.fn(async () => {
            const snap = snapshots[Math.min(i++, snapshots.length - 1)];
            if (!snap) throw new Error('herdr is down');
            return snap;
        }),
        subscribe: vi.fn(() => () => {}),
    } as unknown as HerdrClient;
}

const pane = (status: string, agent: string | null = 'claude') => ({
    panes: [{ pane_id: 'w1:p1', tab_id: 'w1:t1', workspace_id: 'w1', agent, agent_status: status, terminal_title_stripped: 'Fix the bug' }],
});

afterEach(() => vi.useRealTimers());

describe('HerdrHub', () => {
    it('reads again right after a refresh that a kick came during (a new tab showed up only at the next poll)', async () => {
        vi.useFakeTimers();
        // The first read is slow and began before the tab was opened; the
        // kick for it lands while that read is out.
        let calls = 0;
        const client = {
            socket: __filename,
            sockets: () => [__filename],
            snapshot: vi.fn(async () => {
                calls++;
                if (calls === 1) {
                    await new Promise(r => setTimeout(r, 500));
                    return pane('idle');
                }
                return { panes: [...pane('idle').panes, { pane_id: 'w1:p9', tab_id: 'w1:t9', workspace_id: 'w1', agent: null, agent_status: 'unknown' }] };
            }),
            subscribe: vi.fn(() => () => {}),
        } as unknown as HerdrClient;
        const hub = new HerdrHub(client);
        const got: HerdrHubMessage[] = [];
        hub.join(m => got.push(m));
        hub.start();
        await vi.advanceTimersByTimeAsync(100);
        hub.kick(); // tab.create came back
        await vi.advanceTimersByTimeAsync(600);
        hub.stop();
        const last = got.filter(m => m.type === 'snapshot').pop() as { snapshot: { panes: { pane_id: string }[] } } | undefined;
        // Before: the kick was dropped, and the tab waited for the 2 s poll.
        expect(last?.snapshot.panes.map(p => p.pane_id)).toContain('w1:p9');
    });

    it('reports agents changing status, but not the first snapshot', async () => {
        vi.useFakeTimers();
        const hub = new HerdrHub(fakeClient([pane('working'), pane('working'), pane('blocked'), pane('blocked', null)]));
        const got: HerdrHubMessage[] = [];
        hub.join(m => got.push(m));
        hub.start();
        for (let i = 0; i < 4; i++) await vi.advanceTimersByTimeAsync(2_000);
        hub.stop();

        expect(got[0]).toEqual({ type: 'herdr', online: true });
        const changes = got.filter(m => m.type === 'status');
        expect(changes).toHaveLength(1);
        expect(changes[0]).toMatchObject({ type: 'status', change: { pane_id: 'w1:p1', from: 'working', to: 'blocked', title: 'Fix the bug' } });
        // working, blocked, and the pane without an agent: three distinct snapshots.
        expect(got.filter(m => m.type === 'snapshot')).toHaveLength(3);
    });

    it("sends Herdr Core's setup with herdr offline, again when it changes, and not once herdr answers", async () => {
        vi.useFakeTimers();
        const snaps: (Record<string, unknown> | null)[] = [null, pane('idle')];
        const hub = new HerdrHub(fakeClient(snaps as Record<string, unknown>[]));
        let phase: 'stopped' | 'starting' = 'stopped';
        hub.setSetup(() => ({ phase }));
        const got: HerdrHubMessage[] = [];
        hub.join(m => got.push(m));
        hub.start();
        await vi.advanceTimersByTimeAsync(0);
        phase = 'starting';
        hub.announce();
        expect(await hub.check()).toBe(true);
        hub.stop();

        const herdr = got.filter(m => m.type === 'herdr');
        expect(herdr[0]).toMatchObject({ online: false, setup: { phase: 'stopped' } });
        expect(herdr[1]).toMatchObject({ online: false, setup: { phase: 'starting' } });
        expect(herdr[herdr.length - 1]).toEqual({ type: 'herdr', online: true });
    });

    it('greets a new listener with the state it missed', async () => {
        vi.useFakeTimers();
        const hub = new HerdrHub(fakeClient([pane('idle')]));
        hub.start();
        await vi.advanceTimersByTimeAsync(0);
        const { initial } = hub.join(() => {});
        hub.stop();
        expect(initial.map(m => m.type)).toEqual(['herdr', 'snapshot']);
    });

    it("sends a pane's latest turn title with its snapshot, again when the title arrives", async () => {
        vi.useFakeTimers();
        const hub = new HerdrHub(fakeClient([pane('idle')]));
        const titles = new Map<string, string>();
        hub.setPaneExtras(id => (titles.has(id) ? { turn_title: titles.get(id) } : undefined));
        const got: HerdrHubMessage[] = [];
        hub.join(m => got.push(m));
        hub.start();
        await vi.advanceTimersByTimeAsync(0);
        titles.set('w1:p1', 'Toast fits its text');
        hub.redecorate();
        hub.redecorate();
        hub.stop();

        const snaps = got.filter(m => m.type === 'snapshot').map(m => (m as { snapshot: { panes: Record<string, unknown>[] } }).snapshot.panes[0]);
        expect(snaps).toHaveLength(2);
        expect(snaps[0].turn_title).toBeUndefined();
        expect(snaps[1]).toMatchObject({ terminal_title_stripped: 'Fix the bug', turn_title: 'Toast fits its text' });
        expect(got.filter(m => m.type === 'status')).toHaveLength(0);
    });

    it('marks a pane whose agent left mid-turn, until an agent runs there again', async () => {
        vi.useFakeTimers();
        const hub = new HerdrHub(fakeClient([pane('working'), pane('idle', null), pane('idle', null), pane('working'), pane('done'), pane('idle', null)]));
        const got: HerdrHubMessage[] = [];
        hub.join(m => got.push(m));
        hub.start();
        for (let i = 0; i < 6; i++) await vi.advanceTimersByTimeAsync(2_000);
        hub.stop();

        const panes = got.filter(m => m.type === 'snapshot').map(m => (m as { snapshot: { panes: Record<string, unknown>[] } }).snapshot.panes[0]);
        expect(panes.map(p => (p.agent_exited as { agent: string } | undefined)?.agent ?? null)).toEqual([null, 'claude', null, null, null]);
    });

    it('moves to another socket when the first one has no server behind it', async () => {
        vi.useFakeTimers();
        // A stale socket file first, then the one herdr really serves.
        const stale = __filename;
        const live = path.join(__dirname, 'hub.ts');
        const client = {
            socket: stale,
            sockets: () => [stale, live],
            snapshot: vi.fn(async function (this: { socket: string }) {
                if (this.socket !== live) throw new Error('connect ECONNREFUSED');
                return pane('idle');
            }),
            subscribe: vi.fn(() => () => {}),
        };
        const hub = new HerdrHub(client as unknown as HerdrClient);
        hub.start();
        await vi.advanceTimersByTimeAsync(0);
        hub.stop();
        expect(hub.isOnline()).toBe(true);
        expect(client.socket).toBe(live);
    });

    it('stays online through reads that time out for a moment, and goes offline once they keep failing (alma-releases#794)', async () => {
        vi.useFakeTimers();
        // Reported by @0xcb198609 on X: one slow read put up "herdr isn't
        // running" and a Start button beside a Herdr Core that was up.
        let fail: Error | null = null;
        const client = {
            socket: __filename,
            sockets: () => [__filename],
            snapshot: vi.fn(async () => {
                if (fail) throw fail;
                return pane('idle');
            }),
            subscribe: vi.fn(() => () => {}),
        } as unknown as HerdrClient;
        const hub = new HerdrHub(client);
        const got: HerdrHubMessage[] = [];
        hub.join(m => got.push(m));
        hub.start();
        await vi.advanceTimersByTimeAsync(0);
        expect(hub.isOnline()).toBe(true);

        fail = new Error('session.snapshot timed out');
        await vi.advanceTimersByTimeAsync(10_000);
        expect(hub.isOnline()).toBe(true);
        expect(hub.currentSnapshot()).not.toBeNull();
        fail = null;
        await vi.advanceTimersByTimeAsync(2_000);
        expect(hub.isOnline()).toBe(true);
        expect(got.filter(m => m.type === 'herdr' && !m.online)).toHaveLength(0);

        // Failing on and on: herdr is gone after all.
        fail = new Error('session.snapshot timed out');
        await vi.advanceTimersByTimeAsync(20_000);
        hub.stop();
        expect(hub.isOnline()).toBe(false);
        expect(hub.whyOffline()).toContain('timed out');
    });

    it('goes offline at once when herdr refuses the connection', async () => {
        vi.useFakeTimers();
        let fail: Error | null = null;
        const client = {
            socket: __filename,
            sockets: () => [__filename],
            snapshot: vi.fn(async () => {
                if (fail) throw fail;
                return pane('idle');
            }),
            subscribe: vi.fn(() => () => {}),
        } as unknown as HerdrClient;
        const hub = new HerdrHub(client);
        hub.start();
        await vi.advanceTimersByTimeAsync(0);
        expect(hub.isOnline()).toBe(true);
        fail = new Error(`connect ECONNREFUSED ${__filename}`);
        await vi.advanceTimersByTimeAsync(2_000);
        hub.stop();
        expect(hub.isOnline()).toBe(false);
    });

    it('says where it looked when herdr has no socket', async () => {
        vi.useFakeTimers();
        const missing = path.join(os.homedir(), '.config', 'herdr-missing', 'herdr.sock');
        const client = { socket: missing, sockets: () => [missing], snapshot: vi.fn(), subscribe: vi.fn(() => () => {}) };
        const hub = new HerdrHub(client as unknown as HerdrClient);
        hub.start();
        await vi.advanceTimersByTimeAsync(0);
        const { initial } = hub.join(() => {});
        hub.stop();
        expect(initial[0]).toEqual({ type: 'herdr', online: false, reason: 'No herdr socket at ~/.config/herdr-missing/herdr.sock' });
        expect(client.snapshot).not.toHaveBeenCalled();
    });

    it('shows Herdr.app beside the old herdr, and is online with either', async () => {
        vi.useFakeTimers();
        const corePane = { pane_id: 'hc:t1', tab_id: 'hc:tb1', workspace_id: 'hc:sp1', agent: 'claude', agent_status: 'idle' };
        const core = {
            client: { socket: __filename, sockets: () => [__filename], subscribe: vi.fn(() => () => {}) },
            snapshot: vi.fn(async () => ({ workspaces: [], tabs: [], panes: [corePane], layouts: [] })),
        };
        const missing = path.join(os.homedir(), '.config', 'herdr-missing', 'herdr.sock');
        const old = { socket: missing, sockets: () => [missing], snapshot: vi.fn(), subscribe: vi.fn(() => () => {}) };
        const hub = new HerdrHub(old as unknown as HerdrClient, core);
        hub.start();
        await vi.advanceTimersByTimeAsync(0);
        expect(hub.isOnline()).toBe(true);
        expect(hub.backends()).toEqual({ herdr: false, core: true });
        expect((hub.currentSnapshot() as { panes: unknown[] }).panes).toEqual([corePane]);
        expect(core.client.subscribe).toHaveBeenCalledTimes(1);
        expect(old.subscribe).not.toHaveBeenCalled();

        // Both answering: the old herdr's panes come first.
        const both = new HerdrHub(fakeClient([pane('working')]), core);
        both.start();
        await vi.advanceTimersByTimeAsync(0);
        hub.stop();
        both.stop();
        expect((both.currentSnapshot() as { panes: { pane_id: string }[] }).panes.map(p => p.pane_id)).toEqual(['w1:p1', 'hc:t1']);
    });

    it('keeps quiet about herdr-core when Herdr.app is not installed either', async () => {
        vi.useFakeTimers();
        const missing = path.join(os.homedir(), '.config', 'herdr-missing', 'herdr.sock');
        const coreMissing = path.join(os.homedir(), '.local', 'state', 'herdr-core-missing', 'default.sock');
        const old = { socket: missing, sockets: () => [missing], snapshot: vi.fn(), subscribe: vi.fn(() => () => {}) };
        const core = { client: { socket: coreMissing, sockets: () => [coreMissing], subscribe: vi.fn(() => () => {}) }, snapshot: vi.fn() };
        const hub = new HerdrHub(old as unknown as HerdrClient, core);
        hub.start();
        await vi.advanceTimersByTimeAsync(0);
        hub.stop();
        expect(hub.whyOffline()).toBe('No herdr socket at ~/.config/herdr-missing/herdr.sock');
        expect(core.snapshot).not.toHaveBeenCalled();
    });
});

describe('rollUp', () => {
    const pane = (id: string, tab: string, status: string, session = 'a') => ({
        pane_id: id,
        tab_id: tab,
        workspace_id: 'w',
        agent: 'omp',
        agent_status: status,
        agent_session: { kind: 'id', value: session },
    });
    const raw = {
        tabs: [
            { tab_id: 't1', agent_status: 'idle' },
            { tab_id: 't2', agent_status: 'done' },
        ],
        panes: [pane('p1', 't1', 'idle', 'nested'), pane('p2', 't2', 'done')],
        agents: [
            { pane_id: 'p1', agent_status: 'idle', agent_session: { kind: 'id', value: 'nested' } },
            { pane_id: 'p2', agent_status: 'done' },
        ],
    };

    it('a tab and its agent entry follow a pane Alma corrected', () => {
        const panes = [pane('p1', 't1', 'working', 'real'), raw.panes[1]];
        const out = rollUp(raw, panes) as typeof raw;
        expect(out.tabs).toEqual([{ tab_id: 't1', agent_status: 'working' }, raw.tabs[1]]);
        expect(out.agents[0]).toEqual({ pane_id: 'p1', agent_status: 'working', agent_session: { kind: 'id', value: 'real' } });
        expect(out.agents[1]).toBe(raw.agents[1]);
    });

    it("the tab takes its most pressing pane's status", () => {
        const two = { ...raw, panes: [pane('p1', 't1', 'idle'), pane('p3', 't1', 'blocked')] };
        const out = rollUp(two, [pane('p1', 't1', 'working'), two.panes[1]]) as typeof raw;
        expect(out.tabs[0].agent_status).toBe('blocked');
    });

    it('leaves the rest as herdr gave it when nothing was corrected', () => {
        const out = rollUp(raw, raw.panes) as typeof raw;
        expect(out.tabs).toBe(raw.tabs);
        expect(out.agents).toBe(raw.agents);
    });
});
