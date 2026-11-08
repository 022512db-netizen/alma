// Topology deltas: another computer watching herdr through the relay got the
// whole ~170 KB snapshot several times a minute, and again on every redial.

import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { applySnapshotDelta, diffSnapshot, snapshotSender, type SnapshotDelta } from './snapshotDelta';

// eslint-disable-next-line @typescript-eslint/no-explicit-any -- test fixtures are built and read freely
type Obj = Record<string, any>;

/** A deterministic PRNG, so the shared fixture below stays the same. */
function rng(seed: number) {
    return () => {
        seed = (seed * 1103515245 + 12345) & 0x7fffffff;
        return seed / 0x7fffffff;
    };
}

function pane(i: number, status = 'idle'): Obj {
    return { pane_id: `w1:p${i}`, tab_id: `w1:t${i}`, workspace_id: 'w1', cwd: `/repo/${i}`, agent: 'claude', agent_status: status, revision: 1 };
}

function snapshot(n: number): Obj {
    const panes = Array.from({ length: n }, (_, i) => pane(i));
    return {
        version: '0.9.1',
        focused_pane_id: 'w1:p0',
        workspaces: [{ workspace_id: 'w1', label: 'repo', pane_count: n }],
        tabs: panes.map(p => ({ tab_id: p.tab_id, workspace_id: 'w1', label: p.cwd })),
        panes,
        layouts: panes.map(p => ({ tab_id: p.tab_id, panes: [p.pane_id] })),
        agents: panes.map(p => ({ pane_id: p.pane_id, terminal_id: `t${p.pane_id}`, agent_status: p.agent_status })),
    };
}

/** One random change of the kinds herdr makes: a status, a new or closed pane, a reorder, a focus, a field gone. */
function step(prev: Obj, r: () => number, next: number): Obj {
    const s: Obj = structuredClone(prev);
    const k = Math.floor(r() * 6);
    const i = Math.floor(r() * s.panes.length);
    if (k === 0 && s.panes.length) {
        const status = ['working', 'blocked', 'done', 'idle'][Math.floor(r() * 4)];
        s.panes[i] = { ...s.panes[i], agent_status: status, revision: s.panes[i].revision + 1 };
        s.agents[i] = { ...s.agents[i], agent_status: status };
    } else if (k === 1) {
        const p = pane(next, 'working');
        s.panes.splice(i, 0, p);
        s.tabs.push({ tab_id: p.tab_id, workspace_id: 'w1', label: p.cwd });
        s.layouts.push({ tab_id: p.tab_id, panes: [p.pane_id] });
        s.agents.push({ pane_id: p.pane_id, terminal_id: `t${p.pane_id}`, agent_status: 'working' });
    } else if (k === 2 && s.panes.length > 1) {
        const [gone] = s.panes.splice(i, 1);
        s.tabs = s.tabs.filter((t: Obj) => t.tab_id !== gone.tab_id);
        s.layouts = s.layouts.filter((t: Obj) => t.tab_id !== gone.tab_id);
        s.agents = s.agents.filter((a: Obj) => a.pane_id !== gone.pane_id);
    } else if (k === 3 && s.panes.length > 1) {
        s.panes.push(s.panes.shift());
    } else if (k === 4 && s.panes.length) {
        s.focused_pane_id = s.panes[i].pane_id;
    } else if (k === 5) {
        if ('worktree' in s) delete s.worktree;
        else s.worktree = { path: `/wt/${next}` };
    }
    s.workspaces = [{ ...s.workspaces[0], pane_count: s.panes.length }];
    return s;
}

/** prev → delta → next over a random walk, shared with desktop-native/internal/herdr/delta_test.go. */
function walk(steps: number): { prev: Obj; delta: SnapshotDelta | null; next: Obj }[] {
    const r = rng(42);
    let s = snapshot(20);
    const out = [];
    for (let n = 0; n < steps; n++) {
        const next = step(s, r, 100 + n);
        out.push({ prev: s, delta: diffSnapshot(s, next), next });
        s = next;
    }
    return out;
}

const FIXTURE = path.resolve(__dirname, '../../desktop-native/internal/herdr/testdata/snapshot_deltas.json');

