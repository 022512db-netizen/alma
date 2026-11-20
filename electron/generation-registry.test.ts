import { describe, expect, it } from 'vitest';
import {
    assignGenerationId,
    compareSteerQueues,
    foldSteerBodies,
    type GenerationChange,
    GenerationRegistry,
    generationId,
    GoFrameLedger,
    GO_GID_BASE,
    GoRegistryMirror,
    isGoGid,
    MirrorSampler,
    PendingGenSets,
    steerBodiesJSON,
    type SteeringChange,
    SteeringQueues,
    waitForAck,
    type AckWaiter,
} from './generation-registry';

describe('GenerationRegistry', () => {
    it('is a Map that reports the changes that change it', () => {
        const changes: GenerationChange[] = [];
        const reg = new GenerationRegistry<number>();
        reg.set('a', 1); // before a listener: silent
        reg.onChange(c => changes.push(c));
        reg.set('b', 2);
        reg.set('b', 3);
        expect(reg.delete('zz')).toBe(false);
        expect(reg.delete('a')).toBe(true);
        reg.clear();
        reg.clear();
        expect(reg.size).toBe(0);
        expect(changes).toEqual([
            { action: 'set', threadId: 'b' },
            { action: 'set', threadId: 'b' },
            { action: 'delete', threadId: 'a' },
            { action: 'clear' },
        ]);
    });

    it('a failing listener never breaks the map', () => {
        const reg = new GenerationRegistry<number>([['x', 1]]);
        reg.onChange(() => {
            throw new Error('socket gone');
        });
        expect(() => reg.set('y', 2)).not.toThrow();
        expect(reg.get('y')).toBe(2);
        expect(reg.get('x')).toBe(1);
    });
});

describe('B28 generation ids', () => {
    it('one id per controller object, 0 for a primitive', () => {
        const changes: GenerationChange[] = [];
        const reg = new GenerationRegistry<AbortController>();
        reg.onChange(c => changes.push(c));
        const a = new AbortController();
        const b = new AbortController();
        reg.set('t', a);
        reg.set('t', a);
        reg.set('t', b);
        const gids = changes.map(c => (c.action === 'set' ? c.gid : -1));
        expect(gids[0]).toBeGreaterThan(0);
        expect(gids[1]).toBe(gids[0]);
        expect(gids[2]).not.toBe(gids[0]);
        expect(generationId(a)).toBe(gids[0]);
        expect(generationId(undefined)).toBe(0);
        expect(generationId(3)).toBe(0);
    });
});

describe('lifecycle endgame F1: generation ids Go minted', () => {
    it("a new controller takes Go's id once; its set carries it", () => {
        const changes: GenerationChange[] = [];
        const reg = new GenerationRegistry<AbortController>();
        reg.onChange(c => changes.push(c));
        const gid = GO_GID_BASE + 101;
        const a = new AbortController();
        expect(assignGenerationId(a, gid)).toBe(true);
        reg.set('t', a);
        expect(changes).toEqual([{ action: 'set', threadId: 't', gid }]);
        expect(generationId(a)).toBe(gid);
        expect(isGoGid(gid)).toBe(true);
        // The id is never given twice; a controller keeps the id it has.
        const b = new AbortController();
        expect(assignGenerationId(b, gid)).toBe(false);
        expect(generationId(b)).toBeLessThan(GO_GID_BASE);
        expect(assignGenerationId(a, gid + 1)).toBe(false);
        // Not Go's id: Node's counter names the controller.
        const c = new AbortController();
        for (const bad of [0, 7, GO_GID_BASE, 1.5, '1099511627877', 2 ** 60]) expect(assignGenerationId(c, bad)).toBe(false);
        expect(isGoGid(generationId(c))).toBe(false);
    });
});

describe('B28 SteeringQueues', () => {
    it('reports every write with the whole list of ids', () => {
        const changes: SteeringChange[] = [];
        const q = new SteeringQueues<{ id: string; role: string }>();
        // B30: a set also carries the list itself (msgs); the ids are checked here.
        q.onChange(c => changes.push(c.action === 'set' ? { action: c.action, threadId: c.threadId, ids: c.ids } : c));
        const list = q.get('t') ?? [];
        list.push({ id: 's1', role: 'user' });
        q.set('t', list);
        list.push({ id: 's2', role: 'user' });
        q.set('t', list);
        q.set('u', [{ id: 's3', role: 'user' }]);
        expect(q.snapshot()).toEqual({ t: ['s1', 's2'], u: ['s3'] });
        expect(q.delete('t')).toBe(true);
        expect(q.delete('t')).toBe(false);
        q.clear();
        q.clear();
        expect(changes).toEqual([
            { action: 'set', threadId: 't', ids: ['s1'] },
            { action: 'set', threadId: 't', ids: ['s1', 's2'] },
            { action: 'set', threadId: 'u', ids: ['s3'] },
            { action: 'delete', threadId: 't' },
            { action: 'clear' },
        ]);
    });
});

