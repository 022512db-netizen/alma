import { describe, expect, it, vi } from 'vitest';

// The listener module reaches the database; the link only needs the class.
vi.mock('./team/host', () => ({ TeamHostListener: class {} }));

import { GoTeamLink } from './go-team';
import type { TeamCore } from './team/core';

function fakeBackend() {
    return {
        start: vi.fn(async () => {}),
        stop: vi.fn(async () => {}),
        address: () => '127.0.0.1:4567',
    };
}

function setup(answer: (body: any) => any = () => ({ ok: true })) {
    const calls: any[] = [];
    let release: () => void = () => {};
    let gate: Promise<void> | null = null;
    const backend = fakeBackend();
    const post = vi.fn(async (body: any) => {
        calls.push(body);
        if (gate && body.op === 'broadcast') await gate;
        return answer(body);
    });
    const link = new GoTeamLink({
        post,
        secret: 's',
        isRevoked: id => id === 'gone',
        makeBackend: () => backend as any,
    });
    const core = { membersChanged: vi.fn(), hostName: () => 'Org', teamName: () => 'Crew' } as unknown as TeamCore & { membersChanged: ReturnType<typeof vi.fn> };
    const hold = () => {
        gate = new Promise(r => (release = r));
    };
    return { calls, link, core, backend, hold, release: () => release() };
}

describe('GoTeamHost', () => {
    it('starts the backend, then the Go listener on the public port', async () => {
        const { calls, link, core, backend } = setup(b => (b.op === 'start' ? { ok: true, gen: 7, ids: [] } : { ok: true }));
        const host = link.createHost(core, 23111);
        await host.start();
        expect(backend.start).toHaveBeenCalled();
        expect(calls[0]).toEqual({ op: 'start', port: 23111, backend: '127.0.0.1:4567' });
        expect(host.gen).toBe(7);
        await host.stop();
        expect(calls[1]).toEqual({ op: 'stop' });
        expect(backend.stop).toHaveBeenCalled();
    });

    it('stops the backend and throws when Go cannot bind', async () => {
        const { link, core, backend } = setup(() => ({ error: 'listen tcp4 0.0.0.0:23111: bind: address already in use' }));
        const host = link.createHost(core, 23111);
        await expect(host.start()).rejects.toThrow('address already in use');
        expect(backend.stop).toHaveBeenCalled();
    });

    it('keeps broadcasts in order and revokes inactive members', async () => {
        const { calls, link, core, hold, release } = setup(b => (b.op === 'start' ? { ok: true, gen: 1 } : { ok: true }));
        const host = link.createHost(core, 1);
        await host.start();
        host.setPresence(['m1', 'gone']);
        hold();
        host.broadcast('a');
        host.disconnectMember('m1');
        host.broadcast('b');
        let flushed = false;
        void host.flushed().then(() => (flushed = true));
        await new Promise(r => setTimeout(r, 10));
        expect(flushed).toBe(false);
        release();
        await host.flushed();
        expect(calls.slice(1)).toEqual([
            { op: 'broadcast', raw: 'a', revoke: ['gone'] },
            { op: 'disconnect', memberId: 'm1' },
            { op: 'broadcast', raw: 'b', revoke: ['gone'] },
        ]);
    });
});

describe('GoTeamLink presence', () => {
    it('mirrors ids of the running listener and runs membersChanged before answering', async () => {
        const { link, core } = setup(b => (b.op === 'start' ? { ok: true, gen: 3 } : { ok: true }));
        const host = link.createHost(core, 1);
        await host.start();
        expect(await link.presence(core, 3, ['m1', 'm1', 5])).toEqual({ teamName: 'Crew' });
        expect(host.connectedMemberIds()).toEqual(['m1', 'm1']);
        expect(core.membersChanged).toHaveBeenCalledTimes(1);
        // A stopped listener's late report changes nothing but still announces.
        await link.presence(core, 2, []);
        expect(host.connectedMemberIds()).toEqual(['m1', 'm1']);
        expect(core.membersChanged).toHaveBeenCalledTimes(2);
    });

    it('takes presence that arrives before the start answer', async () => {
        let link!: GoTeamLink;
        const s = setup(b => {
            if (b.op === 'start') {
                // A member joins while Go is still answering start.
                return link.presence(s.core, 9, ['early']).then(() => ({ ok: true, gen: 9 }));
            }
            return { ok: true };
        });
        link = s.link;
        const host = link.createHost(s.core, 1);
        await host.start();
        expect(host.connectedMemberIds()).toEqual(['early']);
    });
});

describe('GoTeamLink membersChanged', () => {
    it('answers once the broadcast it fanned out has reached Go', async () => {
        const { calls, link, core, hold, release } = setup(b => (b.op === 'start' ? { ok: true, gen: 4 } : { ok: true }));
        const host = link.createHost(core, 1);
        await host.start();
        core.membersChanged.mockImplementation(() => host.broadcast('members'));
        hold();
        let answered = false;
        const p = link.membersChanged(core).then(v => ((answered = true), v));
        await new Promise(r => setTimeout(r, 10));
        expect(core.membersChanged).toHaveBeenCalledTimes(1);
        expect(answered).toBe(false);
        release();
        expect(await p).toEqual({ ok: true });
        expect(calls.slice(1)).toEqual([{ op: 'broadcast', raw: 'members', revoke: [] }]);
    });

    it('still announces without a host', async () => {
        const { link, core } = setup();
        expect(await link.membersChanged(core)).toEqual({ ok: true });
        expect(core.membersChanged).toHaveBeenCalledTimes(1);
    });
});

describe('GoTeamLink relay', () => {
    it('moves the mirror at once and takes Go’s answer', async () => {
        const status = { state: 'connected', lastError: null, connectedAt: 1, activeTunnels: 0, lastPhoneActivityAt: null };
        const { calls, link } = setup(() => ({ ok: true, relay: status }));
        const config = { serverUrl: 'http://relay.test', connectCode: 'c', port: 1, deviceName: 'team:Mac', logFile: null };
        const p = link.applyRelay(config);
        expect(link.relayStatus().state).toBe('connecting');
        await p;
        expect(link.relayStatus()).toEqual(status);
        expect(calls).toEqual([{ op: 'relay', config }]);
        void link.applyRelay(null);
        expect(link.relayStatus().state).toBe('stopped');
        await link.relaySettled();
        link.setRelayStatus({ state: 'bogus' });
        expect(link.relayStatus().state).toBe('connected');
    });
});