describe('diffSnapshot / applySnapshotDelta', () => {
    it('round-trips every kind of change', () => {
        for (const { prev, delta, next } of walk(400)) {
            if (delta === null) {
                expect(next).toEqual(prev);
                continue;
            }
            expect(applySnapshotDelta(prev, delta)).toEqual(next);
        }
    });

    it('sends one pane, not the computer, when one agent changes status', () => {
        const prev = snapshot(110);
        const next = structuredClone(prev);
        next.panes[40] = { ...next.panes[40], agent_status: 'done' };
        next.agents[40] = { ...next.agents[40], agent_status: 'done' };
        const delta = diffSnapshot(prev, next)!;
        expect(delta).toEqual({ lists: { panes: { upsert: [next.panes[40]] }, agents: { upsert: [next.agents[40]] } } });
        expect(JSON.stringify(delta).length).toBeLessThan(JSON.stringify(next).length / 50);
    });

    it('is null when nothing changed', () => {
        expect(diffSnapshot(snapshot(5), snapshot(5))).toBeNull();
    });

    it('sends a list whole when its entries have no ids', () => {
        const prev = { ...snapshot(2), panes: [{ x: 1 }] };
        const next = { ...prev, panes: [{ x: 2 }] };
        expect(diffSnapshot(prev, next)).toEqual({ set: { panes: [{ x: 2 }] } });
    });

    it('refuses a delta that does not fit', () => {
        const prev = snapshot(3);
        expect(applySnapshotDelta(prev, { lists: { panes: { upsert: [pane(9)] } } })).toBeNull(); // new entry, no order
        expect(applySnapshotDelta(prev, { lists: { panes: { order: ['w1:p0', 'w1:p0', 'w1:p1'] } } })).toBeNull();
        expect(applySnapshotDelta(prev, { lists: { panes: { order: ['w1:p0', 'w1:p1', 'w1:p7'] } } })).toBeNull();
        expect(applySnapshotDelta(prev, { lists: { nope: { remove: ['x'] } } })).toBeNull();
    });

    it('matches the fixture the native app is tested with', () => {
        // The chain of deltas from one snapshot to another; UPDATE_FIXTURES=1 rewrites it after a deliberate format change.
        const cases = walk(80);
        const fixture = JSON.parse(JSON.stringify({ start: cases[0].prev, deltas: cases.map(c => c.delta), end: cases.at(-1)!.next }));
        if (process.env.UPDATE_FIXTURES) {
            fs.mkdirSync(path.dirname(FIXTURE), { recursive: true });
            fs.writeFileSync(FIXTURE, JSON.stringify(fixture) + '\n');
        }
        expect(JSON.parse(fs.readFileSync(FIXTURE, 'utf8'))).toEqual(fixture);
    });
});

describe('snapshotSender', () => {
    /** A socket that skips frames while `full` is true, and a client applying what arrives as agentsStore does. */
    function link() {
        const frames: Obj[] = [];
        let full = false;
        const send = snapshotSender(m => {
            if (full) return false;
            frames.push(JSON.parse(JSON.stringify(m)));
            return true;
        });
        let raw: Obj | null = null;
        let seq = 0;
        const client = () => {
            for (const f of frames.splice(0)) {
                if (f.type === 'snapshot') {
                    raw = f.snapshot;
                    seq = f.seq;
                } else if (f.type === 'snapshot_delta') {
                    expect(f.seq).toBe(seq + 1);
                    raw = applySnapshotDelta(raw!, f);
                    seq = f.seq;
                }
            }
            return raw;
        };
        return { send, frames, client, setFull: (v: boolean) => (full = v) };
    }

    it('sends the first snapshot whole and the rest as deltas, skipping repeats', () => {
        const { send, frames, client } = link();
        const cases = walk(30);
        send({ type: 'snapshot', snapshot: cases[0].prev });
        expect(frames[0].type).toBe('snapshot');
        client();
        for (const { next } of cases) {
            send({ type: 'snapshot', snapshot: next });
            expect(frames.every(f => f.type === 'snapshot_delta')).toBe(true);
            expect(client()).toEqual(next);
        }
        send({ type: 'snapshot', snapshot: structuredClone(cases.at(-1)!.next) });
        expect(frames).toHaveLength(0);
    });

    it('sends the next snapshot whole after a skipped frame', () => {
        const { send, frames, client, setFull } = link();
        const cases = walk(3);
        send({ type: 'snapshot', snapshot: cases[0].prev });
        client();
        setFull(true);
        send({ type: 'snapshot', snapshot: cases[0].next });
        setFull(false);
        send({ type: 'snapshot', snapshot: cases[1].next });
        expect(frames.map(f => f.type)).toEqual(['snapshot']);
        expect(client()).toEqual(cases[1].next);
        send({ type: 'snapshot', snapshot: cases[2].next });
        expect(frames.map(f => f.type)).toEqual(['snapshot_delta']);
        expect(client()).toEqual(cases[2].next);
    });

    it('sends the next snapshot whole after herdr went offline, and passes other messages through', () => {
        const { send, frames } = link();
        const s = snapshot(3);
        send({ type: 'snapshot', snapshot: s });
        send({ type: 'herdr', online: false } as never);
        send({ type: 'status', change: {} } as never);
        send({ type: 'snapshot', snapshot: s });
        expect(frames.map(f => f.type)).toEqual(['snapshot', 'herdr', 'status', 'snapshot']);
    });
});