describe('B30 steering bodies', () => {
    it('a set carries the queued messages; the sync has every queue', () => {
        const changes: SteeringChange[] = [];
        const q = new SteeringQueues<{ id: string; role: string }>();
        q.onChange(c => changes.push(c));
        const m = { id: 's1', role: 'user' };
        q.set('t', [m]);
        expect(changes[0]).toEqual({ action: 'set', threadId: 't', ids: ['s1'], msgs: [m] });
        expect(q.snapshotBodies()).toEqual({ t: [m] });
    });

    it('sends bodies only under the size cap', () => {
        expect(steerBodiesJSON(undefined)).toBeNull();
        expect(steerBodiesJSON([])).toBeNull();
        const small = [{ id: 'a', parts: [{ type: 'text', text: 'hi' }] }];
        expect(steerBodiesJSON(small)).toEqual(small);
        expect(steerBodiesJSON([{ id: 'a', parts: [{ type: 'text', text: 'x'.repeat(100) }] }], 64)).toBeNull();
        // UTF-8 bytes, not UTF-16 units.
        expect(steerBodiesJSON([{ t: '\u4e2d'.repeat(20) }], 50)).toBeNull();
        const cyclic: Record<string, unknown> = {};
        cyclic.self = cyclic;
        expect(steerBodiesJSON([cyclic])).toBeNull();
    });

    it("folds the bodies Go holds when they are Node's", () => {
        const node = [
            { id: 'a', role: 'user', parts: [{ type: 'text', text: 'one' }] },
            { id: 'b', role: 'user', parts: [{ type: 'text', text: 'two' }] },
        ];
        const goA = JSON.parse(JSON.stringify(node[0]));
        const f = foldSteerBodies(node, ['a'], [goA]);
        expect(f).toMatchObject({ fromGo: 1, fromNode: 1, mismatch: null });
        expect(f.msgs[0]).toBe(goA);
        expect(f.msgs[1]).toBe(node[1]);
        // No bodies from Go: Node's.
        expect(foldSteerBodies(node, ['a'], undefined)).toMatchObject({ fromGo: 0, fromNode: 2, mismatch: null });
        expect(foldSteerBodies(node, ['a'], [])).toMatchObject({ fromGo: 0, fromNode: 2, mismatch: null });
    });

    it("any difference is a mismatch and every body is Node's", () => {
        const node = [{ id: 'a', role: 'user', parts: [{ type: 'text', text: 'one' }] }];
        const stale = { id: 'a', role: 'user', parts: [{ type: 'text', text: 'old' }] };
        for (const [ids, bodies] of [
            [['a'], [stale]],
            [['x'], [node[0]]],
            [
                ['a', 'b'],
                [node[0], node[0]],
            ],
            [['a'], [node[0], node[0]]],
        ] as [string[], unknown[]][]) {
            const f = foldSteerBodies(node, ids, bodies);
            expect(f.mismatch).not.toBeNull();
            expect(f.fromGo).toBe(0);
            expect(f.msgs).toEqual(node);
            expect(f.msgs[0]).toBe(node[0]);
        }
        // Key order is part of the bytes.
        const reordered = { role: 'user', id: 'a', parts: node[0].parts };
        expect(foldSteerBodies(node, ['a'], [reordered]).mismatch).not.toBeNull();
    });
});

describe('foldSteerBodies sampled (B31)', () => {
    const node = [
        { id: 'a', role: 'user', parts: [{ type: 'text', text: 'one' }] },
        { id: 'b', role: 'user', parts: [{ type: 'text', text: 'two' }] },
    ];
    it("an unsampled take uses Go's bodies on their ids, unchecked", () => {
        const goA = { id: 'a', role: 'user', parts: [{ type: 'text', text: 'one' }] };
        const f = foldSteerBodies(node, ['a'], [goA], false);
        expect(f).toMatchObject({ fromGo: 1, fromNode: 1, mismatch: null, checked: false });
        expect(f.msgs[0]).toBe(goA);
        expect(foldSteerBodies(node, ['a'], [goA]).checked).toBe(true);
    });
    it('the ids are checked on every take', () => {
        for (const [ids, bodies] of [
            [['x'], [node[0]]],
            [['b'], [node[1]]],
            [['a', 'b', 'c'], [node[0], node[1], node[1]]],
            [['a'], [node[0], node[1]]],
        ] as [string[], unknown[]][]) {
            const f = foldSteerBodies(node, ids, bodies, false);
            expect(f.mismatch).not.toBeNull();
            expect(f.msgs).toEqual(node);
            expect(f.fromGo).toBe(0);
        }
    });
});

