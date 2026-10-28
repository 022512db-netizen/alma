import { afterEach, describe, expect, it, vi } from 'vitest';
import type { HerdrClient } from './client';
import { HerdrHub, type HerdrHubMessage } from './hub';

function fakeClient(snapshots: Record<string, unknown>[]): HerdrClient {
    let i = 0;
    return {
        // Any file that exists stands in for herdr's socket.
        socket: __filename,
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

    it('greets a new listener with the state it missed', async () => {
        vi.useFakeTimers();
        const hub = new HerdrHub(fakeClient([pane('idle')]));
        hub.start();
        await vi.advanceTimersByTimeAsync(0);
        const { initial } = hub.join(() => {});
        hub.stop();
        expect(initial.map(m => m.type)).toEqual(['herdr', 'snapshot']);
    });
});