describe('B28 GoRegistryMirror', () => {
    it('keeps the latest frame and knows when it is caught up', () => {
        const m = new GoRegistryMirror();
        expect(m.caughtUp(0)).toBe(false);
        expect(m.compareGeneration(0, 't', 0).verdict).toBe('lagging');
        expect(m.apply({ ver: 2, ack: 1, threads: { t: { running: true, owner: 'go', turnId: 'u1', gid: 5, claims: 1, steers: ['s1', 7] } } })).toBe(true);
        expect(m.apply({ ver: 1, ack: 0, threads: {} })).toBe(false); // out of order
        expect(m.apply({ ver: 'x' })).toBe(false);
        expect(m.caughtUp(1)).toBe(true);
        expect(m.caughtUp(2)).toBe(false);
        expect(m.running('t')).toBe(true);
        expect(m.goTurnId('t')).toBe('u1');
        expect(m.claimed('t')).toBe(true);
        expect(m.steers('t')).toEqual(['s1']);
        expect(m.compareGeneration(1, 't', 5)).toEqual({ verdict: 'agrees', goRunning: true, goGid: 5 });
        expect(m.compareGeneration(1, 't', 6).verdict).toBe('disagrees');
        expect(m.compareGeneration(1, 't', 0).verdict).toBe('disagrees');
        expect(m.compareGeneration(2, 't', 5).verdict).toBe('lagging');
        expect(m.compareGeneration(1, 'idle', 0).verdict).toBe('agrees');
        expect(m.compareGeneration(1, 'idle', 3).verdict).toBe('disagrees');
        m.apply({ ver: 3, ack: 2, threads: {} });
        expect(m.running('t')).toBe(false);
        expect(m.goTurnId('t')).toBeNull();
    });

    it('steering queues: Go\'s must be a prefix of Node\'s', () => {
        expect(compareSteerQueues([], [])).toBe('agrees');
        expect(compareSteerQueues(['a'], ['a', 'b'])).toBe('agrees');
        expect(compareSteerQueues(['a', 'b'], ['a'])).toBe('disagrees');
        expect(compareSteerQueues(['b'], ['a', 'b'])).toBe('disagrees');
    });
});

describe('B29 GoFrameLedger', () => {
    it('a generation read waits only for frames that move a generation', () => {
        const l = new GoFrameLedger();
        expect(l.record('gen', 't')).toBe(1); // set
        expect(l.record('turn_run', 't')).toBe(2);
        expect(l.record('steer', 't')).toBe(3); // a steer does not move a generation
        expect(l.record('claim_end', 't', 'c1')).toBe(4); // nor does a claim_end
        expect(l.record('steer')).toBe(5); // a steer sync neither
        expect(l.genUpTo('t')).toBe(2);
        expect(l.genUpTo('other')).toBe(0);
        expect(l.record('gen')).toBe(6); // a gen sync / clear moves every thread
        expect(l.genUpTo('t')).toBe(6);
        expect(l.genUpTo('other')).toBe(6);
        expect(l.record('gen', 't')).toBe(7);
        expect(l.genUpTo('t')).toBe(7);
        l.prune(7);
        expect(l.genUpTo('t')).toBe(6);
        expect(l.seq).toBe(7);
    });

    it('projects claims: an unacked claim_end takes its own claim out', () => {
        const l = new GoFrameLedger();
        const m = new GoRegistryMirror();
        m.apply({ ver: 1, ack: 0, threads: { t: { running: false, claims: 2, claimIds: ['c1', 'c2', 3] } } });
        expect(m.claimIds('t')).toEqual(['c1', 'c2']);
        l.record('claim_end', 't', 'c1'); // seq 1, not acked
        expect(l.projectClaims('t', m.claimIds('t'), m.acked)).toEqual(['c2']);
        // Another thread's claim_end does not touch this thread.
        expect(l.projectClaims('u', ['c1'], m.acked)).toEqual(['c1']);
        // Go's frame that acks it no longer has the claim: nothing to take out.
        m.apply({ ver: 2, ack: 1, threads: { t: { running: false, claims: 1, claimIds: ['c2'] } } });
        l.prune(m.acked);
        expect(l.projectClaims('t', m.claimIds('t'), m.acked)).toEqual(['c2']);
        // An acked claim_end whose claim Go still lists (not possible from Go,
        // but the ledger must not hide a claim it no longer tracks).
        expect(l.projectClaims('t', ['c1', 'c2'], m.acked)).toEqual(['c1', 'c2']);
    });
});

describe('B30 MirrorSampler', () => {
    it('compares every read in debug', () => {
        const lines: string[] = [];
        const s = new MirrorSampler(32, true, l => lines.push(l), 5);
        const got = Array.from({ length: 10 }, () => s.sample('busy notify'));
        expect(got.every(Boolean)).toBe(true);
        expect([s.reads, s.compared]).toEqual([10, 10]);
        expect(lines).toEqual([
            '[GenMirror] sampler: 5 read(s), 5 compared, 0 disagreement(s) (debug: every read)',
            '[GenMirror] sampler: 10 read(s), 10 compared, 0 disagreement(s) (debug: every read)',
        ]);
    });
    it('compares 1 read in N per site, the first included; a generation id is not a new site', () => {
        const lines: string[] = [];
        const s = new MirrorSampler(4, false, l => lines.push(l), 1000);
        const a = Array.from({ length: 9 }, () => s.sample('busy notify'));
        expect(a).toEqual([true, false, false, false, true, false, false, false, true]);
        const b = Array.from({ length: 5 }, (_, i) => s.sample(`safety net gen ${100 + i}`));
        expect(b).toEqual([true, false, false, false, true]);
        expect([s.reads, s.compared]).toEqual([14, 5]);
        s.disagreed();
        s.flush();
        expect(lines).toEqual(['[GenMirror] sampler: 14 read(s), 5 compared, 1 disagreement(s) (1 in 4 per site)']);
        // The gate greps "Mirror]" + "DISAGREES": the counter line never matches.
        expect(lines.some(l => l.includes('DISAGREES'))).toBe(false);
    });
    it('reports nothing before the first read', () => {
        const lines: string[] = [];
        new MirrorSampler(32, false, l => lines.push(l)).flush();
        expect(lines).toEqual([]);
    });
});

describe('waitForAck (B31)', () => {
    const state = (ver: number, ack: number) => ({ op: 'genreg', ver, ack, threads: {} });
    it('resolves at once when the mirror is caught up, and when a later state frame acks the frame', async () => {
        const mirror = new GoRegistryMirror();
        const link = { mirror, waiters: [] as AckWaiter[] };
        mirror.apply(state(1, 3));
        await expect(waitForAck(link, 3, 1000)).resolves.toBe(true);
        expect(link.waiters).toHaveLength(0);
        const p = waitForAck(link, 5, 1000);
        expect(link.waiters).toHaveLength(1);
        mirror.apply(state(2, 5));
        // What onGoRegistryFrame does after apply.
        const due = link.waiters.filter(w => mirror.caughtUp(w.upTo));
        link.waiters = link.waiters.filter(w => !due.includes(w));
        for (const w of due) w.run();
        await expect(p).resolves.toBe(true);
    });
    it('resolves false after the bound and drops its waiter', async () => {
        const mirror = new GoRegistryMirror();
        const link = { mirror, waiters: [] as AckWaiter[] };
        mirror.apply(state(1, 1));
        await expect(waitForAck(link, 2, 20)).resolves.toBe(false);
        expect(link.waiters).toHaveLength(0);
    });
});

describe('PendingGenSets (B31)', () => {
    it('names an unacked set of the reader\'s generation until Go acks its frame', () => {
        const p = new PendingGenSets();
        p.record('t1', 7, 4, 100);
        expect(p.pending('t1', 7)).toEqual({ seq: 4, at: 100 });
        expect(p.pending('t1', 8)).toBeNull();
        expect(p.pending('t1', 0)).toBeNull();
        expect(p.pending('t2', 7)).toBeNull();
        p.prune(3);
        expect(p.pending('t1', 7)).not.toBeNull();
        p.prune(4);
        expect(p.pending('t1', 7)).toBeNull();
        expect(p.size).toBe(0);
    });
});
